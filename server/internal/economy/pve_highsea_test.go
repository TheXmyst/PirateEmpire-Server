package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/seanav"
	"github.com/google/uuid"
)

// 11/12/2026 : les Krakens ne bougent pas, et les autres cibles patrouillent
// sans jamais passer sur une île.
func TestElitesStillAndTargetsAvoidIslands(t *testing.T) {
	loadPveTestConfigs(t)
	sea := uuid.New()
	islands := seaSlotsForTest()[:50]
	player := uuid.New()
	start := GetSeaPveTargets(player, sea, islands)
	pos := map[uuid.UUID][2]float64{}
	for _, x := range start {
		pos[x.ID] = [2]float64{x.RealX, x.RealY}
	}
	var obs []seanav.Island
	for _, is := range islands {
		obs = append(obs, seanav.Island{X: is.X, Y: is.Y})
	}
	moved := 0
	for tick := 0; tick < 3000; tick++ { // 5 minutes de jeu
		UpdatePveTargetSimulation(0.1, nil)
		if tick%10 != 0 {
			continue
		}
		for _, x := range GetSeaPveTargets(player, sea, nil) {
			if x.Elite != "" {
				if p := pos[x.ID]; p[0] != x.RealX || p[1] != x.RealY || x.Speed != 0 {
					t.Fatalf("le Kraken %s a bougé", x.Name)
				}
				continue
			}
			if p, ok := pos[x.ID]; ok && (p[0] != x.RealX || p[1] != x.RealY) {
				moved++
			}
			if seanav.Inside(x.RealX, x.RealY, obs) {
				t.Fatalf("%s (palier %d) sur une île en %.0f, %.0f", x.Name, x.Tier, x.RealX, x.RealY)
			}
		}
	}
	if moved == 0 {
		t.Errorf("aucune cible normale n'a patrouillé")
	}
}
