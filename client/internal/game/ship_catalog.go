package game

import (
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
)

// Catalogue des navires lu sur le serveur (GET /ships/catalog), pour ne plus
// recopier coûts et stats dans le client (bug du Chantier, 11/12/2026). Tant
// qu'il n'est pas arrivé, les valeurs de repli de getAvailableShipTypes et
// shipRumPerHour servent.
var shipCatalogState struct {
	mu      sync.RWMutex
	ships   map[string]client.ShipCatalogEntry
	loading bool
	lastTry time.Time
}

// ensureShipCatalog : lance le chargement s'il manque (au plus un essai par 30 s).
func (g *Game) ensureShipCatalog() {
	if g == nil || g.api == nil {
		return
	}
	st := &shipCatalogState
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ships != nil || st.loading || time.Since(st.lastTry) < 30*time.Second {
		return
	}
	st.loading, st.lastTry = true, time.Now()
	go func() {
		ships, err := g.api.GetShipCatalog()
		st.mu.Lock()
		defer st.mu.Unlock()
		st.loading = false
		if err == nil && len(ships) > 0 {
			st.ships = ships
		}
	}()
}

// shipCatalogEntry : le navire du serveur, s'il est connu.
func shipCatalogEntry(shipType string) (client.ShipCatalogEntry, bool) {
	shipCatalogState.mu.RLock()
	defer shipCatalogState.mu.RUnlock()
	e, ok := shipCatalogState.ships[shipType]
	return e, ok
}

// shipRumPerHour : rhum bu par heure en mer (même valeur que le serveur).
func shipRumPerHour(shipType string) float64 {
	if e, ok := shipCatalogEntry(shipType); ok && e.RumPerHour > 0 {
		return e.RumPerHour
	}
	switch shipType {
	case "sloop":
		return 20
	case "brigantine":
		return 35
	case "frigate":
		return 55
	case "galleon":
		return 90
	case "manowar":
		return 150
	}
	return 72
}

// fleetRumPerHour : rhum bu par heure par toute la flotte.
func fleetRumPerHour(f *domain.Fleet) float64 {
	total := 0.0
	for _, s := range f.Ships {
		total += shipRumPerHour(s.Type)
	}
	return total
}
