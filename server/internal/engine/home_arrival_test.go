package engine

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
)

func homeTestIsland(f domain.Fleet) *domain.Island {
	return &domain.Island{
		X: 100, Y: 100,
		Resources:     map[domain.ResourceType]float64{domain.Wood: 10},
		StorageLimits: map[domain.ResourceType]float64{domain.Wood: 1000},
		Fleets:        []domain.Fleet{f},
	}
}

// Naviguer librement jusqu'à son île (clic sur l'île) décharge la cale.
func TestFreeNavToOwnIslandDepositsCargo(t *testing.T) {
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	tx, ty := 120, 115
	island := homeTestIsland(domain.Fleet{
		Name: "Test", State: domain.FleetStateMoving, FreeNav: true,
		TargetX: &tx, TargetY: &ty,
		Cargo: map[domain.ResourceType]float64{domain.Wood: 50},
		Ships: []domain.Ship{{Type: "sloop", X: 118, Y: 114}},
	})
	UpdateFleetStationing(island, 0.1)
	f := island.Fleets[0]
	if f.State != domain.FleetStateIdle || island.Resources[domain.Wood] != 60 || f.Cargo[domain.Wood] != 0 {
		t.Fatalf("state=%s île=%.0f cale=%.0f", f.State, island.Resources[domain.Wood], f.Cargo[domain.Wood])
	}
}

// Une flotte déjà bloquée « en mer » à côté de l'île rentre et décharge.
func TestFleetStuckNextToHomeIsUnloaded(t *testing.T) {
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	island := homeTestIsland(domain.Fleet{
		Name: "Test", State: domain.FleetStateSeaStationed,
		Cargo: map[domain.ResourceType]float64{domain.Wood: 2000},
		Ships: []domain.Ship{{Type: "sloop", X: 130, Y: 90}},
	})
	UpdateFleetStationing(island, 0.1)
	f := island.Fleets[0]
	// Entrepôt limité à 1000 : le surplus reste dans la cale.
	if f.State != domain.FleetStateIdle || island.Resources[domain.Wood] != 1000 || f.Cargo[domain.Wood] != 1010 {
		t.Fatalf("state=%s île=%.0f cale=%.0f", f.State, island.Resources[domain.Wood], f.Cargo[domain.Wood])
	}
}

// Une flotte arrêtée loin de l'île reste en mer.
func TestFreeNavFarFromHomeStaysAtSea(t *testing.T) {
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	tx, ty := 400, 400
	island := homeTestIsland(domain.Fleet{
		Name: "Test", State: domain.FleetStateMoving, FreeNav: true,
		TargetX: &tx, TargetY: &ty,
		Cargo: map[domain.ResourceType]float64{domain.Wood: 50},
		Ships: []domain.Ship{{Type: "sloop", X: 399, Y: 399}},
	})
	UpdateFleetStationing(island, 0.1)
	if f := island.Fleets[0]; f.State != domain.FleetStateSeaStationed || f.Cargo[domain.Wood] != 50 {
		t.Fatalf("state=%s cale=%.0f", f.State, f.Cargo[domain.Wood])
	}
}
