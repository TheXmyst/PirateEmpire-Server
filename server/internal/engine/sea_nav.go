package engine

import (
	"math"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/seanav"
	"github.com/google/uuid"
)

// Contournement des îles (11/12/2026) : les flottes des joueurs ne
// traversent plus les îles. Les obstacles sont refaits à chaque tick (verrou
// du monde pris).
var (
	fleetNav       = seanav.NewNavigator()
	navSeaIslands  map[uuid.UUID][]seanav.Island
	navIslandToSea map[uuid.UUID]uuid.UUID
)

// buildNavObstacles : îles de chaque mer. Verrou du monde pris.
func buildNavObstacles(islands []domain.Island) {
	bySea := make(map[uuid.UUID][]seanav.Island)
	toSea := make(map[uuid.UUID]uuid.UUID, len(islands))
	for i := range islands {
		is := &islands[i]
		bySea[is.SeaID] = append(bySea[is.SeaID], seanav.Island{X: float64(is.X), Y: float64(is.Y)})
		toSea[is.ID] = is.SeaID
	}
	navSeaIslands, navIslandToSea = bySea, toSea
}

// navNext : point à viser pour aller de (x, y) à (gx, gy) sans traverser
// d'île (la destination si la route est libre). Rien dans l'océan primordial.
func navNext(f *domain.Fleet, x, y, gx, gy float64) (float64, float64) {
	if f == nil || f.InOcean() || navSeaIslands == nil {
		return gx, gy
	}
	sea, ok := navIslandToSea[f.IslandID]
	if !ok {
		return gx, gy
	}
	return fleetNav.Next(f.ID.String(), x, y, gx, gy, navSeaIslands[sea])
}

// navDir : direction unitaire vers le prochain point du chemin, et la
// distance jusqu'à ce point.
func navDir(f *domain.Fleet, x, y, gx, gy float64) (ux, uy, d float64) {
	wx, wy := navNext(f, x, y, gx, gy)
	dx, dy := wx-x, wy-y
	d = math.Hypot(dx, dy)
	if d == 0 {
		return 0, 0, 0
	}
	return dx / d, dy / d, d
}
