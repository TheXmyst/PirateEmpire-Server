package game

import (
	"image/color"
	"math"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// Océan primordial : la grande mer partagée par toutes les mers.
//
// Chaque mer a un passage au nord (sea_gate_x, sea_gate_y). Une flotte qui le
// franchit arrive dans l'océan, devant la porte de sa mer, et y croise les
// flottes des joueurs de toutes les mers. Le bouton « Océan primordial »
// (au-dessus de « Attaquer un joueur ») bascule la vue entre sa mer et
// l'océan.

const (
	oceanGateRadius   = 60.0 // taille d'un passage (unités de la carte)
	oceanTargetsEvery = 3 * time.Second
	oceanInfoEvery    = 30 * time.Second
)

// activeFleet : la flotte active du joueur (nil s'il n'en a pas).
func (g *Game) activeFleet() *domain.Fleet {
	if g.player == nil || len(g.player.Islands) == 0 || g.player.Islands[0].ActiveFleetID == nil {
		return nil
	}
	is := &g.player.Islands[0]
	for i := range is.Fleets {
		if is.Fleets[i].ID == *is.ActiveFleetID {
			return &is.Fleets[i]
		}
	}
	return nil
}

// fleetInView : la flotte navigue dans la zone affichée (sa mer ou l'océan).
func (g *Game) fleetInView(f *domain.Fleet) bool {
	return f.InOcean() == g.ui.OceanView
}

// loadOceanInfo : portes de l'océan (rafraîchies de temps en temps, une mer
// peut s'ouvrir pendant qu'on joue).
func (g *Game) loadOceanInfo() {
	if g.ui.OceanBusy {
		return
	}
	g.ui.OceanBusy = true
	g.ui.OceanLoadedAt = time.Now()
	go func() {
		defer func() { g.ui.OceanBusy = false }()
		info, err := g.api.GetOcean()
		if err != nil {
			g.Log("[OCEAN] info failed: %v", err)
			return
		}
		g.ui.Ocean = info
	}()
}

// updateOcean : appelé à chaque image en mer (UpdateWorldMapLogic).
func (g *Game) updateOcean() {
	if g.ui.Ocean == nil || time.Since(g.ui.OceanLoadedAt) > oceanInfoEvery {
		g.loadOceanInfo()
	}
	// Dans l'océan, les flottes des autres bougent : on les relit souvent.
	if g.ui.OceanView && time.Since(g.ui.OceanTargetsAt) > oceanTargetsEvery && !g.ui.PvpTargetsBusy {
		g.ui.OceanTargetsAt = time.Now()
		g.loadPvpTargets()
	}

	// La flotte active vient de franchir un passage : la vue la suit.
	g.ui.PlayerMutex.RLock()
	f := g.activeFleet()
	id, zone := "", ""
	if f != nil {
		id, zone = f.ID.String(), f.Zone
	}
	var fx, fy float64
	if f != nil && len(f.Ships) > 0 {
		fx, fy = f.Ships[0].X, f.Ships[0].Y
	}
	g.ui.PlayerMutex.RUnlock()
	if id != "" && id == g.ui.OceanActiveFleet && zone != g.ui.OceanActiveZone {
		inOcean := zone == domain.ZoneOcean
		if inOcean != g.ui.OceanView {
			g.setOceanView(inOcean)
			g.camX, g.camY = fx, fy
			if inOcean {
				g.showToast("Bienvenue dans l'océan primordial ! Ici, les flottes de toutes les mers se croisent.")
			} else {
				g.showToast("De retour dans ta mer.")
			}
		}
	}
	g.ui.OceanActiveFleet, g.ui.OceanActiveZone = id, zone
}

// setOceanView bascule entre sa mer et l'océan.
func (g *Game) setOceanView(on bool) {
	if g.ui.OceanView == on {
		return
	}
	g.ui.OceanView = on
	g.ui.PvpTargets = nil // les cibles de l'autre vue ne valent plus rien
	g.ui.HoverPvpTarget = ""
	g.ui.ShowPvpUI = false
	g.clearSeaNavMarker()
	g.ui.OceanTargetsAt = time.Time{}
	g.loadPvpTargets()
}

// centerOceanView : caméra sur la porte de sa mer (océan) ou sur son île.
func (g *Game) centerOceanView() {
	g.camZoom = 1
	if g.ui.OceanView {
		if g.ui.Ocean != nil {
			g.camX, g.camY = g.ui.Ocean.MyGate.X, g.ui.Ocean.MyGate.Y
		}
		return
	}
	if g.player != nil && len(g.player.Islands) > 0 {
		g.camX, g.camY = float64(g.player.Islands[0].X), float64(g.player.Islands[0].Y)
	}
}

// ---------- Bouton « Océan primordial » / « Retour à ma mer » ----------

func (g *Game) oceanButtonRect() (x, y, w, h float64) {
	px, py, pw, _ := g.pvpButtonRect()
	w, h = pw, 46
	return px, py - h - 10, w, h
}

func (g *Game) oceanButtonHit(mx, my float64) bool {
	x, y, w, h := g.oceanButtonRect()
	return mx >= x && mx <= x+w && my >= y && my <= y+h
}

func (g *Game) drawOceanButton(screen *ebiten.Image) {
	x, y, w, h := g.oceanButtonRect()
	label, kind := "Océan primordial", btnPrimary
	if g.ui.OceanView {
		label, kind = "Retour à ma mer", btnSecondary
	}
	drawButton(screen, x, y, w, h, label, kind)
	if isHovered(x, y, w, h) && isMouseJustPressed(ebiten.MouseButtonLeft) && !g.IsModalOpen() {
		g.setOceanView(!g.ui.OceanView)
		g.centerOceanView()
		if g.ui.OceanView && g.ui.Ocean != nil && g.ui.Ocean.Blocked != "" {
			g.showToast(g.ui.Ocean.Blocked)
		}
	}
}

// ---------- Passages ----------

// gatesInView : les passages à dessiner dans la vue actuelle.
func (g *Game) gatesInView() []seaGateView {
	info := g.ui.Ocean
	if info == nil {
		return nil
	}
	if !g.ui.OceanView {
		return []seaGateView{{x: info.SeaGateX, y: info.SeaGateY, title: "Passage", sub: "Vers l'océan primordial", mine: true}}
	}
	out := make([]seaGateView, 0, len(info.Gates))
	for _, gt := range info.Gates {
		mine := gt.SeaID == info.MyGate.SeaID
		v := seaGateView{x: gt.X, y: gt.Y, title: gt.SeaName, sub: "Porte d'une autre mer", mine: mine}
		if mine {
			v.sub = "Porte de ta mer"
		}
		out = append(out, v)
	}
	return out
}

type seaGateView struct {
	x, y       float64
	title, sub string
	mine       bool
}

// drawSeaGates : tourbillons des passages (sous les navires) et leurs plaques.
func (g *Game) drawSeaGates(screen *ebiten.Image, labels *[]seaLabel, t float64) {
	s := &g.sea
	for _, gv := range g.gatesInView() {
		sx, sy := g.seaToScreen(gv.x, gv.y)
		R := oceanGateRadius * g.camZoom
		W, H := float64(g.screenWidth), float64(g.screenHeight)
		if sx < -R*2 || sy < -R*2 || sx > W+R*2 || sy > H+R*2 {
			continue
		}
		// Tourbillon : creux sombre et trois bras d'écume qui tournent.
		s.ellipse(screen, sx, sy, R*1.15, R*0.66, 0, 0.01, 0.06, 0.14, 0.6)
		s.ellipse(screen, sx, sy, R*0.7, R*0.4, 0, 0.0, 0.03, 0.08, 0.6)
		arm := color.NRGBA{170, 215, 245, 255}
		if gv.mine {
			arm = color.NRGBA{240, 205, 120, 255}
		}
		const steps = 28
		for a := 0; a < 3; a++ {
			px, py := sx, sy
			for i := 1; i <= steps; i++ {
				k := float64(i) / steps
				th := -t*1.6 + float64(a)*2*math.Pi/3 + k*2.6*math.Pi
				x := sx + R*1.1*k*math.Cos(th)
				y := sy + R*0.62*k*math.Sin(th)
				c := arm
				c.A = uint8(40 + 200*k*(1-k)*1.6)
				vector.StrokeLine(screen, float32(px), float32(py), float32(x), float32(y), float32(math.Max(1, 4*k*g.camZoom)), c, vecAA)
				px, py = x, y
			}
		}
		accent := color.NRGBA{90, 160, 230, 255}
		if gv.mine {
			accent = color.NRGBA{227, 181, 83, 255}
		}
		lx, ly := g.seaToScreen(gv.x, gv.y-oceanGateRadius*1.2)
		*labels = append(*labels, seaLabel{x: lx, y: ly, title: gv.title, sub: gv.sub, accent: accent})
	}
}

// gateHit : le clic tombe sur le passage que la flotte active peut franchir
// (le passage de sa mer, ou la porte de sa mer dans l'océan).
func (g *Game) gateHit(mx, my float64) (float64, float64, bool) {
	for _, gv := range g.gatesInView() {
		if !gv.mine {
			continue
		}
		sx, sy := g.seaToScreen(gv.x, gv.y)
		R := math.Max(oceanGateRadius*g.camZoom, 24)
		if math.Hypot(mx-sx, (my-sy)*1.6) <= R {
			return gv.x, gv.y, true
		}
	}
	return 0, 0, false
}

// handleGateClick : repère sur le passage + bouton « Franchir le passage ».
func (g *Game) handleGateClick(gx, gy float64) {
	f := g.activeFleet()
	if f == nil {
		g.showToast("Choisis d'abord une flotte active dans le menu Flotte.")
		return
	}
	if !g.ui.OceanView && f.InOcean() {
		g.showToast("Ta flotte active est déjà dans l'océan primordial.")
		return
	}
	if g.ui.OceanView && !f.InOcean() {
		g.showToast("Ta flotte active est dans ta mer : fais-la passer par le passage au nord de ta mer.")
		return
	}
	switch f.State {
	case domain.FleetStateTravelingToAttack, domain.FleetStateReturningFromAttack, domain.FleetStateChasingPvP:
		g.showToast("Ta flotte est en plein combat.")
		return
	}
	if !g.ui.OceanView && g.ui.Ocean != nil && g.ui.Ocean.Blocked != "" {
		g.showToast(g.ui.Ocean.Blocked)
		return
	}
	g.ui.ShowSeaNavMarker = true
	g.ui.NavFreeConfirmTargetX = int(gx)
	g.ui.NavFreeConfirmTargetY = int(gy)
	g.ui.NavFreeConfirmType = "gate"
}

// confirmGate : la flotte active file vers le passage et le franchit.
func (g *Game) confirmGate() {
	f := g.activeFleet()
	g.clearSeaNavMarker()
	if f == nil {
		return
	}
	fid := f.ID.String()
	toOcean := !f.InOcean()
	send := func() {
		go func() {
			if err := g.api.PassGate(fid); err != nil {
				g.showToast(friendlyError(err))
				return
			}
			if toOcean {
				g.showToast("Cap sur le passage ! Ta flotte entrera dans l'océan primordial en l'atteignant.")
			} else {
				g.showToast("Cap sur la porte de ta mer !")
			}
			g.loadPlayerData()
		}()
	}
	if f.State == domain.FleetStateIdle {
		g.withRum(fid, send) // départ du port : rhum à bord d'abord
		return
	}
	send()
}

// oceanZoneLabel : petit texte pour la plaque d'une flotte qui file vers un
// passage.
func oceanZoneLabel(f *domain.Fleet) string {
	if !f.GateTransit {
		return ""
	}
	if f.InOcean() {
		return "Vers sa mer"
	}
	return "Vers l'océan"
}

// fleetGoal : là où la flotte va vraiment, pour l'animation. Une flotte qui
// rentre depuis l'océan file d'abord vers la porte de sa mer (le serveur
// garde l'île comme destination finale).
func (g *Game) fleetGoal(f *domain.Fleet) (*float64, *float64) {
	if f.TargetX == nil || f.TargetY == nil {
		return nil, nil
	}
	if f.InOcean() && f.State == domain.FleetStateReturning && g.ui.Ocean != nil {
		x, y := g.ui.Ocean.MyGate.X, g.ui.Ocean.MyGate.Y
		return &x, &y
	}
	x, y := float64(*f.TargetX), float64(*f.TargetY)
	return &x, &y
}
