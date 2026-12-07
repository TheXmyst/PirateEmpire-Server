package game

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"

	"github.com/hajimehoshi/ebiten/v2"
)

// Forge : fusion de 2 pièces d'équipement identiques du Sac contre des
// perles de corail. Réussite = une pièce au hasard du même emplacement, à la
// rareté au-dessus ; échec = seules les perles sont perdues.

type forgeUI struct {
	open    bool
	info    *client.ForgeInfo
	sel     string // id de la pièce choisie
	scrollY float64
	busy    bool
	msg     string
	ok      bool
	result  *client.InventoryItem // pièce obtenue à la dernière fusion
}

type forgeRow struct {
	it client.InventoryItem
	r  hudRect
}

type forgeLayout struct {
	win, close, list, panel, fuse hudRect
	rows                          []forgeRow
	contentH                      float64
}

const forgeRowH, forgeRowGap = 52.0, 6.0

// pearlColor : teinte des perles de corail.
var pearlColor = color.RGBA{250, 170, 160, 255}

// equipRarityRank : ordre des raretés d'équipement (commun en premier).
func equipRarityRank(r string) int {
	switch r {
	case "uncommon":
		return 1
	case "rare":
		return 2
	case "epic":
		return 3
	case "legendary":
		return 4
	}
	return 0
}

func equipSlotRank(s string) int {
	for i, x := range equipSlots {
		if x == s {
			return i
		}
	}
	return len(equipSlots)
}

// forgeItems : pièces d'équipement du Sac. Celles qu'on peut fusionner
// (au moins 2) d'abord, puis par rareté et emplacement.
func (g *Game) forgeItems() []client.InventoryItem {
	if g.inv.data == nil {
		return nil
	}
	var out []client.InventoryItem
	for _, it := range g.inv.data.Items {
		if it.Category == "equipment" && it.Qty > 0 {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Qty >= 2) != (b.Qty >= 2) {
			return a.Qty >= 2
		}
		if ra, rb := equipRarityRank(a.Rarity), equipRarityRank(b.Rarity); ra != rb {
			return ra < rb
		}
		if sa, sb := equipSlotRank(a.Slot), equipSlotRank(b.Slot); sa != sb {
			return sa < sb
		}
		return a.ID < b.ID
	})
	return out
}

func (g *Game) forgeLayout() forgeLayout {
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	w, h := math.Min(860, sw-40), math.Min(580, sh-40)
	L := forgeLayout{win: hudRect{(sw - w) / 2, (sh - h) / 2, w, h}}
	L.close = hudRect{L.win.x + w - 46, L.win.y + 11, 32, 32}
	top := L.win.y + 92
	lw := math.Floor((w - 60) * 0.46)
	L.list = hudRect{L.win.x + 20, top, lw, L.win.y + h - 20 - top}
	L.panel = hudRect{L.list.x + lw + 20, top, w - 60 - lw, L.list.h}
	L.fuse = hudRect{L.panel.x + (L.panel.w-200)/2, L.panel.y + L.panel.h - 112, 200, 40}

	y := L.list.y + 6 - g.forge.scrollY
	for _, it := range g.forgeItems() {
		L.rows = append(L.rows, forgeRow{it: it, r: hudRect{L.list.x + 6, y, L.list.w - 20, forgeRowH}})
		y += forgeRowH + forgeRowGap
	}
	L.contentH = float64(len(L.rows))*(forgeRowH+forgeRowGap) + 12
	return L
}

// forgeSelected : la pièce choisie (la première de la liste par défaut).
func (g *Game) forgeSelected(L forgeLayout) *client.InventoryItem {
	for i := range L.rows {
		if L.rows[i].it.ID == g.forge.sel {
			return &L.rows[i].it
		}
	}
	if len(L.rows) > 0 {
		return &L.rows[0].it
	}
	return nil
}

func (g *Game) forgeRule(rarity string) *client.ForgeFusionRule {
	if g.forge.info == nil {
		return nil
	}
	for i := range g.forge.info.Fusions {
		if g.forge.info.Fusions[i].From == rarity {
			return &g.forge.info.Fusions[i]
		}
	}
	return nil
}

func (g *Game) forgePearls() int {
	if g.forge.info != nil {
		return g.forge.info.Pearls
	}
	if g.inv.data != nil {
		return g.inv.data.CoralPearls
	}
	return 0
}

// forgeBlock : pourquoi la fusion de it est impossible ("" = possible).
func (g *Game) forgeBlock(it *client.InventoryItem) string {
	if it == nil {
		return "Choisis une pièce."
	}
	if it.Rarity == "legendary" {
		return "Une pièce légendaire est déjà au sommet."
	}
	rule := g.forgeRule(it.Rarity)
	if rule == nil {
		return "Chargement de la forge…"
	}
	if it.Qty < 2 {
		return "Il te faut 2 exemplaires de cette pièce dans ton Sac."
	}
	if p := g.forgePearls(); p < rule.Pearls {
		return fmt.Sprintf("Il te manque %d perles de corail.", rule.Pearls-p)
	}
	return ""
}

// DrawForgeUI dessine la fenêtre de la Forge.
func (g *Game) DrawForgeUI(screen *ebiten.Image) {
	if !g.forge.open {
		return
	}
	L := g.forgeLayout()
	win := L.win
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, win.x, win.y, win.w, win.h, "Forge")
	drawCloseButton(screen, L.close.x+16, L.close.y+16, 16)

	drawText(screen, "Fusionne 2 pièces identiques pour tenter d'obtenir une pièce plus rare.",
		bodyFace(13, false), win.x+22, win.y+58, themeMuted, alignLeft)
	pearls := fmt.Sprintf("Perles de corail : %s", formatThousands(float64(g.forgePearls())))
	px := win.x + win.w - 40 - textWidth(pearls, bodyFace(15, true)) - 22
	fillRoundRect(screen, px, win.y+58, 14, 14, 7, pearlColor)
	fillRoundRect(screen, px+3, win.y+61, 4, 4, 2, color.RGBA{255, 255, 255, 220})
	drawText(screen, pearls, bodyFace(15, true), win.x+win.w-40, win.y+57, themeGold, alignRight)

	// Liste des pièces du Sac.
	lr := L.list
	drawInset(screen, lr.x, lr.y, lr.w, lr.h)
	if len(L.rows) == 0 {
		msg, sub := "Aucune pièce d'équipement dans ton Sac.", "Les pièces retirées à tes capitaines reviennent ici."
		if g.inv.data == nil {
			msg, sub = "Ouverture du Sac…", ""
		}
		drawText(screen, msg, bodyFace(14, true), lr.x+lr.w/2, lr.y+26, themeText, alignCenter)
		for i, l := range wrapText(sub, bodyFace(12, false), lr.w-30) {
			drawText(screen, l, bodyFace(12, false), lr.x+lr.w/2, lr.y+52+float64(i)*lineH(15), themeMuted, alignCenter)
		}
	} else {
		scrollRegion(screen, &g.forge.scrollY, lr.x, lr.y, lr.w, lr.h, L.contentH)
		view := clipTo(screen, lr.x, lr.y+2, lr.w, lr.h-4)
		sel := g.forgeSelected(L)
		for _, row := range L.rows {
			r := row.r
			if r.y+r.h < lr.y || r.y > lr.y+lr.h {
				continue
			}
			drawCard(view, r.x, r.y, r.w, r.h, sel != nil && sel.ID == row.it.ID)
			clr := rarityColor(row.it.Rarity)
			drawIcon(view, "eq_"+row.it.Slot, r.x+24, r.y+r.h/2, 28, clr)
			tx := r.x + 46
			qty := fmt.Sprintf("x%d", row.it.Qty)
			qclr := color.Color(themeMuted)
			if row.it.Qty >= 2 && row.it.Rarity != "legendary" {
				qclr = themeGreen
			}
			drawText(view, qty, bodyFace(14, true), r.x+r.w-12, r.y+r.h/2-9, qclr, alignRight)
			tw := r.w - 46 - 12 - textWidth(qty, bodyFace(14, true)) - 10
			drawText(view, ellipsize(row.it.Name, bodyFace(13, true), tw), bodyFace(13, true), tx, r.y+7, clr, alignLeft)
			sub := rarityLabel(row.it.Rarity) + " · " + equipSlotName[row.it.Slot]
			drawText(view, ellipsize(sub, bodyFace(11, false), tw), bodyFace(11, false), tx, r.y+28, themeMuted, alignLeft)
		}
	}

	g.drawForgePanel(screen, L)
}

func (g *Game) drawForgePanel(screen *ebiten.Image, L forgeLayout) {
	p := L.panel
	drawCard(screen, p.x, p.y, p.w, p.h, false)
	it := g.forgeSelected(L)
	if it == nil {
		drawText(screen, "Choisis une pièce à gauche.", bodyFace(14, false), p.x+p.w/2, p.y+30, themeMuted, alignCenter)
		g.drawForgeMessage(screen, p)
		return
	}
	clr := rarityColor(it.Rarity)
	drawIcon(screen, "eq_"+it.Slot, p.x+42, p.y+44, 46, clr)
	tx, tw := p.x+80, p.w-96
	drawText(screen, ellipsize(it.Name, titleFace(20), tw), titleFace(20), tx, p.y+16, clr, alignLeft)
	drawText(screen, fmt.Sprintf("%s · %s · x%d dans le Sac", rarityLabel(it.Rarity), equipSlotName[it.Slot], it.Qty),
		bodyFace(12, false), tx, p.y+46, themeMuted, alignLeft)
	y := p.y + 84
	for _, l := range it.Lines {
		drawText(screen, "• "+l, bodyFace(13, false), p.x+20, y, themeText, alignLeft)
		y += lineH(18)
	}

	y += 10
	drawInset(screen, p.x+14, y, p.w-28, 132)
	if rule := g.forgeRule(it.Rarity); rule != nil && it.Rarity != "legendary" {
		f := bodyFace(13, false)
		drawText(screen, "Fusion", bodyFace(14, true), p.x+26, y+8, themeGold, alignLeft)
		drawText(screen, fmt.Sprintf("2 pièces identiques → 1 pièce « %s » au hasard", equipSlotName[it.Slot]),
			f, p.x+26, y+30, themeText, alignLeft)
		drawText(screen, "Rareté obtenue", f, p.x+26, y+52, themeMuted, alignLeft)
		drawText(screen, rarityLabel(rule.To), bodyFace(14, true), p.x+p.w-26, y+51, rarityColor(rule.To), alignRight)
		y += 20
		drawText(screen, "Chance de réussite", f, p.x+26, y+52, themeMuted, alignLeft)
		drawText(screen, fmt.Sprintf("%d %%", int(math.Round(rule.Chance*100))), bodyFace(14, true), p.x+p.w-26, y+51, themeText, alignRight)
		cost := color.Color(themeText)
		if g.forgePearls() < rule.Pearls {
			cost = themeRed
		}
		drawText(screen, "Coût", f, p.x+26, y+72, themeMuted, alignLeft)
		drawText(screen, fmt.Sprintf("%d perles de corail", rule.Pearls), bodyFace(14, true), p.x+p.w-26, y+71, cost, alignRight)
		drawText(screen, "Si ça rate : seules les perles sont perdues.", bodyFace(11, false), p.x+26, y+92, themeMuted, alignLeft)
	} else if it.Rarity == "legendary" {
		drawText(screen, "Légendaire : la rareté maximale.", bodyFace(14, true), p.x+p.w/2, y+36, rarityColor("legendary"), alignCenter)
		drawText(screen, "Cette pièce ne peut plus être fusionnée.", bodyFace(12, false), p.x+p.w/2, y+60, themeMuted, alignCenter)
	}

	block := g.forgeBlock(it)
	kind, label := btnPrimary, "Fusionner"
	if block != "" || g.forge.busy {
		kind = btnDisabled
	}
	if g.forge.busy {
		label = "La forge chauffe…"
	}
	drawButton(screen, L.fuse.x, L.fuse.y, L.fuse.w, L.fuse.h, label, kind)
	if block != "" && g.forge.msg == "" {
		drawText(screen, block, bodyFace(12, false), p.x+p.w/2, L.fuse.y+L.fuse.h+10, themeOrange, alignCenter)
	}
	g.drawForgeMessage(screen, p)
}

// drawForgeMessage : résultat de la dernière fusion, en bas du panneau.
func (g *Game) drawForgeMessage(screen *ebiten.Image, p hudRect) {
	if g.forge.msg == "" {
		return
	}
	clr := color.Color(themeOrange)
	if g.forge.ok {
		clr = themeGreen
	}
	if g.forge.result != nil {
		clr = rarityColor(g.forge.result.Rarity)
	}
	f := bodyFace(13, true)
	lines := wrapText(g.forge.msg, f, p.w-40)
	y := p.y + p.h - 12 - float64(len(lines))*lineH(17)
	for i, l := range lines {
		drawText(screen, l, f, p.x+p.w/2, y+float64(i)*lineH(17), clr, alignCenter)
	}
}

// openForgeUI ouvre la Forge et charge ses règles et le Sac.
func (g *Game) openForgeUI() {
	g.forge.open = true
	g.forge.scrollY = 0
	g.forge.msg, g.forge.result = "", nil
	if !g.inv.busy && (g.inv.data == nil || time.Since(g.inv.lastFetch) > 10*time.Second) {
		g.fetchInventory()
	}
	go func() {
		info, err := g.api.GetForge()
		if err != nil {
			g.Log("[FORGE] chargement impossible : %v", err)
			return
		}
		g.forge.info = info
	}()
}

// UpdateForgeUI : clics dans la Forge. Renvoie true si l'entrée a été utilisée.
func (g *Game) UpdateForgeUI() bool {
	if !g.forge.open {
		return false
	}
	if isKeyJustPressed(ebiten.KeyEscape) {
		g.forge.open = false
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return true
	}
	L := g.forgeLayout()
	mx, my := cursorPositionF()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		g.forge.open = false
		return true
	}
	if L.list.has(mx, my) {
		for _, row := range L.rows {
			if row.r.has(mx, my) {
				if g.forge.sel != row.it.ID {
					g.forge.msg, g.forge.result = "", nil
				}
				g.forge.sel = row.it.ID
				return true
			}
		}
		return true
	}
	it := g.forgeSelected(L)
	if L.fuse.has(mx, my) && !g.forge.busy && g.forgeBlock(it) == "" {
		g.fuseEquipment(it.ID)
	}
	return true
}

func (g *Game) fuseEquipment(itemID string) {
	g.forge.busy = true
	g.forge.sel = itemID
	g.forge.msg, g.forge.result = "", nil
	go func() {
		defer func() { g.forge.busy = false }()
		res, err := g.api.FuseEquipment(itemID)
		if err != nil {
			g.forge.msg, g.forge.ok = err.Error(), false
			return
		}
		g.forge.info = &res.Forge
		inv := res.Inventory
		g.inv.data = &inv
		g.inv.lastFetch = time.Now()
		g.forge.msg, g.forge.ok, g.forge.result = res.Message, res.Success, res.Result
		g.Log("[FORGE] %s", res.Message)
	}()
}
