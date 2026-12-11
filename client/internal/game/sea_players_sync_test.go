package game

import (
	"math"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
)

func seaTestPlayerFleet(id string, x, y, tx, ty, speed float64) domain.PveTarget {
	return domain.PveTarget{ID: id, IsFleet: true, X: x, Y: y, TargetX: &tx, TargetY: &ty, Speed: speed}
}

// Une flotte qui n'est plus dans la réponse disparaît, les îles restent,
// et une flotte déjà affichée garde sa position à l'écran.
func TestMergeSeaPlayersPurgesAndKeepsIslands(t *testing.T) {
	now := time.Now()
	island := domain.PveTarget{ID: "ile", X: 100, Y: 100}
	a := seaTestPlayerFleet("a", 10, 10, 500, 10, 20)
	a.RealX, a.RealY = 12, 10
	old := []domain.PveTarget{island, a, seaTestPlayerFleet("rentree", 50, 50, 0, 0, 20)}

	fresh := []domain.PveTarget{seaTestPlayerFleet("a", 30, 10, 500, 10, 20)}
	got := mergeSeaPlayers(old, fresh, true, false, now, false)
	if len(got) != 2 || got[0].ID != "ile" || got[1].ID != "a" {
		t.Fatalf("attendu île + flotte a, obtenu %+v", got)
	}
	if got[1].RealX != 12 || got[1].X != 30 {
		t.Fatalf("position affichée gardée (12) et cible serveur 30 attendues, obtenu real=%v x=%v", got[1].RealX, got[1].X)
	}
}

// La vitesse est mesurée entre deux positions du serveur (vent compris).
func TestMergeSeaPlayersMeasuresSpeed(t *testing.T) {
	t0 := time.Now()
	first := mergeSeaPlayers(nil, []domain.PveTarget{seaTestPlayerFleet("a", 0, 0, 1000, 0, 20)}, true, false, t0, false)
	second := mergeSeaPlayers(first, []domain.PveTarget{seaTestPlayerFleet("a", 26, 0, 1000, 0, 20)}, true, false, t0.Add(2*time.Second), false)
	if math.Abs(second[0].Speed-13) > 0.01 {
		t.Fatalf("vitesse mesurée attendue 13, obtenu %v", second[0].Speed)
	}
	// Destination changée : on reprend la vitesse donnée par le serveur.
	third := mergeSeaPlayers(second, []domain.PveTarget{seaTestPlayerFleet("a", 40, 0, 0, 0, 20)}, true, false, t0.Add(4*time.Second), false)
	if third[0].Speed != 20 {
		t.Fatalf("nouvelle destination : vitesse serveur 20 attendue, obtenu %v", third[0].Speed)
	}
}

// /pvp/targets met à jour les îles sans écraser les flottes en direct.
func TestMergeSeaPlayersIslandsOnly(t *testing.T) {
	old := []domain.PveTarget{{ID: "ile1"}, seaTestPlayerFleet("a", 10, 10, 0, 0, 5)}
	fresh := []domain.PveTarget{{ID: "ile2"}, seaTestPlayerFleet("a", 999, 999, 0, 0, 5)}
	got := mergeSeaPlayers(old, fresh, false, true, time.Now(), false)
	if len(got) != 2 || got[0].ID != "ile2" || got[1].X != 10 {
		t.Fatalf("attendu ile2 + flotte a inchangée, obtenu %+v", got)
	}
}

// Entre deux réponses, la flotte avance vers sa destination.
func TestStepSeaPlayerFleetMoves(t *testing.T) {
	f := seaTestPlayerFleet("a", 0, 0, 100, 0, 10)
	for i := 0; i < 10; i++ {
		stepSeaPlayerFleet(&f, 0.1, nil)
	}
	if math.Abs(f.X-10) > 0.01 || f.RealX < 9 || f.RealX > 10.01 {
		t.Fatalf("après 1 s à 10/s : x=10 attendu, obtenu x=%v real=%v", f.X, f.RealX)
	}
}
