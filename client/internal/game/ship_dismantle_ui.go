package game

// Démontage d'un navire au Chantier naval (demande de Kevin, 11/12/2026).
// Bouton « Démonter » sur les navires au port (hors flotte), puis une fenêtre
// qui demande l'aperçu au serveur (ressources rendues, surplus perdu si
// l'entrepôt est plein, capitaine et matelots rendus) avant de confirmer.

import (
	"fmt"
	"image/color"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
)

var dismantleUI struct {
	open     bool
	shipID   uuid.UUID
	shipName string
	loading  bool // aperçu ou démontage en cours
	preview  *client.DismantleResult
	done     *client.DismantleResult // démontage réussi
	err      string
}

// openDismantle : ouvre la fenêtre et demande l'aperçu au serveur.
func (g *Game) openDismantle(shipID uuid.UUID, name string) {
	dismantleUI.open = true
	dismantleUI.shipID = shipID
	dismantleUI.shipName = name
	dismantleUI.preview, dismantleUI.done, dismantleUI.err = nil, nil, ""
	dismantleUI.loading = true
	// Le clic qui ouvre la fenêtre ne doit pas cliquer dedans.
	pointer.clickForDraw = false
	go func() {
		res, err := g.api.DismantleShip(shipID, false)
		dismantleUI.loading = false
		if dismantleUI.shipID != shipID {
			return
		}
		if err != nil {
			dismantleUI.err = friendlyError(err)
			return
		}
		dismantleUI.preview = res
	}()
}

func (g *Game) confirmDismantle() {
	if dismantleUI.loading || dismantleUI.preview == nil {
		return
	}
	dismantleUI.loading = true
	shipID := dismantleUI.shipID
	go func() {
		res, err := g.api.DismantleShip(shipID, true)
		dismantleUI.loading = false
		if err != nil {
			dismantleUI.err = friendlyError(err)
			return
		}
		dismantleUI.done = res
		if captains, cerr := g.api.GetCaptains(); cerr == nil {
			g.captains = captains
		}
		g.refreshStatusAfterDevAction()
	}()
}

// dismantleButtonRect : bouton « Démonter » d'une carte de « Navires au port ».
func dismantleButtonRect(itemX, itemY, itemW, itemH float64) hudRect {
	bw, bh := 120.0, 34.0
	return hudRect{itemX + itemW - bw - 12, itemY + (itemH-bh)/2, bw, bh}
}

// DrawDismantleModal : fenêtre de confirmation, par-dessus le Chantier naval.
func (g *Game) DrawDismantleModal(screen *ebiten.Image) {
	if !dismantleUI.open {
		return
	}
	w, h := float64(g.screenWidth), float64(g.screenHeight)
	mw, mh := 520.0, 360.0
	mx, my := w/2-mw/2, h/2-mh/2
	scrollBlocker(mx, my, mw, mh)
	uiFillRect(screen, 0, 0, float32(w), float32(h), color.RGBA{0, 0, 0, 170}, vecAA)
	fillRoundRect(screen, mx+4, my+4, mw-8, mh-8, 14, color.RGBA{38, 27, 18, 255})
	draw9Slice(screen, g, mx, my, mw, mh, 16)

	title := "Démonter " + dismantleUI.shipName
	if dismantleUI.done != nil {
		title = dismantleUI.shipName + " est démonté"
	}
	drawText(screen, ellipsize(title, titleFace(22), mw-90), titleFace(22), mx+24, my+20, themeGold, alignLeft)
	closeCX, closeCY, closeR := mx+mw-34, my+32, 18.0
	drawCloseButton(screen, closeCX, closeCY, closeR)

	clicked := isMouseJustPressed(ebiten.MouseButtonLeft) && pointer.clickForDraw
	cx, cy := cursorPosition()
	fcx, fcy := float64(cx), float64(cy)
	if clicked && ((fcx-closeCX)*(fcx-closeCX)+(fcy-closeCY)*(fcy-closeCY) <= (closeR+6)*(closeR+6) ||
		fcx < mx || fcx > mx+mw || fcy < my || fcy > my+mh) {
		if !dismantleUI.loading || dismantleUI.preview == nil {
			dismantleUI.open = false
		}
		return
	}

	tx, ty := mx+24, my+66
	line := func(s string, clr color.Color, bold bool) {
		drawText(screen, ellipsize(s, bodyFace(14, bold), mw-48), bodyFace(14, bold), tx, ty, clr, alignLeft)
		ty += 24
	}

	res := dismantleUI.preview
	if dismantleUI.done != nil {
		res = dismantleUI.done
	}
	switch {
	case dismantleUI.err != "":
		line(dismantleUI.err, themeOrange, true)
	case res == nil:
		line("Calcul de ce que tu récupères…", themeMuted, false)
	default:
		if dismantleUI.done != nil {
			line("Tu as récupéré :", themeText, false)
		} else {
			line("Démonté pour de bon, il te rend la moitié de son coût :", themeText, false)
		}
		drawCost(screen, res.Added, nil, tx+12, ty)
		ty += 30
		if hasAny(res.Lost) {
			line("Entrepôt plein : ce surplus sera perdu", themeOrange, true)
			drawCost(screen, res.Lost, nil, tx+12, ty)
			ty += 30
		}
		if res.Captain != "" {
			line("Le capitaine "+res.Captain+" redevient libre.", themeGreen, false)
		}
		if res.Militia > 0 {
			line(fmt.Sprintf("%d matelots retournent dans la réserve de l'île.", res.Militia), themeGreen, false)
		}
	}

	// Boutons du bas.
	bh, by := 40.0, my+mh-64
	if dismantleUI.done != nil || dismantleUI.err != "" {
		ok := hudRect{mx + mw/2 - 80, by, 160, bh}
		drawButton(screen, ok.x, ok.y, ok.w, ok.h, "OK", btnPrimary)
		if clicked && ok.has(fcx, fcy) {
			dismantleUI.open = false
		}
		return
	}
	cancel := hudRect{mx + 24, by, 180, bh}
	confirm := hudRect{mx + mw - 24 - 200, by, 200, bh}
	drawButton(screen, cancel.x, cancel.y, cancel.w, cancel.h, "Annuler", btnSecondary)
	kind, label := btnDanger, "Démonter"
	if dismantleUI.loading || res == nil {
		kind = btnDisabled
		if res != nil {
			label = "Démontage…"
		}
	}
	drawButton(screen, confirm.x, confirm.y, confirm.w, confirm.h, label, kind)
	if clicked && cancel.has(fcx, fcy) && !(dismantleUI.loading && res != nil) {
		dismantleUI.open = false
	}
	if clicked && confirm.has(fcx, fcy) {
		g.confirmDismantle()
	}
}

func hasAny(m map[domain.ResourceType]float64) bool {
	for _, v := range m {
		if v > 0 {
			return true
		}
	}
	return false
}
