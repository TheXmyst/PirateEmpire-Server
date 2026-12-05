package api

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/ocean"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type oceanFixture struct {
	db                 *gorm.DB
	kevin, rival       *domain.Player
	kevinFleet, rivalF *domain.Fleet
	seaA, seaB         uuid.UUID
}

// Deux joueurs dans deux mers différentes, chacun avec une flotte en mer.
func setupOcean(t *testing.T) oceanFixture {
	t.Helper()
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.Player{}, &domain.Sea{}, &domain.Island{}, &domain.Building{}, &domain.Ship{},
		&domain.Fleet{}, &domain.Captain{}, &domain.PvPInterceptCooldown{}, &domain.Friend{}); err != nil {
		t.Fatal(err)
	}
	old := repository.DB
	repository.DB = db
	t.Cleanup(func() { repository.DB = old })

	fx := oceanFixture{db: db, seaA: uuid.New(), seaB: uuid.New()}
	ocean.SetForTests(fx.seaA, fx.seaB)
	mk := func(name string, sea uuid.UUID) (*domain.Player, *domain.Fleet) {
		p := &domain.Player{ID: uuid.New(), Username: name, CreatedAt: time.Now().Add(-30 * 24 * time.Hour)}
		db.Create(p)
		isl := &domain.Island{ID: uuid.New(), PlayerID: p.ID, SeaID: sea, X: 100, Y: 100}
		db.Create(isl)
		f := &domain.Fleet{ID: uuid.New(), IslandID: isl.ID, Name: "Flotte", State: domain.FleetStateSeaStationed, FreeNav: true}
		db.Create(f)
		db.Create(&domain.Ship{ID: uuid.New(), PlayerID: p.ID, IslandID: isl.ID, FleetID: &f.ID, Type: "sloop", Health: 100, MaxHealth: 100, X: 50, Y: 50})
		return p, f
	}
	fx.kevin, fx.kevinFleet = mk("kevin", fx.seaA)
	fx.rival, fx.rivalF = mk("rival", fx.seaB)
	return fx
}

func TestInterceptOnlyInSameWaters(t *testing.T) {
	fx := setupOcean(t)
	body := `{"attacker_fleet_id":"` + fx.kevinFleet.ID.String() + `","target_fleet_id":"` + fx.rivalF.ID.String() + `"}`

	// Deux mers différentes : refusé, même aux mêmes coordonnées.
	if code, _ := questCall(t, StartIntercept, fx.kevin, body); code != 400 {
		t.Fatalf("interception entre deux mers acceptée (code %d)", code)
	}

	// Toutes les deux dans l'océan : acceptée.
	fx.db.Model(&domain.Fleet{}).Where("id IN ?", []uuid.UUID{fx.kevinFleet.ID, fx.rivalF.ID}).Update("zone", domain.ZoneOcean)
	if code, out := questCall(t, StartIntercept, fx.kevin, body); code != 200 {
		t.Fatalf("interception dans l'océan refusée (code %d) : %v", code, out)
	}
}

func TestPassGateRules(t *testing.T) {
	fx := setupOcean(t)
	body := `{"fleet_id":"` + fx.kevinFleet.ID.String() + `"}`

	// Sous protection débutant : pas d'océan.
	fx.db.Model(&domain.Player{}).Where("id = ?", fx.kevin.ID).Update("created_at", time.Now())
	if code, _ := questCall(t, PassGate, fx.kevin, body); code != 403 {
		t.Fatalf("débutant accepté dans l'océan (code %d)", code)
	}

	// Pirate aguerri : cap sur le passage de sa mer.
	fx.db.Model(&domain.Player{}).Where("id = ?", fx.kevin.ID).Update("created_at", time.Now().Add(-30*24*time.Hour))
	if code, out := questCall(t, PassGate, fx.kevin, body); code != 200 {
		t.Fatalf("passage refusé (code %d) : %v", code, out)
	}
	var f domain.Fleet
	fx.db.First(&f, "id = ?", fx.kevinFleet.ID)
	if !f.GateTransit || f.State != domain.FleetStateMoving || *f.TargetX != ocean.SeaGateX || *f.TargetY != ocean.SeaGateY {
		t.Fatalf("flotte mal lancée : %+v", f)
	}

	// Depuis l'océan : cap sur la porte de sa mer.
	fx.db.Model(&domain.Fleet{}).Where("id = ?", f.ID).Updates(map[string]interface{}{"zone": domain.ZoneOcean, "state": domain.FleetStateSeaStationed, "gate_transit": false})
	if code, _ := questCall(t, PassGate, fx.kevin, body); code != 200 {
		t.Fatalf("retour refusé (code %d)", code)
	}
	fx.db.First(&f, "id = ?", fx.kevinFleet.ID)
	g, _ := ocean.GateOf(fx.seaA)
	if *f.TargetX != int(g.X) || *f.TargetY != int(g.Y) {
		t.Fatalf("cible (%d,%d), attendu la porte (%.0f,%.0f)", *f.TargetX, *f.TargetY, g.X, g.Y)
	}
}

func TestSeaViewHidesOceanFleets(t *testing.T) {
	fx := setupOcean(t)
	// rival dans la mer de kevin, mais sa flotte est partie dans l'océan.
	fx.db.Model(&domain.Island{}).Where("player_id = ?", fx.rival.ID).Update("sea_id", fx.seaA)
	fx.db.Model(&domain.Fleet{}).Where("id = ?", fx.rivalF.ID).Update("zone", domain.ZoneOcean)

	sea, err := economy.GetPvpTargets(fx.kevin.ID, fx.seaA, 100, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range sea {
		if tg.IsFleet {
			t.Fatal("une flotte de l'océan apparaît dans la mer")
		}
	}
	oc, err := economy.GetOceanTargets(fx.kevin.ID, 0, 0, map[uuid.UUID]string{fx.seaA: "Mer A"})
	if err != nil {
		t.Fatal(err)
	}
	if len(oc) != 1 || oc[0].FleetID == nil || *oc[0].FleetID != fx.rivalF.ID || oc[0].SeaName != "Mer A" {
		t.Fatalf("vue de l'océan : %+v", oc)
	}
}
