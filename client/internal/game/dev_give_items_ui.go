package game

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/hajimehoshi/ebiten/v2"
)

// =============================================================================
//  MENU DEV : DONNER DES OBJETS  (dev_give_items_ui.go)
// =============================================================================
//
// Donne des objets du Sac (ou des tickets de recrutement) à un joueur, ou à
// soi-même si le pseudo est vide. Réservé aux admins : le serveur vérifie
// (GET /admin/items, POST /admin/give-items). Le joueur qui reçoit un objet
// a un message dans ses Annonces.
// =============================================================================

type giveAdminUI struct {
	open        bool
	to          string
	focusTo     bool
	focusQty    bool
	qtyText     string
	items       []client.AdminItem
	maxQty      int
	loading     bool
	busy        bool
	result, err string
	scrollY     float64
}

func (g *Game) openGiveAdmin() {
	a := &g.giveAdmin
	a.open = true
	a.err, a.result = "", ""
	if a.qtyText == "" {
		a.qtyText = "1"
	}
	if len(a.items) == 0 && !a.loading {
		a.loading = true
		go func() {
			defer func() { a.loading = false }()
			items, maxQty, err := g.api.AdminItems()
			if err != nil {
				a.err = err.Error()
				if strings.Contains(a.err, "404") {
					a.err += " (serveur pas encore à jour ?)"
				}
				return
			}
			a.items, a.maxQty = items, maxQty
		}()
	}
}

// giveQty : la quantité tapée, bornée entre 1 et le maximum du serveur.
func (g *Game) giveQty() int {
	a := &g.giveAdmin
	n, err := strconv.Atoi(strings.TrimSpace(a.qtyText))
	if err != nil || n < 1 {
		n = 1
	}
	if a.maxQty > 0 && n > a.maxQty {
		n = a.maxQty
	}
	return n
}

func (g *Game) setGiveQty(n int) {
	a := &g.giveAdmin
	if n < 1 {
		n = 1
	}
	if a.maxQty > 0 && n > a.maxQty {
		n = a.maxQty
	}
	a.qtyText = strconv.Itoa(n)
}

// updateGiveAdminInput : saisie clavier (PC) du pseudo et de la quantité.
func (g *Game) updateGiveAdminInput() {
	a := &g.giveAdmin
	if !g.showDevMenu || !a.open {
		a.focusTo, a.focusQty = false, false
		return
	}
	switch {
	case a.focusTo:
		typeInto(&a.to, 20)
	case a.focusQty:
		before := a.qtyText
		typeInto(&a.qtyText, 3)
		if _, err := strconv.Atoi(a.qtyText); err != nil && a.qtyText != "" {
			a.qtyText = before // chiffres seulement
		}
	}
	if isKeyJustPressed(ebiten.KeyEnter) || isKeyJustPressed(ebiten.KeyTab) {
		a.focusTo, a.focusQty = false, false
	}
}

func (g *Game) giveItem(it client.AdminItem) {
	a := &g.giveAdmin
	if a.busy {
		return
	}
	a.busy = true
	a.err, a.result = "", ""
	a.focusTo, a.focusQty = false, false
	to, qty := strings.TrimSpace(a.to), g.giveQty()
	go func() {
		defer func() { a.busy = false }()
		msg, err := g.api.AdminGiveItems(to, it.ID, qty)
		if err != nil {
			a.err = friendlyError(err)
			g.addDevLog("Échec du don : " + a.err)
			return
		}
		a.result = msg
		g.addDevLog(msg)
		if to == "" || (g.player != nil && strings.EqualFold(to, g.player.Username)) {
			g.fetchInventory() // le Sac à jour tout de suite
			go g.refreshStatusSoon()
		}
	}()
}

var giveCategoryLabel = map[string]string{
	"tickets": "Tickets de recrutement", "speedup": "Accélérateurs", "resource": "Caisses de ressources",
	"chest": "Coffres", "shield": "Boucliers", "summon_ticket": "Tickets garantis",
	"production_boost": "Boosts de production", "equipment": "Équipement de capitaine",
	"material": "Matériaux (montée de rareté)",
}

// drawGiveAdmin dessine la vue « Donner des objets » dans le panneau du menu dev.
func (g *Game) drawGiveAdmin(screen *ebiten.Image, panelX, panelY, panelW, panelH float64,
	btn func(x, y, bw, bh float64, label string, kind buttonKind) bool) {
	a := &g.giveAdmin
	x0 := panelX + 20
	w := panelW - 40
	y := panelY + 80

	uiSubtitle(screen, "Donner des objets", int(x0), int(y))
	if btn(panelX+panelW-20-110, y-4, 110, 28, "Retour", btnSecondary) {
		a.open = false
		a.focusTo, a.focusQty = false, false
		return
	}
	y += 30
	drawText(screen, "Pseudo vide = pour toi. Le joueur reçoit un message dans ses Annonces.",
		bodyFace(12, false), x0, y, themeMuted, alignLeft)
	y += 24

	click := isMouseJustPressed(ebiten.MouseButtonLeft)
	if click && isHovered(panelX, panelY, panelW, panelH) {
		a.focusTo, a.focusQty = false, false // un clic ailleurs retire le curseur
	}

	// Pseudo + quantité sur la même ligne.
	toW := w - 290
	registerTextField(textField{id: "admin-give-to", x: x0, y: y, w: toW, h: 34, value: &a.to, focused: a.focusTo, label: "Pseudo (vide = moi)"})
	drawInputField(screen, x0, y, toW, 34, a.to, "Pseudo (vide = moi)", a.focusTo)
	if click && isHovered(x0, y, toW, 34) {
		a.focusTo = true
	}
	qx := x0 + toW + 10
	if btn(qx, y, 34, 34, "−", btnSecondary) {
		g.setGiveQty(g.giveQty() - 1)
	}
	registerTextField(textField{id: "admin-give-qty", x: qx + 40, y: y, w: 70, h: 34, value: &a.qtyText, focused: a.focusQty, label: "Quantité", numeric: true})
	drawInputField(screen, qx+40, y, 70, 34, a.qtyText, "1", a.focusQty)
	if click && isHovered(qx+40, y, 70, 34) {
		a.focusQty = true
	}
	if btn(qx+116, y, 34, 34, "+", btnSecondary) {
		g.setGiveQty(g.giveQty() + 1)
	}
	if btn(qx+156, y, 60, 34, "×10", btnSecondary) {
		g.setGiveQty(g.giveQty() * 10)
	}
	if btn(qx+222, y, 58, 34, "1", btnSecondary) {
		g.setGiveQty(1)
	}
	y += 46

	// Résultat du dernier don.
	listBottom := panelY + panelH - 44
	msg, clr := a.result, themeGreen
	switch {
	case a.err != "":
		msg, clr = "Échec : "+a.err, themeOrange
	case a.busy:
		msg, clr = "Envoi au serveur…", themeOrange
	case msg == "":
		target := strings.TrimSpace(a.to)
		if target == "" {
			target = "toi"
		}
		msg, clr = fmt.Sprintf("Chaque « Donner » envoie %d exemplaire(s) à %s.", g.giveQty(), target), themeMuted
	}
	drawText(screen, ellipsize(msg, bodyFace(13, true), w), bodyFace(13, true), x0, listBottom+14, clr, alignLeft)

	// Liste des objets.
	listH := listBottom - y
	drawInset(screen, x0, y, w, listH)
	if len(a.items) == 0 {
		txt := "Chargement du catalogue…"
		if !a.loading {
			txt = "Catalogue indisponible."
		}
		drawText(screen, txt, bodyFace(13, false), x0+w/2, y+20, themeMuted, alignCenter)
		return
	}
	clip := clipTo(screen, x0, y+2, w, listH-4)
	const rowH, headH = 36.0, 26.0
	cy := y + 6 - a.scrollY
	lastCat := ""
	clickInList := click && isHovered(x0, y, w, listH)
	for _, it := range a.items {
		if it.Category != lastCat {
			lastCat = it.Category
			label := giveCategoryLabel[it.Category]
			if label == "" {
				label = it.Category
			}
			drawText(clip, label, bodyFace(12, true), x0+12, cy+6, themeGold, alignLeft)
			cy += headH
		}
		if cy+rowH >= y && cy <= y+listH {
			drawText(clip, ellipsize(it.Name, bodyFace(14, false), w-150), bodyFace(14, false), x0+16, cy+8, themeText, alignLeft)
			bx, by, bw, bh := x0+w-12-100, cy+3, 100.0, rowH-8
			kind := btnPrimary
			if a.busy {
				kind = btnDisabled
			}
			drawButton(clip, bx, by, bw, bh, "Donner", kind)
			if clickInList && !a.busy && isHovered(bx, by, bw, bh) {
				g.giveItem(it)
			}
		}
		cy += rowH
	}
	scrollRegion(screen, &a.scrollY, x0, y, w, listH, cy+a.scrollY-y+6)
}
