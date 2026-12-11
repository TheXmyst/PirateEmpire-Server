package game

import (
	"fmt"
	"math"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/hajimehoshi/ebiten/v2"
)

// =============================================================================
//  RHUM À BORD  (rum_gate_ui.go)
// =============================================================================
//
// Avant chaque départ (naviguer, spot de récolte, PvE, PvP, interception), on
// vérifie le rhum de la flotte. Si elle a moins de 2 h d'autonomie, une
// fenêtre montre les malus et propose d'en charger (seulement au port de son
// île). Le serveur garde ensuite jusqu'à 4 h de rhum à bord au retour.
//
// Mêmes chiffres que le serveur (economy/naval.go) : chaque navire boit
// rum_per_hour de configs/ships.json (20 pour un sloop, 150 pour un vaisseau
// de guerre, voir ship_catalog.go), réserve gardée = 4 h.
// =============================================================================

const (
	rumGateMinHours  = 2.0  // pas de fenêtre au-delà
	rumReserveHours  = 4.0  // « Remplir » (= ce que le serveur garde au retour)
	rumSeaPassLength = 10 * time.Minute
)

type rumGateUI struct {
	open      bool
	fleetID   string
	action    func() // le départ en attente
	busy      bool
	err       string
	confirm   bool      // 2e clic demandé pour partir sans rhum
	openedAt  time.Time // le clic qui ouvre la fenêtre ne doit pas la traverser
	retry     bool      // rhum chargé : relancer le départ à la prochaine mise à jour
	seaPasses map[string]time.Time
}

// rumHours : autonomie de la flotte en heures (sans la réduction du capitaine).
func rumHours(f *domain.Fleet) float64 {
	perHour := fleetRumPerHour(f)
	if len(f.Ships) == 0 || perHour <= 0 {
		return math.Inf(1)
	}
	return f.Cargo[domain.Rum] / perHour
}

// formatRumHours : « 1 h 30 », « 45 min ».
func formatRumHours(h float64) string {
	m := int(h * 60)
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %02d", m/60, m%60)
}

func (g *Game) rumFleet(id string) *domain.Fleet {
	if g.player == nil || len(g.player.Islands) == 0 {
		return nil
	}
	fl := g.player.Islands[0].Fleets
	for i := range fl {
		if fl[i].ID.String() == id {
			return &fl[i]
		}
	}
	return nil
}

func fleetDocked(f *domain.Fleet) bool {
	return f.State == "" || f.State == domain.FleetStateIdle
}

// withRum fait passer un départ par la fenêtre « Rhum à bord » si besoin.
// action contient tout ce qu'il faut (identifiants déjà copiés) : elle peut
// partir plus tard, après un chargement.
func (g *Game) withRum(fleetID string, action func()) {
	f := g.rumFleet(fleetID)
	if f == nil || len(f.Ships) == 0 || rumHours(f) >= rumGateMinHours {
		action()
		return
	}
	if !fleetDocked(f) {
		// En mer, on ne peut pas charger : on prévient une fois quand la cale
		// est vide, puis on laisse la flotte tranquille un moment.
		if f.Cargo[domain.Rum] > 0 || time.Now().Before(g.rum.seaPasses[fleetID]) {
			action()
			return
		}
	}
	g.rum = rumGateUI{open: true, fleetID: fleetID, action: action, openedAt: time.Now(), seaPasses: g.rum.seaPasses}
}

func (g *Game) closeRumGate() {
	g.rum.open, g.rum.action, g.rum.confirm, g.rum.err = false, nil, false, ""
}

func (g *Game) rumGateGo() {
	a := g.rum.action
	if f := g.rumFleet(g.rum.fleetID); f != nil && !fleetDocked(f) {
		if g.rum.seaPasses == nil {
			g.rum.seaPasses = map[string]time.Time{}
		}
		g.rum.seaPasses[g.rum.fleetID] = time.Now().Add(rumSeaPassLength)
	}
	g.closeRumGate()
	if a != nil {
		a()
	}
}

// updateRumGate : relance le départ après un chargement réussi.
func (g *Game) updateRumGate() {
	if !g.rum.open {
		return
	}
	if g.rum.retry {
		g.rum.retry = false
		g.rumGateGo()
		return
	}
	if consumeEscape() && !g.rum.busy {
		g.closeRumGate()
	}
}

// rumLoadAmount : combien charger pour atteindre `hours` d'autonomie, et si
// c'est possible (assez de rhum sur l'île et de place dans la cale).
func (g *Game) rumLoadAmount(f *domain.Fleet, hours float64, partial bool) (float64, bool) {
	need := math.Ceil(hours*fleetRumPerHour(f) - f.Cargo[domain.Rum])
	if need <= 0 {
		return 0, false
	}
	stock := 0.0
	if g.player != nil && len(g.player.Islands) > 0 {
		stock = math.Floor(g.player.Islands[0].Resources[domain.Rum])
	}
	free := math.Floor(f.CargoFree)
	if !partial {
		return need, need <= stock && need <= free
	}
	amt := math.Min(need, math.Min(stock, free))
	return amt, amt > 0
}

func (g *Game) rumLoad(f *domain.Fleet, amount float64) {
	if g.rum.busy || g.player == nil || len(g.player.Islands) == 0 {
		return
	}
	g.rum.busy, g.rum.err = true, ""
	fid, iid := f.ID, g.player.Islands[0].ID
	go func() {
		defer func() { g.rum.busy = false }()
		g.api.IslandID = iid
		resp, err := g.api.TransferToFleet(fid, domain.Rum, amount)
		if err != nil {
			g.rum.err = friendlyError(err)
			return
		}
		is := &g.player.Islands[0]
		is.Resources = resp.IslandResources
		for i := range is.Fleets {
			if is.Fleets[i].ID == fid {
				is.Fleets[i].Cargo = resp.FleetCargo
				is.Fleets[i].CargoCapacity = resp.CargoCapacity
				is.Fleets[i].CargoUsed = resp.CargoUsed
				is.Fleets[i].CargoFree = resp.CargoFree
			}
		}
		g.showToast(fmt.Sprintf("%s rhum chargé à bord", formatThousands(amount)))
		g.rum.retry = true
	}()
}

// drawRumGate dessine la fenêtre et gère ses clics (appelée en dernier, voir
// Game.Draw : les fenêtres en dessous ne voient pas le clic).
func (g *Game) drawRumGate(screen *ebiten.Image) {
	if !g.rum.open {
		return
	}
	f := g.rumFleet(g.rum.fleetID)
	if f == nil {
		g.closeRumGate()
		return
	}
	docked := fleetDocked(f)
	rum := f.Cargo[domain.Rum]
	ships := len(f.Ships)

	panelW, panelH := 500.0, 470.0
	if !docked {
		panelH = 380
	}
	px, py := g.seaWindow(screen, panelW, panelH, "Rhum à bord")
	x, w := px+24, panelW-48
	y := py + 66
	click := isMouseJustPressed(ebiten.MouseButtonLeft) && time.Since(g.rum.openedAt) > 250*time.Millisecond

	name := f.Name
	if name == "" {
		name = "Ta flotte"
	}
	drawLabel(screen, name, x, y, 17, true, themeText)
	drawLabel(screen, fmt.Sprintf("%d navire(s) · boit %s rhum/h", ships, formatThousands(fleetRumPerHour(f))),
		x, y+24, 13, false, themeMuted)
	y += 52

	// État du rhum.
	if rum <= 0 {
		drawLabel(screen, "Aucun rhum à bord", x, y, 15, true, themeOrange)
	} else {
		drawLabel(screen, fmt.Sprintf("%s rhum à bord · environ %s d'autonomie", formatThousands(rum), formatRumHours(rumHours(f))),
			x, y, 15, true, themeGold)
	}
	y += 26

	// Malus.
	boxH := 96.0
	drawInset(screen, x, y, w, boxH)
	head := "Sans rhum, ta flotte subit :"
	if rum > 0 {
		head = "Quand le rhum sera épuisé :"
	}
	drawLabel(screen, head, x+14, y+12, 13, true, themeOrange)
	ly := y + 34
	for _, l := range []string{"vitesse -20 %", "moral qui baisse 2 fois plus vite en mer", "-20 en combat"} {
		drawLabel(screen, "• "+l, x+20, ly, 13, false, themeText)
		ly += 18
	}
	y += boxH + 16

	// Chargement (seulement au port de son île).
	if docked {
		stock := 0.0
		if len(g.player.Islands) > 0 {
			stock = g.player.Islands[0].Resources[domain.Rum]
		}
		drawLabel(screen, fmt.Sprintf("Rhum sur ton île : %s · place libre en cale : %s",
			formatThousands(stock), formatThousands(f.CargoFree)), x, y, 13, false, themeMuted)
		y += 24
		bw, gap := (w-20)/3, 10.0
		opts := []struct {
			label string
			hours float64
			fill  bool
		}{{"Charger 1 h", 1, false}, {"Charger 2 h", 2, false}, {"Remplir (4 h)", rumReserveHours, true}}
		for i, o := range opts {
			bx := x + float64(i)*(bw+gap)
			amt, ok := g.rumLoadAmount(f, o.hours, o.fill)
			kind := btnPrimary
			if !ok || g.rum.busy {
				kind = btnDisabled
			}
			drawButton(screen, bx, y, bw, 40, o.label, kind)
			sub := "+" + formatThousands(amt) + " rhum"
			if amt <= 0 {
				sub = "déjà à bord"
			} else if !ok {
				sub = "pas assez"
			}
			drawText(screen, sub, bodyFace(12, false), bx+bw/2, y+48, themeMuted, alignCenter)
			if click && kind != btnDisabled && isHovered(bx, y, bw, 40) {
				g.rumLoad(f, amt)
				click = false
			}
		}
		y += 70
	} else {
		y = seaWrap(screen, "Ta flotte est en mer : le rhum se charge seulement au port de ton île.", x, y, w, 13, themeMuted)
		y += 6
	}

	msg, clr := "", themeMuted
	switch {
	case g.rum.err != "":
		msg, clr = "Échec : "+g.rum.err, themeOrange
	case g.rum.busy:
		msg = "Chargement du rhum…"
	}
	if msg != "" {
		seaWrap(screen, msg, x, y, w, 13, clr)
	}

	// Annuler / partir quand même.
	btnH := 42.0
	by := py + panelH - 62
	cw := 140.0
	gw := w - cw - 16
	goLabel, goKind := "Partir quand même", btnSecondary
	if rum <= 0 {
		goLabel, goKind = "Partir sans rhum", btnDanger
		if g.rum.confirm {
			goLabel = "Confirmer : partir sans rhum"
		}
	}
	if g.rum.busy {
		goKind = btnDisabled
	}
	drawButton(screen, x, by, cw, btnH, "Annuler", btnSecondary)
	drawButton(screen, x+cw+16, by, gw, btnH, goLabel, goKind)

	if !click {
		return
	}
	switch {
	case isHovered(x, by, cw, btnH):
		if !g.rum.busy {
			g.closeRumGate()
		}
	case goKind != btnDisabled && isHovered(x+cw+16, by, gw, btnH):
		if rum <= 0 && !g.rum.confirm {
			g.rum.confirm = true
			return
		}
		g.rumGateGo()
	}
}
