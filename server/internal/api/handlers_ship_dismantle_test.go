package api

import (
	"fmt"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func dismantleBody(ship uuid.UUID, confirm bool) string {
	return fmt.Sprintf(`{"ship_id":%q,"confirm":%v}`, ship, confirm)
}

func loadIsland(t *testing.T, id uuid.UUID) domain.Island {
	t.Helper()
	var isl domain.Island
	if err := repository.DB.First(&isl, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return isl
}

func TestDismantleShip(t *testing.T) {
	fx := setupFleetShips(t)
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	db := repository.DB
	// Le navire libre porte un capitaine et 7 matelots.
	c := domain.Captain{ID: uuid.New(), PlayerID: fx.p.ID, Name: "Barbe", Rarity: "common", Level: 1, AssignedShipID: &fx.free.ID}
	db.Create(&c)
	db.Model(&domain.Ship{}).Where("id = ?", fx.free.ID).Updates(map[string]interface{}{
		"captain_id": c.ID, "militia_warriors": 5, "militia_gunners": 2})

	before := loadIsland(t, fx.island.ID)

	// Aperçu : rien ne bouge.
	code, out := questCall(t, DismantleShip, fx.p, dismantleBody(fx.free.ID, false))
	if code != 200 || out["done"] != false || out["captain"] != "Barbe" || out["militia"].(float64) != 7 {
		t.Fatalf("aperçu : %d %v", code, out)
	}
	refund := out["refund"].(map[string]interface{})
	if refund["wood"].(float64) != 1250 || refund["gold"].(float64) != 500 {
		t.Fatalf("remboursement sloop : %v", refund)
	}
	var n int64
	db.Model(&domain.Ship{}).Where("id = ?", fx.free.ID).Count(&n)
	if n != 1 {
		t.Fatal("l'aperçu a supprimé le navire")
	}

	// Démontage.
	code, out = questCall(t, DismantleShip, fx.p, dismantleBody(fx.free.ID, true))
	if code != 200 || out["done"] != true {
		t.Fatalf("démontage : %d %v", code, out)
	}
	db.Model(&domain.Ship{}).Where("id = ?", fx.free.ID).Count(&n)
	if n != 0 {
		t.Fatal("navire toujours là")
	}
	after := loadIsland(t, fx.island.ID)
	if after.Resources[domain.Wood] != before.Resources[domain.Wood]+1250 || after.Resources[domain.Gold] != before.Resources[domain.Gold]+500 {
		t.Errorf("ressources : avant %v après %v", before.Resources, after.Resources)
	}
	if after.Crew[domain.Warrior] != before.Crew[domain.Warrior]+5 || after.Crew[domain.Gunner] != before.Crew[domain.Gunner]+2 {
		t.Errorf("matelots pas rendus : %v", after.Crew)
	}
	var c2 domain.Captain
	db.First(&c2, "id = ?", c.ID)
	if c2.AssignedShipID != nil {
		t.Error("capitaine toujours assigné")
	}

	// Double clic : refusé proprement, pas de second remboursement.
	if code, _ := questCall(t, DismantleShip, fx.p, dismantleBody(fx.free.ID, true)); code != 404 {
		t.Errorf("second démontage : %d", code)
	}
	if again := loadIsland(t, fx.island.ID); again.Resources[domain.Wood] != after.Resources[domain.Wood] {
		t.Error("remboursé deux fois")
	}
}

func TestDismantleRefusals(t *testing.T) {
	fx := setupFleetShips(t)
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	db := repository.DB
	// Dans une flotte.
	if code, _ := questCall(t, DismantleShip, fx.p, dismantleBody(fx.ships[0].ID, true)); code != 409 {
		t.Errorf("navire en flotte : %d", code)
	}
	// Navire d'un autre joueur.
	other := &domain.Player{ID: uuid.New(), Username: "bob"}
	db.Create(other)
	if code, _ := questCall(t, DismantleShip, other, dismantleBody(fx.free.ID, true)); code != 404 {
		t.Errorf("navire d'un autre : %d", code)
	}
	// En construction.
	db.Model(&domain.Ship{}).Where("id = ?", fx.free.ID).UpdateColumn("state", "UnderConstruction")
	if code, _ := questCall(t, DismantleShip, fx.p, dismantleBody(fx.free.ID, true)); code != 409 {
		t.Errorf("en construction : %d", code)
	}
}

func TestDismantleStorageOverflow(t *testing.T) {
	refund := map[domain.ResourceType]float64{domain.Wood: 1000, domain.Gold: 500}
	have := map[domain.ResourceType]float64{domain.Wood: 9500, domain.Gold: 0}
	limits := map[domain.ResourceType]float64{domain.Wood: 10000, domain.Gold: 10000}
	added, lost := splitByStorage(refund, have, limits)
	if added[domain.Wood] != 500 || lost[domain.Wood] != 500 || added[domain.Gold] != 500 || lost[domain.Gold] != 0 {
		t.Errorf("added %v lost %v", added, lost)
	}
	// Déjà au-dessus du plafond : rien n'entre, rien n'est retiré.
	have[domain.Wood] = 12000
	added, lost = splitByStorage(refund, have, limits)
	if added[domain.Wood] != 0 || lost[domain.Wood] != 1000 {
		t.Errorf("au-dessus du plafond : added %v lost %v", added, lost)
	}
}
