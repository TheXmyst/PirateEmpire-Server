package api

import (
	"encoding/json"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

type rollbackFixture struct {
	player         *domain.Player
	island         *domain.Island
	fleet1, fleet2 *domain.Fleet
}

// Académie 6 / HdV 10 / Entrepôt 5, technos jusqu'au palier 3, recherche
// palier 4 en cours. Flotte 1 : 4 navires, Flotte 2 : 2 navires (active).
func setupRollback(t *testing.T, fleet2State domain.FleetState) rollbackFixture {
	t.Helper()
	if err := economy.LoadTechConfig("../../configs/tech.json"); err != nil {
		t.Fatal(err)
	}
	p, island := setupQuestDB(t)
	db := repository.GetDB()
	db.Where("island_id = ?", island.ID).Delete(&domain.Building{})
	for _, b := range []domain.Building{
		{ID: uuid.New(), IslandID: island.ID, Type: "Hôtel de Ville", Level: 10},
		{ID: uuid.New(), IslandID: island.ID, Type: "Académie", Level: 6},
		{ID: uuid.New(), IslandID: island.ID, Type: "Entrepôt", Level: 5},
	} {
		if err := db.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
	}
	techs := []string{"eco_wood_1", "eco_wood_2", "tech_storage_3", "nav_fleet_1"}
	data, _ := json.Marshal(techs)
	if err := db.Model(&domain.Player{}).Where("id = ?", p.ID).Updates(map[string]interface{}{
		"unlocked_techs": data, "researching_tech_id": "eco_gold_1"}).Error; err != nil {
		t.Fatal(err)
	}

	f1 := &domain.Fleet{ID: uuid.New(), IslandID: island.ID, Name: "Flotte 1", State: domain.FleetStateIdle}
	f2 := &domain.Fleet{ID: uuid.New(), IslandID: island.ID, Name: "Flotte 2", State: fleet2State}
	for _, f := range []*domain.Fleet{f1, f2} {
		if err := db.Create(f).Error; err != nil {
			t.Fatal(err)
		}
	}
	addShips := func(f *domain.Fleet, n int) {
		for i := 0; i < n; i++ {
			s := domain.Ship{ID: uuid.New(), PlayerID: p.ID, IslandID: island.ID, FleetID: &f.ID, Name: "s", Type: "sloop", State: "Docked"}
			if err := db.Create(&s).Error; err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				db.Model(&domain.Fleet{}).Where("id = ?", f.ID).Update("flagship_ship_id", s.ID)
			}
		}
	}
	addShips(f1, 4)
	addShips(f2, 2)

	// Bois au plafond actuel : le retrait de tech_storage_3 crée un excédent.
	var b []domain.Building
	db.Where("island_id = ?", island.ID).Find(&b)
	limits := economy.ComputeStorageLimits(b, techs)
	res := map[domain.ResourceType]float64{domain.Wood: limits[domain.Wood], domain.Stone: 10, domain.Gold: 10}
	rj, _ := json.Marshal(res)
	db.Model(&domain.Island{}).Where("id = ?", island.ID).Updates(map[string]interface{}{"resources": rj, "active_fleet_id": f2.ID})
	return rollbackFixture{player: p, island: island, fleet1: f1, fleet2: f2}
}

func playerTechs(t *testing.T, id uuid.UUID) (techs []string, researching string) {
	t.Helper()
	var p domain.Player
	if err := repository.GetDB().First(&p, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return p.UnlockedTechs, p.ResearchingTechID
}

func fleetShipCount(t *testing.T, id uuid.UUID) int {
	var n int64
	repository.GetDB().Model(&domain.Ship{}).Where("fleet_id = ?", id).Count(&n)
	return int(n)
}

func crateTotals(t *testing.T, p uuid.UUID) map[string]float64 {
	var rows []domain.PlayerItem
	repository.GetDB().Where("player_id = ?", p).Find(&rows)
	out := map[string]float64{}
	for _, r := range rows {
		if d, ok := economy.GetItemDef(r.ItemID); ok && d.Resource != nil {
			out[d.Resource.Resource] += float64(r.Qty) * d.Resource.Amount
		}
	}
	return out
}

func TestTechRollbackPreviewThenApply(t *testing.T) {
	fx := setupRollback(t, domain.FleetStateIdle)
	db := repository.GetDB()

	// Aperçu : rien ne bouge.
	prev, err := RunTechRollback(db, "kevin", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(prev.Players) != 1 {
		t.Fatalf("aperçu : %d joueurs, attendu 1", len(prev.Players))
	}
	pl := prev.Players[0]
	if len(pl.Removed) != 2 || pl.CancelledResearch == nil || pl.ShipsToPort != 3 {
		t.Fatalf("aperçu inattendu : retirées=%v annulée=%v port=%d", pl.Removed, pl.CancelledResearch, pl.ShipsToPort)
	}
	if pl.StorageOverflow[domain.Wood] <= 0 {
		t.Errorf("excédent de bois attendu, obtenu %v", pl.StorageOverflow)
	}
	if techs, _ := playerTechs(t, fx.player.ID); len(techs) != 4 {
		t.Fatalf("l'aperçu a modifié les technos : %v", techs)
	}
	if len(crateTotals(t, fx.player.ID)) != 0 {
		t.Fatal("l'aperçu a donné des caisses")
	}

	// Application.
	if _, err := RunTechRollback(db, "kevin", true); err != nil {
		t.Fatal(err)
	}
	techs, researching := playerTechs(t, fx.player.ID)
	if len(techs) != 2 || techs[0] != "eco_wood_1" || techs[1] != "eco_wood_2" || researching != "" {
		t.Fatalf("après : technos=%v recherche=%q", techs, researching)
	}
	if n := fleetShipCount(t, fx.fleet1.ID); n != 3 {
		t.Errorf("Flotte 1 : %d navires, attendu 3", n)
	}
	if n := fleetShipCount(t, fx.fleet2.ID); n != 0 {
		t.Errorf("Flotte 2 verrouillée : %d navires, attendu 0", n)
	}
	var f1 domain.Fleet
	db.First(&f1, "id = ?", fx.fleet1.ID)
	if f1.FlagshipShipID == nil {
		t.Error("le navire amiral de la Flotte 1 doit rester")
	}
	var isl domain.Island
	db.First(&isl, "id = ?", fx.island.ID)
	if isl.ActiveFleetID == nil || *isl.ActiveFleetID != fx.fleet1.ID {
		t.Errorf("flotte active = %v, attendu Flotte 1", isl.ActiveFleetID)
	}

	// Remboursement : coût complet des 3 technos + excédent, arrondi à la caisse de 100.
	want := map[string]float64{}
	for _, id := range []string{"tech_storage_3", "nav_fleet_1", "eco_gold_1"} {
		tech, _ := economy.GetTech(id)
		want["wood"] += tech.Cost.Wood
		want["stone"] += tech.Cost.Stone
		want["gold"] += tech.Cost.Gold
		want["rum"] += tech.Cost.Rum
	}
	want["wood"] += pl.StorageOverflow[domain.Wood]
	got := crateTotals(t, fx.player.ID)
	for r, w := range want {
		if got[r] < w || got[r] >= w+100 {
			t.Errorf("caisses %s = %.0f, attendu %.0f (arrondi à 100 près)", r, got[r], w)
		}
	}
	var bs []domain.Building
	db.Where("island_id = ?", fx.island.ID).Find(&bs)
	if lim := economy.ComputeStorageLimits(bs, techs)[domain.Wood]; isl.Resources[domain.Wood] > lim {
		t.Errorf("bois sur l'île %.0f au-dessus du nouveau plafond %.0f", isl.Resources[domain.Wood], lim)
	}

	// Une deuxième passe ne fait plus rien.
	again, err := RunTechRollback(db, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Players) != 0 {
		t.Fatalf("deuxième passe : %+v", again.Players)
	}
}

func TestTechRollbackKeepsFleetTechWhileAtSea(t *testing.T) {
	fx := setupRollback(t, domain.FleetStateMoving)
	res, err := RunTechRollback(repository.GetDB(), "kevin", true)
	if err != nil {
		t.Fatal(err)
	}
	pl := res.Players[0]
	if len(pl.KeptAtSea) != 1 || pl.KeptAtSea[0].ID != "nav_fleet_1" {
		t.Fatalf("Amirauté doit être gardée tant que la Flotte 2 est en mer : %+v", pl.KeptAtSea)
	}
	techs, _ := playerTechs(t, fx.player.ID)
	if len(techs) != 3 {
		t.Fatalf("technos après : %v", techs)
	}
	if n := fleetShipCount(t, fx.fleet2.ID); n != 2 {
		t.Errorf("Flotte 2 en mer : %d navires, attendu 2", n)
	}
	if n := fleetShipCount(t, fx.fleet1.ID); n != 4 {
		t.Errorf("Flotte 1 : %d navires, attendu 4 (capacité inchangée)", n)
	}
}

func TestTechRollbackAdminOnly(t *testing.T) {
	fx := setupRollback(t, domain.FleetStateIdle)
	if code, _ := questCall(t, AdminTechRollback, fx.player, `{"username":"kevin"}`); code != 403 {
		t.Fatalf("non admin : code %d, attendu 403", code)
	}
	fx.player.IsAdmin = true
	code, out := questCall(t, AdminTechRollback, fx.player, `{"username":"personne"}`)
	if code != 400 {
		t.Fatalf("joueur inconnu : code %d %v", code, out)
	}
	code, out = questCall(t, AdminTechRollback, fx.player, `{"username":"kevin"}`)
	if code != 200 || out["applied"] != false {
		t.Fatalf("aperçu admin : %d %v", code, out)
	}
}
