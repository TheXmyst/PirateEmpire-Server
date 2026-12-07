package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

func seaTestIsland(sea uuid.UUID, name string, fleets ...domain.Fleet) domain.Island {
	return domain.Island{
		ID:       uuid.New(),
		PlayerID: uuid.New(),
		SeaID:    sea,
		Player:   domain.Player{Username: name},
		Fleets:   fleets,
	}
}

func seaTestFleet(state domain.FleetState, zone string, x, y float64, types ...string) domain.Fleet {
	f := domain.Fleet{ID: uuid.New(), State: state, Zone: zone}
	for _, t := range types {
		f.Ships = append(f.Ships, domain.Ship{Type: t, X: x, Y: y})
	}
	return f
}

// Les flottes au large des autres joueurs de ma mer sont renvoyées à leur
// position actuelle (en mémoire), avec leurs navires ; celles au port, dans
// l'océan ou d'une autre mer non.
func TestSeaFleetsFromIslands(t *testing.T) {
	seaA, seaB := uuid.New(), uuid.New()
	moving := seaTestFleet(domain.FleetStateMoving, "", 300, 400, "frigate", "galleon")
	tx, ty := 900, 900
	moving.TargetX, moving.TargetY = &tx, &ty
	me := seaTestIsland(seaA, "moi", seaTestFleet(domain.FleetStateMoving, "", 10, 10, "sloop"))
	islands := []domain.Island{
		me,
		seaTestIsland(seaA, "voisin",
			moving,
			seaTestFleet(domain.FleetStateIdle, "", 50, 50, "sloop"),                  // au port
			seaTestFleet(domain.FleetStateMoving, domain.ZoneOcean, 0, -900, "sloop"), // dans l'océan
		),
		seaTestIsland(seaB, "lointain", seaTestFleet(domain.FleetStateMoving, "", 20, 20, "sloop")),
	}

	got := SeaFleetsFromIslands(&islands[0], islands, false, 0, 0, nil)
	if len(got) != 1 {
		t.Fatalf("attendu 1 flotte visible dans ma mer, obtenu %d", len(got))
	}
	f := got[0]
	if f.FleetID == nil || *f.FleetID != moving.ID || f.X != 300 || f.Y != 400 || f.PlayerName != "voisin" {
		t.Fatalf("flotte inattendue : %+v", f)
	}
	if len(f.Ships) != 2 || f.Ships[1] != "galleon" {
		t.Fatalf("navires attendus frigate+galleon, obtenu %v", f.Ships)
	}
	if f.TargetX == nil || *f.TargetX != 900 {
		t.Fatalf("destination attendue 900, obtenu %v", f.TargetX)
	}

	ocean := SeaFleetsFromIslands(&islands[0], islands, true, 0, 0, map[uuid.UUID]string{seaA: "Mer A"})
	if len(ocean) != 1 || ocean[0].SeaName != "Mer A" {
		t.Fatalf("océan : attendu 1 flotte de la Mer A, obtenu %+v", ocean)
	}
}
