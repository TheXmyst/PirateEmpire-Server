package game

import (
	"strconv"

	"github.com/TheXmyst/Sea-Dogs/client/internal/seanav"
)

// Contournement des îles (11/12/2026) : la prédiction des déplacements suit
// le même chemin que le serveur (paquet seanav, copie identique de celui du
// serveur), pour que les navires ne traversent plus les îles à l'écran.

// seaNav : chemins retenus (flottes, cibles PvE, flottes des autres joueurs).
var seaNav = seanav.NewNavigator()

// seaNavIslands : les îles de ta mer (ton île + celles des autres joueurs).
// Vide dans l'océan primordial (pas d'île). À appeler sans tenir
// PvpTargetsMutex.
func (g *Game) seaNavIslands() []seanav.Island {
	if g.ui.OceanView {
		return nil
	}
	var out []seanav.Island
	g.ui.PvpTargetsMutex.RLock()
	for i := range g.ui.PvpTargets {
		t := &g.ui.PvpTargets[i]
		if !t.IsFleet {
			out = append(out, seanav.Island{X: t.X, Y: t.Y})
		}
	}
	g.ui.PvpTargetsMutex.RUnlock()
	if g.player != nil && len(g.player.Islands) > 0 {
		is := g.player.Islands[0]
		out = append(out, seanav.Island{X: float64(is.X), Y: float64(is.Y)})
	}
	return out
}

// seaNavNext : point à viser maintenant (la destination si la route est libre).
func seaNavNext(key string, x, y, gx, gy float64, obs []seanav.Island) (float64, float64) {
	return seaNav.Next(key, x, y, gx, gy, obs)
}

func seaNavShipKey(fleetID string, ship int) string {
	return fleetID + "/" + strconv.Itoa(ship)
}
