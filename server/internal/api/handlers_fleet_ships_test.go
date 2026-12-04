package api

import (
	"fmt"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

type fleetFixture struct {
	p      *domain.Player
	island *domain.Island
	fleet  *domain.Fleet
	ships  []domain.Ship // dans la flotte
	free   domain.Ship   // libre au port
}

// setupFleetShips : flotte de 3 sloops (capitaine sur les 2 premiers, le 1er
// est amiral) + 1 sloop libre au port.
func setupFleetShips(t *testing.T) fleetFixture {
	t.Helper()
	p, island := setupQuestDB(t)
	db := repository.DB
	f := &domain.Fleet{ID: uuid.New(), IslandID: island.ID, Name: "Flotte 1", State: domain.FleetStateIdle}
	if err := db.Create(f).Error; err != nil {
		t.Fatal(err)
	}
	fx := fleetFixture{p: p, island: island, fleet: f}
	for i := 0; i < 4; i++ {
		s := domain.Ship{ID: uuid.New(), PlayerID: p.ID, IslandID: island.ID, Name: fmt.Sprint("s", i), Type: "sloop", State: "Docked"}
		if i < 3 {
			s.FleetID = &f.ID
		}
		if i < 2 {
			c := domain.Captain{ID: uuid.New(), PlayerID: p.ID, Name: fmt.Sprint("c", i), Rarity: "common", Level: 1, AssignedShipID: &s.ID}
			if err := db.Create(&c).Error; err != nil {
				t.Fatal(err)
			}
			s.CaptainID = &c.ID
		}
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
		if i < 3 {
			fx.ships = append(fx.ships, s)
		} else {
			fx.free = s
		}
	}
	db.Model(&domain.Fleet{}).Where("id = ?", f.ID).UpdateColumn("flagship_ship_id", fx.ships[0].ID)
	return fx
}

func reloadFleet(t *testing.T, id uuid.UUID) domain.Fleet {
	t.Helper()
	var f domain.Fleet
	if err := repository.DB.Preload("Ships").First(&f, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return f
}

func body(fleet, ship uuid.UUID, extra ...uuid.UUID) string {
	if len(extra) > 0 {
		return fmt.Sprintf(`{"fleet_id":%q,"ship_id":%q,"new_ship_id":%q}`, fleet, ship, extra[0])
	}
	return fmt.Sprintf(`{"fleet_id":%q,"ship_id":%q}`, fleet, ship)
}

func TestSetFlagship(t *testing.T) {
	fx := setupFleetShips(t)
	// Navire sans capitaine : refusé.
	if code, out := questCall(t, SetFlagship, fx.p, body(fx.fleet.ID, fx.ships[2].ID)); code != 409 {
		t.Fatalf("amiral sans capitaine accepté : %d %v", code, out)
	}
	if code, out := questCall(t, SetFlagship, fx.p, body(fx.fleet.ID, fx.ships[1].ID)); code != 200 {
		t.Fatalf("set-flagship : %d %v", code, out)
	}
	if f := reloadFleet(t, fx.fleet.ID); f.FlagshipShipID == nil || *f.FlagshipShipID != fx.ships[1].ID {
		t.Errorf("amiral pas changé : %v", f.FlagshipShipID)
	}
	// Navire hors flotte : refusé.
	if code, _ := questCall(t, SetFlagship, fx.p, body(fx.fleet.ID, fx.free.ID)); code != 400 {
		t.Errorf("navire hors flotte accepté : %d", code)
	}
}

func TestFleetEditRefusedAtSea(t *testing.T) {
	fx := setupFleetShips(t)
	repository.DB.Model(&domain.Fleet{}).Where("id = ?", fx.fleet.ID).UpdateColumn("state", domain.FleetStateStationed)
	for name, call := range map[string]string{
		"set":     body(fx.fleet.ID, fx.ships[1].ID),
		"remove":  body(fx.fleet.ID, fx.ships[1].ID),
		"replace": body(fx.fleet.ID, fx.ships[1].ID, fx.free.ID),
	} {
		var code int
		switch name {
		case "set":
			code, _ = questCall(t, SetFlagship, fx.p, call)
		case "remove":
			code, _ = questCall(t, RemoveShipFromFleet, fx.p, call)
		case "replace":
			code, _ = questCall(t, ReplaceShipInFleet, fx.p, call)
		}
		if code != 409 {
			t.Errorf("%s en mer : code %d, attendu 409", name, code)
		}
	}
}

func TestRemoveFlagshipPassesCommand(t *testing.T) {
	fx := setupFleetShips(t)
	if code, out := questCall(t, RemoveShipFromFleet, fx.p, body(fx.fleet.ID, fx.ships[0].ID)); code != 200 {
		t.Fatalf("remove-ship : %d %v", code, out)
	}
	f := reloadFleet(t, fx.fleet.ID)
	if len(f.Ships) != 2 {
		t.Fatalf("%d navires, attendu 2", len(f.Ships))
	}
	if f.FlagshipShipID == nil || *f.FlagshipShipID != fx.ships[1].ID {
		t.Errorf("l'amiral devait passer au navire avec capitaine restant : %v", f.FlagshipShipID)
	}
	var s domain.Ship
	repository.DB.First(&s, "id = ?", fx.ships[0].ID)
	if s.FleetID != nil || s.CaptainID == nil {
		t.Errorf("le navire retiré doit être libre et garder son capitaine : fleet=%v captain=%v", s.FleetID, s.CaptainID)
	}
}

func TestRemoveShipRefusedIfCargoTooBig(t *testing.T) {
	fx := setupFleetShips(t)
	f := reloadFleet(t, fx.fleet.ID)
	f.Cargo = map[domain.ResourceType]float64{domain.Wood: 1e7}
	if err := repository.DB.Save(&f).Error; err != nil {
		t.Fatal(err)
	}
	if code, out := questCall(t, RemoveShipFromFleet, fx.p, body(fx.fleet.ID, fx.ships[2].ID)); code != 409 {
		t.Fatalf("cargaison trop grosse acceptée : %d %v", code, out)
	}
}

func TestReplaceFlagship(t *testing.T) {
	fx := setupFleetShips(t)
	// Le nouveau navire reçoit un capitaine : il devient amiral à la place.
	c := domain.Captain{ID: uuid.New(), PlayerID: fx.p.ID, Name: "nouveau", Rarity: "common", Level: 1, AssignedShipID: &fx.free.ID}
	repository.DB.Create(&c)
	repository.DB.Model(&domain.Ship{}).Where("id = ?", fx.free.ID).UpdateColumn("captain_id", c.ID)

	if code, out := questCall(t, ReplaceShipInFleet, fx.p, body(fx.fleet.ID, fx.ships[0].ID, fx.free.ID)); code != 200 {
		t.Fatalf("replace-ship : %d %v", code, out)
	}
	f := reloadFleet(t, fx.fleet.ID)
	if len(f.Ships) != 3 || shipIndex(&f, fx.free.ID) < 0 || shipIndex(&f, fx.ships[0].ID) >= 0 {
		t.Fatalf("échange raté : %v", f.Ships)
	}
	if f.FlagshipShipID == nil || *f.FlagshipShipID != fx.free.ID {
		t.Errorf("le remplaçant devait devenir amiral : %v", f.FlagshipShipID)
	}
	// Un navire déjà dans une flotte ne remplace pas.
	if code, _ := questCall(t, ReplaceShipInFleet, fx.p, body(fx.fleet.ID, fx.ships[1].ID, fx.ships[2].ID)); code != 409 {
		t.Errorf("navire déjà en flotte accepté : %d", code)
	}
}
