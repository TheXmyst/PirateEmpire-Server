package api

import (
	"math"
	"math/rand"
	"sort"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// Placement des îles dans une mer.
//
// Avant, chaque nouvelle île était tirée au hasard dans un carré de
// 1600 x 1600 avec 100 essais. Vers le 42e joueur d'une mer, plus aucun essai
// ne trouvait de place, et les derniers joueurs étaient posés dans un coin
// SANS test de distance : des îles se chevauchaient.
//
// Maintenant chaque mer a des emplacements fixes, en nid d'abeille (comme les
// alvéoles d'une ruche), tous à SeaSlotSpacing les uns des autres. Une
// nouvelle île prend un emplacement libre au hasard. Les îles déjà placées
// avant ce changement ne bougent pas : un emplacement trop proche d'une
// ancienne île est simplement considéré comme pris.

const (
	// SeaCapacity : nombre maximum d'îles (de joueurs) par mer.
	SeaCapacity = 50
	// SeaHalfSize : les îles restent entre -SeaHalfSize et +SeaHalfSize.
	SeaHalfSize = 800
	// SeaSlotSpacing : distance entre deux emplacements voisins.
	SeaSlotSpacing = 220
	// SeaMinIslandDistance : distance minimum entre deux îles.
	SeaMinIslandDistance = 200
)

type seaSlot struct{ X, Y int }

var (
	seaSlotsOnce sync.Once
	seaSlotsList []seaSlot
)

// seaSlots renvoie les emplacements d'une mer, du centre vers le bord.
func seaSlots() []seaSlot {
	seaSlotsOnce.Do(func() {
		rowStep := float64(SeaSlotSpacing) * math.Sqrt(3) / 2 // ~190
		rows := int(float64(SeaHalfSize) / rowStep)
		for r := -rows; r <= rows; r++ {
			y := int(math.Round(float64(r) * rowStep))
			offset := 0.0
			if r%2 != 0 {
				offset = SeaSlotSpacing / 2 // une ligne sur deux décalée
			}
			for x := -float64(SeaHalfSize) + offset; x <= SeaHalfSize; x += SeaSlotSpacing {
				seaSlotsList = append(seaSlotsList, seaSlot{X: int(math.Round(x)), Y: y})
			}
		}
		sort.SliceStable(seaSlotsList, func(i, j int) bool {
			a, b := seaSlotsList[i], seaSlotsList[j]
			return a.X*a.X+a.Y*a.Y < b.X*b.X+b.Y*b.Y
		})
	})
	return seaSlotsList
}

// freeSeaSlots : emplacements à au moins SeaMinIslandDistance de toutes les
// îles déjà présentes dans la mer.
func freeSeaSlots(islands []domain.Island) []seaSlot {
	minSq := SeaMinIslandDistance * SeaMinIslandDistance
	var free []seaSlot
	for _, s := range seaSlots() {
		ok := true
		for _, other := range islands {
			dx, dy := s.X-other.X, s.Y-other.Y
			if dx*dx+dy*dy < minSq {
				ok = false
				break
			}
		}
		if ok {
			free = append(free, s)
		}
	}
	return free
}

// pickSeaSlot choisit un emplacement libre au hasard. ok=false si la mer est
// pleine (déjà SeaCapacity îles, ou plus aucune place) : il faut alors ouvrir
// une nouvelle mer.
func pickSeaSlot(islands []domain.Island, rng *rand.Rand) (x, y int, ok bool) {
	if len(islands) >= SeaCapacity {
		return 0, 0, false
	}
	free := freeSeaSlots(islands)
	if len(free) == 0 {
		return 0, 0, false
	}
	s := free[rng.Intn(len(free))]
	return s.X, s.Y, true
}

// registerMu : une seule inscription à la fois. Sans ça, deux inscriptions
// simultanées pouvaient prendre le même pseudo, la même place, ou pousser une
// mer à 51 joueurs. Le serveur tourne en un seul processus, un verrou suffit.
var registerMu sync.Mutex
