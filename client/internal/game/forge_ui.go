package game

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// Forge : fusion de 2 pièces d'équipement identiques du Sac contre des
// perles de corail. Réussite = une pièce au hasard du même emplacement, à la
// rareté au-dessus ; échec = seules les perles sont perdues.

type forgeUI struct {
	open    bool
	info    *client.ForgeInfo
	slots   [2]string // les 2 cases : id des pièces posées ("" = vide)
	scrollY float64
	busy    bool
	msg     string
	ok      bool
	failed  bool                  // dernière fusion ratée : croix rouge sur le résultat
	result  *client.InventoryItem // pièce obtenue à la dernière fusion
	flashAt time.Time             // début de l'éclat de réussite
}

type forgeRow struct {
	it client.InventoryItem
	r  hudRect
}

type forgeLayout struct {
	win, close, list, panel, fuse hudRect
	boxes                         [3]hudRect // case 1, case 2, résultat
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
	L.fuse = hudRect{L.panel.x + (L.panel.w-200)/2, L.panel.y + L.panel.h - 100, 200, 40}
	const box, gap = 88.0, 40.0
	bx := L.panel.x + (L.panel.w-(3*box+2*gap))/2
	for i := range L.boxes {
		L.boxes[i] = hudRect{bx + float64(i)*(box+gap), L.panel.y + 40, box, box}
	}

	y := L.list.y + 6 - g.forge.scrollY
	for _, it := range g.forgeItems() {
		L.rows = append(L.rows, forgeRow{it: it, r: hudRect{L.list.x + 6, y, L.list.w - 20, forgeRowH}})
		y += forgeRowH + forgeRowGap
	}
	L.contentH = float64(len(L.rows))*(forgeRowH+forgeRowGap) + 12
	return L
}

// forgeItem : la pièce id du Sac (nil si absente).
func forgeItem(L forgeLayout, id string) *client.InventoryItem {
	if id == "" {
		return nil
	}
	for i := range L.rows {
		if L.rows[i].it.ID == id {
			return &L.rows[i].it
		}
	}
	return nil
}

// forgeSyncSlots : vide les cases dont la pièce n'est plus dans le Sac
// (ou plus en 2 exemplaires pour la 2e case).
func (g *Game) forgeSyncSlots(L forgeLayout) {
	if g.inv.data == nil {
		return
	}
	s := &g.forge.slots
	if s[0] == "" && s[1] != "" {
		s[0], s[1] = s[1], ""
	}
	if it := forgeItem(L, s[0]); it == nil {
		s[0], s[1] = "", ""
	} else if s[1] != "" && (s[1] != s[0] || it.Qty < 2) {
		s[1] = ""
	}
}

// forgeSlotted : la pièce posée dans les cases (nil si aucune).
func (g *Game) forgeSlotted(L forgeLayout) *client.InventoryItem {
	return forgeItem(L, g.forge.slots[0])
}

// forgePlace : un clic sur une pièce de la liste la pose dans les cases.
func (g *Game) forgePlace(it client.InventoryItem) {
	f := &g.forge
	f.msg, f.result, f.failed = "", nil, false
	switch {
	case f.slots[0] != it.ID:
		f.slots = [2]string{it.ID, ""}
	case f.slots[1] == "":
		if it.Qty < 2 {
			f.msg, f.ok = "Il te faut un 2e exemplaire de cette pièce.", false
			return
		}
		f.slots[1] = it.ID
	}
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
		return "Pose 2 pièces identiques dans les cases."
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
	if g.forge.slots[1] == "" {
		return "Pose la 2e pièce dans la case vide."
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

	// Le compteur de perles va sur la ligne du titre, à gauche de la croix :
	// même avec un très grand nombre, il ne passe plus sur la phrase.
	pf := bodyFace(15, true)
	pearls := fmt.Sprintf("Perles de corail : %s", formatThousands(float64(g.forgePearls())))
	right := L.close.x - 18
	pw := textWidth(pearls, pf)
	px := right - pw - 22
	fillRoundRect(screen, px, win.y+22, 14, 14, 7, pearlColor)
	fillRoundRect(screen, px+3, win.y+25, 4, 4, 2, color.RGBA{255, 255, 255, 220})
	drawText(screen, pearls, pf, right, win.y+21, themeGold, alignRight)
	df := bodyFace(13, false)
	drawText(screen, ellipsize("Fusionne 2 pièces identiques pour tenter d'obtenir une pièce plus rare.", df, win.w-44),
		df, win.x+22, win.y+58, themeMuted, alignLeft)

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
		g.forgeSyncSlots(L)
		sel := g.forgeSlotted(L)
		for _, row := range L.rows {
			r := row.r
			if r.y+r.h < lr.y || r.y > lr.y+lr.h {
				continue
			}
			drawCard(view, r.x, r.y, r.w, r.h, sel != nil && sel.ID == row.it.ID)
			clr := rarityColor(row.it.Rarity)
			if !drawItemTileCentered(view, row.it.ID, row.it.Rarity, r.x+24, r.y+r.h/2, 36) {
				drawIcon(view, "eq_"+row.it.Slot, r.x+24, r.y+r.h/2, 28, clr)
			}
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
	it := g.forgeSlotted(L)
	drawText(screen, "Pose 2 pièces identiques dans les cases", bodyFace(12, false), p.x+p.w/2, p.y+14, themeMuted, alignCenter)

	// case + case = résultat
	b := L.boxes
	sym := titleFace(30)
	drawText(screen, "+", sym, (b[0].x+b[0].w+b[1].x)/2, b[0].y+b[0].h/2-18, themeGold, alignCenter)
	drawText(screen, "=", sym, (b[1].x+b[1].w+b[2].x)/2, b[0].y+b[0].h/2-18, themeGold, alignCenter)
	lf := bodyFace(11, false)
	for i := 0; i < 2; i++ {
		r := b[i]
		drawInset(screen, r.x, r.y, r.w, r.h)
		if g.forge.slots[i] == "" || it == nil {
			drawText(screen, "+", titleFace(26), r.x+r.w/2, r.y+r.h/2-16, color.NRGBA{224, 176, 74, 70}, alignCenter)
			continue
		}
		clr := rarityColor(it.Rarity)
		if !drawItemTile(screen, it.ID, it.Rarity, r.x+4, r.y+4, r.w-8) {
			strokeRoundRect(screen, r.x, r.y, r.w, r.h, 12, 2, clr)
			drawIcon(screen, "eq_"+it.Slot, r.x+r.w/2, r.y+r.h/2, r.w*0.55, clr)
		}
		drawText(screen, ellipsize(it.Name, lf, r.w+30), lf, r.x+r.w/2, r.y+r.h+6, clr, alignCenter)
	}
	g.drawForgeResultBox(screen, b[2], it)

	// Ce que donne la pièce posée.
	y := b[0].y + b[0].h + 34
	if it != nil {
		drawText(screen, fmt.Sprintf("%s · %s · x%d dans le Sac", rarityLabel(it.Rarity), equipSlotName[it.Slot], it.Qty),
			bodyFace(12, true), p.x+p.w/2, y, rarityColor(it.Rarity), alignCenter)
		y += lineH(20)
		for i, l := range wrapText(strings.Join(it.Lines, " · "), bodyFace(12, false), p.w-40) {
			if i == 2 {
				break
			}
			drawText(screen, l, bodyFace(12, false), p.x+p.w/2, y+float64(i)*lineH(16), themeText, alignCenter)
		}
	}

	// Coût, bouton, raison d'un refus.
	if it != nil {
		if rule := g.forgeRule(it.Rarity); rule != nil && it.Rarity != "legendary" {
			cost := color.Color(themeText)
			if g.forgePearls() < rule.Pearls {
				cost = themeRed
			}
			drawText(screen, fmt.Sprintf("Coût : %d perles de corail", rule.Pearls), bodyFace(14, true), p.x+p.w/2, L.fuse.y-48, cost, alignCenter)
			drawText(screen, "Si ça rate : seules les perles sont perdues.", bodyFace(11, false), p.x+p.w/2, L.fuse.y-26, themeMuted, alignCenter)
		}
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
		drawText(screen, block, bodyFace(12, false), p.x+p.w/2, L.fuse.y+L.fuse.h+12, themeOrange, alignCenter)
	}
	g.drawForgeMessage(screen, p)
}

// drawForgeResultBox : « ? » tant que les cases ne sont pas pleines, puis
// l'aperçu (rareté suivante + chance), la pièce obtenue ou une croix rouge.
func (g *Game) drawForgeResultBox(screen *ebiten.Image, r hudRect, it *client.InventoryItem) {
	drawInset(screen, r.x, r.y, r.w, r.h)
	lf := bodyFace(11, true)
	if res := g.forge.result; res != nil {
		clr := rarityColor(res.Rarity)
		// Éclat : un halo qui s'élargit et s'efface en 1,2 s.
		if t := time.Since(g.forge.flashAt).Seconds(); t < 1.2 {
			k := t / 1.2
			grow := 4 + 18*k
			a := uint8(200 * (1 - k))
			c := color.RGBA{255, 230, 150, a}
			strokeRoundRect(screen, r.x-grow, r.y-grow, r.w+2*grow, r.h+2*grow, 12+grow, 3, c)
			fillRoundRect(screen, r.x, r.y, r.w, r.h, 12, color.RGBA{255, 230, 150, a / 3})
		}
		if !drawItemTile(screen, res.ID, res.Rarity, r.x+4, r.y+4, r.w-8) {
			strokeRoundRect(screen, r.x, r.y, r.w, r.h, 12, 2, clr)
			drawIcon(screen, "eq_"+res.Slot, r.x+r.w/2, r.y+r.h/2, r.w*0.55, clr)
		}
		drawText(screen, ellipsize(res.Name, lf, r.w+40), lf, r.x+r.w/2, r.y+r.h+6, clr, alignCenter)
		return
	}
	rule := (*client.ForgeFusionRule)(nil)
	if it != nil {
		rule = g.forgeRule(it.Rarity)
	}
	if it == nil || g.forge.slots[1] == "" || rule == nil || it.Rarity == "legendary" {
		drawText(screen, "?", titleFace(34), r.x+r.w/2, r.y+r.h/2-20, color.NRGBA{224, 176, 74, 90}, alignCenter)
		return
	}
	clr := rarityColor(rule.To)
	strokeRoundRect(screen, r.x, r.y, r.w, r.h, 12, 2, clr)
	drawIcon(screen, "eq_"+it.Slot, r.x+r.w/2, r.y+r.h/2, r.w*0.55, color.NRGBA{255, 255, 255, 60})
	drawText(screen, "?", titleFace(34), r.x+r.w/2, r.y+r.h/2-20, clr, alignCenter)
	drawText(screen, fmt.Sprintf("%s · %d %%", rarityLabel(rule.To), int(math.Round(rule.Chance*100))), lf, r.x+r.w/2, r.y+r.h+6, clr, alignCenter)
	if g.forge.failed {
		red := color.RGBA{230, 70, 60, 230}
		m := 18.0
		vector.StrokeLine(screen, float32(r.x+m), float32(r.y+m), float32(r.x+r.w-m), float32(r.y+r.h-m), 6, red, true)
		vector.StrokeLine(screen, float32(r.x+r.w-m), float32(r.y+m), float32(r.x+m), float32(r.y+r.h-m), 6, red, true)
	}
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
	g.forge.msg, g.forge.result, g.forge.failed = "", nil, false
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
	g.forgeSyncSlots(L)
	if L.list.has(mx, my) {
		for _, row := range L.rows {
			if row.r.has(mx, my) {
				g.forgePlace(row.it)
				return true
			}
		}
		return true
	}
	for i := 0; i < 2; i++ {
		if L.boxes[i].has(mx, my) && g.forge.slots[i] != "" {
			g.forge.slots[i] = ""
			g.forge.msg, g.forge.result, g.forge.failed = "", nil, false
			g.forgeSyncSlots(L)
			return true
		}
	}
	it := g.forgeSlotted(L)
	if L.fuse.has(mx, my) && !g.forge.busy && g.forgeBlock(it) == "" {
		g.fuseEquipment(it.ID)
	}
	return true
}

func (g *Game) fuseEquipment(itemID string) {
	g.forge.busy = true
	g.forge.msg, g.forge.result, g.forge.failed = "", nil, false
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
		if res.Success {
			g.forge.slots = [2]string{}
			g.forge.flashAt = time.Now()
		} else {
			g.forge.failed = true
		}
		g.Log("[FORGE] %s", res.Message)
	}()
}
