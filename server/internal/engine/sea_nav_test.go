package engine

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/seanav"
	"github.com/google/uuid"
)

// 11/12/2026 : une flotte qui part de son île vers un point derrière une
// autre île la contourne au lieu de la traverser, et arrive.
func TestFleetSailsAroundIslands(t *testing.T) {
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	sea := uuid.New()
	tx, ty := 500, 0
	home := domain.Island{ID: uuid.New(), SeaID: sea, X: -200, Y: 0,
		Resources: map[domain.ResourceType]float64{}, StorageLimits: map[domain.ResourceType]float64{},
		Fleets: []domain.Fleet{{ID: uuid.New(), Name: "Test", State: domain.FleetStateMoving, FreeNav: true,
			TargetX: &tx, TargetY: &ty, Ships: []domain.Ship{{Type: "sloop", X: -200, Y: 0}}}}}
	home.Fleets[0].IslandID = home.ID
	other := domain.Island{ID: uuid.New(), SeaID: sea, X: 150, Y: 10}
	all := []domain.Island{home, other}
	buildNavObstacles(all)
	defer func() { navSeaIslands, navIslandToSea = nil, nil }()
	island := &all[0]
	obs := []seanav.Island{{X: 150, Y: 10}}
	detour := false
	for i := 0; i < 20000 && island.Fleets[0].State == domain.FleetStateMoving; i++ {
		UpdateFleetStationing(island, 0.1)
		s := island.Fleets[0].Ships[0]
		if seanav.Inside(s.X, s.Y, obs) {
			t.Fatalf("la flotte traverse l'île en %.0f, %.0f", s.X, s.Y)
		}
		if s.Y > 40 || s.Y < -40 {
			detour = true
		}
	}
	if island.Fleets[0].State == domain.FleetStateMoving {
		t.Fatalf("pas arrivée")
	}
	if !detour {
		t.Errorf("aucun détour")
	}
}
