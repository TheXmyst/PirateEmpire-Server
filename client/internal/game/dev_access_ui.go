package game

import (
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
)

// =============================================================================
//  MENU DEV : ACCÈS DÉVELOPPEUR  (dev_access_ui.go)
// =============================================================================
//
// L'admin donne ou retire l'accès au menu dev à d'autres joueurs. Un joueur
// dev a les triches sur son propre compte, sans aucun droit admin. Le serveur
// vérifie tout (GET/POST /admin/devs, handlers_dev_access.go) ; le joueur
// reçoit un message dans ses Annonces.
// =============================================================================

type devAccessUI struct {
	open        bool
	to          string
	focusTo     bool
	devs        []string
	loading     bool
	busy        bool
	result, err string
}

// hasDevMenu : le joueur peut ouvrir le menu dev (admin ou dev).
func (g *Game) hasDevMenu() bool {
	return g.player != nil && (g.player.IsAdmin || g.player.IsDev)
}

func (g *Game) openDevAccess() {
	a := &g.devAccess
	a.open = true
	a.err, a.result = "", ""
	g.reloadDevAccess()
}

func (g *Game) reloadDevAccess() {
	a := &g.devAccess
	if a.loading {
		return
	}
	a.loading = true
	go func() {
		defer func() { a.loading = false }()
		devs, err := g.api.AdminListDevs()
		if err != nil {
			a.err = err.Error()
			if strings.Contains(a.err, "404") {
				a.err += " (serveur pas encore à jour ?)"
			}
			return
		}
		a.devs = devs
	}()
}

func (g *Game) updateDevAccessInput() {
	a := &g.devAccess
	if !g.showDevMenu || !a.open {
		a.focusTo = false
		return
	}
	if a.focusTo {
		typeInto(&a.to, 20)
		if isKeyJustPressed(ebiten.KeyEnter) {
			g.setDevAccess(a.to, true)
		}
		if isKeyJustPressed(ebiten.KeyTab) {
			a.focusTo = false
		}
	}
}

func (g *Game) setDevAccess(name string, grant bool) {
	a := &g.devAccess
	name = strings.TrimSpace(name)
	if a.busy {
		return
	}
	if name == "" {
		a.err, a.result = "Écris le pseudo du joueur.", ""
		return
	}
	a.busy = true
	a.err, a.result = "", ""
	a.focusTo = false
	go func() {
		defer func() { a.busy = false }()
		msg, err := g.api.AdminSetDev(name, grant)
		if err != nil {
			a.err = err.Error()
			return
		}
		a.result = msg
		if grant {
			a.to = ""
		}
		g.addDevLog(msg)
		g.reloadDevAccess()
	}()
}

// drawDevAccess dessine la vue « Accès développeur » dans le panneau du menu dev.
func (g *Game) drawDevAccess(screen *ebiten.Image, panelX, panelY, panelW, panelH float64,
	btn func(x, y, bw, bh float64, label string, kind buttonKind) bool) {
	a := &g.devAccess
	x0 := panelX + 20
	w := panelW - 40
	y := panelY + 80

	uiSubtitle(screen, "Accès développeur", int(x0), int(y))
	if btn(panelX+panelW-20-110, y-4, 110, 28, "Retour", btnSecondary) {
		a.open = false
		a.focusTo = false
		return
	}
	y += 30
	drawText(screen, "Le joueur peut ouvrir ce menu et tricher sur son propre compte, sans droit admin.",
		bodyFace(12, false), x0, y, themeMuted, alignLeft)
	y += 18
	drawText(screen, "Il reçoit un message dans ses Annonces. Un retrait marche tout de suite.",
		bodyFace(12, false), x0, y, themeMuted, alignLeft)
	y += 26

	click := isMouseJustPressed(ebiten.MouseButtonLeft)
	if click && isHovered(panelX, panelY, panelW, panelH) {
		a.focusTo = false // un clic ailleurs retire le curseur
	}

	// Pseudo + bouton Donner sur la même ligne.
	bw := 120.0
	toW := w - bw - 10
	registerTextField(textField{id: "admin-dev-to", x: x0, y: y, w: toW, h: 34, value: &a.to, focused: a.focusTo, label: "Pseudo du joueur"})
	drawInputField(screen, x0, y, toW, 34, a.to, "Pseudo du joueur", a.focusTo)
	if click && isHovered(x0, y, toW, 34) {
		a.focusTo = true
	}
	kind := btnPrimary
	if a.busy {
		kind = btnDisabled
	}
	drawButton(screen, x0+toW+10, y, bw, 34, "Donner", kind)
	if !a.busy && click && isHovered(x0+toW+10, y, bw, 34) {
		g.setDevAccess(a.to, true)
	}
	y += 44

	if a.err != "" {
		drawText(screen, ellipsize(a.err, bodyFace(13, true), w), bodyFace(13, true), x0, y, themeRed, alignLeft)
	} else if a.result != "" {
		drawText(screen, ellipsize(a.result, bodyFace(13, true), w), bodyFace(13, true), x0, y, themeGreen, alignLeft)
	} else if a.busy {
		drawText(screen, "Envoi au serveur…", bodyFace(13, true), x0, y, themeOrange, alignLeft)
	}
	y += 28

	uiSubtitle(screen, "Joueurs avec l'accès dev", int(x0), int(y))
	y += 28
	rowH := 38.0
	listH := panelY + panelH - 20 - y
	drawInset(screen, x0, y, w, listH)
	switch {
	case a.loading && len(a.devs) == 0:
		drawText(screen, "Chargement…", bodyFace(13, false), x0+12, y+10, themeMuted, alignLeft)
	case len(a.devs) == 0:
		drawText(screen, "Personne pour l'instant.", bodyFace(13, false), x0+12, y+10, themeMuted, alignLeft)
	}
	maxRows := int((listH - 8) / rowH)
	for i, name := range a.devs {
		if i >= maxRows {
			drawText(screen, "…", bodyFace(13, false), x0+12, y+4+float64(i)*rowH, themeMuted, alignLeft)
			break
		}
		ry := y + 4 + float64(i)*rowH
		drawText(screen, name, bodyFace(14, true), x0+12, ry+8, themeText, alignLeft)
		if btn(x0+w-110, ry+2, 100, 30, "Retirer", btnDanger) {
			g.setDevAccess(name, false)
		}
	}
}
