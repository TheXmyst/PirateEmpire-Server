package game

import (
	"errors"
	"math"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/client/internal/seanav"
)

// Flottes et îles des autres joueurs en mer.
//
// Avant, la liste n'était lue qu'une fois en arrivant en mer : les flottes
// des autres restaient figées là où elles étaient, et ne disparaissaient pas
// en rentrant au port. Maintenant :
//   - les flottes sont relues toutes les 2 s (route légère /sea/fleets) ;
//   - les îles toutes les 30 s (/pvp/targets) ;
//   - entre deux réponses, chaque flotte glisse vers sa destination à sa
//     vitesse mesurée, puis se recale en douceur sur la position du serveur ;
//   - une flotte absente de la réponse (rentrée, coulée, passée par la porte)
//     disparaît.
const (
	seaFleetsEvery  = 2 * time.Second
	seaIslandsEvery = 30 * time.Second
	// seaFleetsOldServerEvery : serveur sans /sea/fleets, on relit tout.
	seaFleetsOldServerEvery = 3 * time.Second
	// Au-delà de cet écart, la flotte est replacée d'un coup (au lieu de
	// traverser la carte pour rattraper sa position).
	seaFleetSnapDist = 300.0
	// Vitesse du recalage sur la position du serveur (par seconde).
	seaFleetBleedRate = 2.0
)

// pollSeaPlayers : appelé à chaque image en mer.
func (g *Game) pollSeaPlayers() {
	if g.player == nil || len(g.player.Islands) == 0 {
		return
	}
	now := time.Now()
	if g.ui.SeaFleetsUnsupported {
		if now.Sub(g.ui.SeaFleetsAt) > seaFleetsOldServerEvery && !g.ui.PvpTargetsBusy {
			g.ui.SeaFleetsAt = now
			g.loadPvpTargets()
		}
		return
	}
	// Îles (et premier chargement). Dans l'océan il n'y a pas d'îles : seul
	// le premier chargement compte.
	if g.ui.PvpIslandsAt.IsZero() || (!g.ui.OceanView && now.Sub(g.ui.PvpIslandsAt) > seaIslandsEvery) {
		if !g.ui.PvpTargetsBusy {
			g.ui.PvpIslandsAt = now
			g.loadPvpTargets()
		}
	}
	if now.Sub(g.ui.SeaFleetsAt) > seaFleetsEvery && !g.ui.SeaFleetsBusy {
		g.ui.SeaFleetsAt = now
		g.loadSeaFleets()
	}
}

// resetSeaPlayersPoll : tout redemander au serveur tout de suite.
func (g *Game) resetSeaPlayersPoll() {
	g.ui.SeaFleetsAt = time.Time{}
	g.ui.PvpIslandsAt = time.Time{}
}

// loadSeaFleets relit les flottes des autres joueurs (/sea/fleets).
func (g *Game) loadSeaFleets() {
	g.ui.SeaFleetsBusy = true
	go func() {
		defer func() { g.ui.SeaFleetsBusy = false }()
		inOcean := g.ui.OceanView
		fleets, err := g.api.GetSeaFleets(inOcean)
		if errors.Is(err, client.ErrSeaFleetsUnsupported) {
			g.ui.SeaFleetsUnsupported = true
			return
		}
		if err != nil || inOcean != g.ui.OceanView {
			return
		}
		g.applySeaPlayers(fleets, true)
	}()
}

// applySeaPlayers range une réponse du serveur dans g.ui.PvpTargets.
// fleetsOnly : la réponse ne contient que des flottes (/sea/fleets), on
// garde les îles déjà connues. Sinon (/pvp/targets) on prend ses îles, et
// ses flottes seulement si /sea/fleets n'est pas disponible ou pas encore lu.
func (g *Game) applySeaPlayers(fresh []domain.PveTarget, fleetsOnly bool) {
	g.ui.PvpTargetsMutex.Lock()
	defer g.ui.PvpTargetsMutex.Unlock()
	keepFleets := !fleetsOnly && !g.ui.SeaFleetsUnsupported && g.ui.SeaFleetsLoaded
	g.ui.PvpTargets = mergeSeaPlayers(g.ui.PvpTargets, fresh, fleetsOnly, keepFleets, time.Now(), g.seaSnapping())
	if fleetsOnly {
		g.ui.SeaFleetsLoaded = true
	}
}

// mergeSeaPlayers construit la nouvelle liste (îles puis flottes).
//   - fleetsOnly : fresh ne contient que des flottes, on garde les îles d'old ;
//   - keepFleets : on garde les flottes d'old (fresh n'apporte que les îles).
//
// Une flotte déjà affichée garde sa position à l'écran (elle glissera vers
// la position du serveur), sauf si l'écart est énorme ou si snap est vrai.
// Sa vitesse est mesurée entre deux positions du serveur : elle tient ainsi
// compte du vent, du rhum et du capitaine, que le client ne connaît pas.
func mergeSeaPlayers(old, fresh []domain.PveTarget, fleetsOnly, keepFleets bool, now time.Time, snap bool) []domain.PveTarget {
	out := make([]domain.PveTarget, 0, len(fresh)+len(old))
	islands := fresh
	if fleetsOnly {
		islands = old
	}
	for _, t := range islands {
		if !t.IsFleet {
			out = append(out, t)
		}
	}
	if keepFleets {
		for _, t := range old {
			if t.IsFleet {
				out = append(out, t)
			}
		}
		return out
	}

	prev := make(map[string]*domain.PveTarget, len(old))
	for i := range old {
		if old[i].IsFleet {
			prev[old[i].ID] = &old[i]
		}
	}
	for _, nf := range fresh {
		if !nf.IsFleet {
			continue
		}
		f := nf
		f.SrvX, f.SrvY, f.SrvAt = nf.X, nf.Y, now
		f.RealX, f.RealY = nf.X, nf.Y
		if o := prev[nf.ID]; o != nil && !snap {
			if sameSeaGoal(o, &nf) && !o.SrvAt.IsZero() {
				if el := now.Sub(o.SrvAt).Seconds(); el >= 0.5 {
					measured := math.Hypot(nf.X-o.SrvX, nf.Y-o.SrvY) / el
					f.Speed = math.Min(measured, math.Max(nf.Speed*3, 1))
				} else {
					f.Speed = o.Speed
				}
			}
			if (o.RealX != 0 || o.RealY != 0) && math.Hypot(nf.X-o.RealX, nf.Y-o.RealY) <= seaFleetSnapDist {
				f.RealX, f.RealY = o.RealX, o.RealY
			}
		}
		out = append(out, f)
	}
	return out
}

// sameSeaGoal : même destination (ou toutes deux sans destination).
func sameSeaGoal(a, b *domain.PveTarget) bool {
	if (a.TargetX == nil) != (b.TargetX == nil) || (a.TargetY == nil) != (b.TargetY == nil) {
		return false
	}
	if a.TargetX != nil && *a.TargetX != *b.TargetX {
		return false
	}
	if a.TargetY != nil && *a.TargetY != *b.TargetY {
		return false
	}
	return true
}

// simulateSeaPlayerFleets fait avancer les flottes des autres joueurs entre
// deux réponses du serveur (appelé à chaque image en mer).
// obs : îles à contourner (11/12/2026).
func (g *Game) simulateSeaPlayerFleets(dt float64, obs []seanav.Island) {
	if dt > 0.1 {
		dt = 0.1
	}
	g.ui.PvpTargetsMutex.Lock()
	defer g.ui.PvpTargetsMutex.Unlock()
	for i := range g.ui.PvpTargets {
		stepSeaPlayerFleet(&g.ui.PvpTargets[i], dt, obs)
	}
}

// stepSeaPlayerFleet : X/Y = position estimée côté serveur, qui avance vers
// la destination à la vitesse mesurée ; RealX/RealY = position affichée, qui
// suit le même mouvement et se recale en douceur sur X/Y.
func stepSeaPlayerFleet(t *domain.PveTarget, dt float64, obs []seanav.Island) {
	if !t.IsFleet {
		return
	}
	if t.RealX == 0 && t.RealY == 0 {
		t.RealX, t.RealY = t.X, t.Y
	}
	if t.TargetX != nil && t.TargetY != nil && t.Speed > 0 {
		wx, wy := seaNavNext("pvp:"+t.ID, t.X, t.Y, *t.TargetX, *t.TargetY, obs)
		dx, dy := wx-t.X, wy-t.Y
		if d := math.Hypot(dx, dy); d > 0 {
			m := math.Min(d, t.Speed*dt)
			mx, my := dx/d*m, dy/d*m
			t.X += mx
			t.Y += my
			t.RealX += mx
			t.RealY += my
		}
	}
	bleed := 1 - math.Exp(-seaFleetBleedRate*dt)
	t.RealX += (t.X - t.RealX) * bleed
	t.RealY += (t.Y - t.RealY) * bleed
}

// seaPlayerFleetTypes : les navires à dessiner pour une flotte d'un joueur.
func seaPlayerFleetTypes(t *domain.PveTarget) []string {
	if len(t.Ships) > 0 {
		return t.Ships
	}
	return []string{"frigate", "sloop"} // serveur ancien : pas de composition
}

// seaTargetPos : position affichée d'une île ou d'une flotte de joueur.
func seaTargetPos(t *domain.PveTarget) (float64, float64) {
	if t.IsFleet && (t.RealX != 0 || t.RealY != 0) {
		return t.RealX, t.RealY
	}
	return t.X, t.Y
}
