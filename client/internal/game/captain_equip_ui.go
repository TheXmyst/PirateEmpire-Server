package game

// =============================================================================
// Onglet « Équipement » du menu Capitaines : à gauche la liste des capitaines,
// à droite le portrait entouré des 5 emplacements. Toucher un emplacement
// ouvre la liste des pièces du Sac qui y vont (Équiper / Retirer).
// Serveur : /captains/equip et /captains/unequip (economy/equipment.go).
// =============================================================================

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// Emplacements, dans l'ordre du serveur.
var equipSlots = []string{"weapon", "arms", "legs", "necklace", "earrings"}

var equipSlotName = map[string]string{
	"weapon": "Arme", "arms": "Brassard", "legs": "Jambières",
	"necklace": "Collier", "earrings": "Boucles d'oreilles",
}

const (
	equipListRowH = 72.0
	equipPickRowH = 74.0
)

// equipLayout : positions communes au dessin et aux clics.
type equipLayout struct {
	left, right hudRect
	slots       map[string]hudRect
	portrait    hudRect
	bottom      hudRect // stats, ou liste des pièces quand un emplacement est choisi
	pickList    hudRect
	pickClose   hudRect
	rows        []equipPickRow
	rowsH       float64
}

// equipPickRow : une ligne de la liste des pièces.
type equipPickRow struct {
	r, btn  hudRect
	unequip bool   // la pièce portée (bouton Retirer)
	itemID  string // pièce du Sac (bouton Équiper)
	iconID  string // pièce affichée (portée ou du Sac), pour son icône
	name    string
	rarity  string
	lines   []string
	qty     int
}

func (g *Game) selectedCaptain() *client.Captain {
	if g.ui.CaptainUISelectedID == nil {
		return nil
	}
	for i := range g.captains {
		if g.captains[i].ID == *g.ui.CaptainUISelectedID {
			return &g.captains[i]
		}
	}
	return nil
}

func equippedIn(c *client.Captain, slot string) *client.EquippedItem {
	if c == nil {
		return nil
	}
	for i := range c.Equipment {
		if c.Equipment[i].Slot == slot {
			return &c.Equipment[i]
		}
	}
	return nil
}

func (g *Game) equipLayout(x, y, w, h float64) equipLayout {
	pad := 20.0
	var L equipLayout
	L.left = hudRect{x + pad, y, math.Floor(w * 0.32), h}
	rx := L.left.x + L.left.w + pad
	L.right = hudRect{rx, y, x + w - pad - rx, h}

	// Emplacements : 3 à gauche du portrait, 2 à droite.
	// cell laisse la place du nom sous chaque case, sans toucher la suivante.
	const S, cell = 54.0, 82.0
	fy := y + 56
	lx := L.right.x + 26
	rxs := L.right.x + L.right.w - 26 - S
	L.slots = map[string]hudRect{
		"earrings": {lx, fy, S, S},
		"arms":     {lx, fy + cell, S, S},
		"legs":     {lx, fy + 2*cell, S, S},
		"necklace": {rxs, fy + cell/2, S, S},
		"weapon":   {rxs, fy + cell*1.5, S, S},
	}
	areaH := 2*cell + S + 18
	ps := math.Min(areaH-10, rxs-(lx+S)-40)
	L.portrait = hudRect{L.right.x + L.right.w/2 - ps/2, fy + (areaH-ps)/2 - 4, ps, ps}

	by := fy + areaH + 6
	if g.selectedCaptain() != nil && g.ui.CaptainEquipSlot != "" {
		// Choix d'une pièce : la liste prend la place du portrait et des
		// cases, pour montrer plusieurs pièces à la fois.
		by = fy
		L.slots = map[string]hudRect{}
	}
	L.bottom = hudRect{L.right.x + 12, by, L.right.w - 24, y + h - 10 - by}
	L.pickClose = hudRect{L.bottom.x + L.bottom.w - 96, L.bottom.y, 96, 30}
	L.pickList = hudRect{L.bottom.x, L.bottom.y + 36, L.bottom.w, L.bottom.h - 36}

	c := g.selectedCaptain()
	slot := g.ui.CaptainEquipSlot
	if c == nil || slot == "" {
		return L
	}
	cy := L.pickList.y + 6 - g.ui.CaptainEquipScroll
	add := func(row equipPickRow) {
		row.r = hudRect{L.pickList.x + 6, cy, L.pickList.w - 12, equipPickRowH - 6}
		row.btn = hudRect{row.r.x + row.r.w - 112, cy + (equipPickRowH-6)/2 - 17, 104, 34}
		L.rows = append(L.rows, row)
		cy += equipPickRowH
	}
	if cur := equippedIn(c, slot); cur != nil {
		add(equipPickRow{unequip: true, iconID: cur.ID, name: cur.Name, rarity: cur.Rarity, lines: cur.Lines})
	}
	if g.inv.data != nil {
		for _, it := range g.inv.data.Items {
			if it.Category == "equipment" && it.Slot == slot && it.Qty > 0 {
				add(equipPickRow{itemID: it.ID, iconID: it.ID, name: it.Name, rarity: it.Rarity, lines: it.Lines, qty: it.Qty})
			}
		}
	}
	L.rowsH = cy + g.ui.CaptainEquipScroll - L.pickList.y + 6
	return L
}

// ---------------------------------------------------------------------------
// Dessin

func (g *Game) drawCaptainEquipContent(screen *ebiten.Image, x, y, w, h float64) {
	L := g.equipLayout(x, y, w, h)
	drawInset(screen, L.left.x, L.left.y, L.left.w, L.left.h)
	drawInset(screen, L.right.x, L.right.y, L.right.w, L.right.h)
	g.drawEquipCaptainList(screen, L)

	c := g.selectedCaptain()
	if c == nil {
		drawText(screen, "Choisis un capitaine à gauche", bodyFace(15, false), L.right.x+L.right.w/2, L.right.y+40, themeMuted, alignCenter)
		return
	}

	// En-tête : nom, rareté, profil, puissance.
	hx := L.right.x + 16
	drawText(screen, ellipsize(c.Name, titleFace(24), L.right.w-200), titleFace(24), hx, L.right.y+8, themeGold, alignLeft)
	sub := rarityLabel(c.Rarity)
	if c.Stats.Profile != "" {
		sub += " · " + c.Stats.Profile
	}
	drawLabel(screen, sub, hx, L.right.y+36, 12, false, rarityColor(c.Rarity))
	drawText(screen, fmt.Sprintf("Puissance %d", c.Stats.Power), bodyFace(16, true), L.right.x+L.right.w-16, L.right.y+12, themeGold, alignRight)
	drawText(screen, fmt.Sprintf("Niveau %d", c.Level), bodyFace(12, false), L.right.x+L.right.w-16, L.right.y+34, themeMuted, alignRight)

	if g.ui.CaptainEquipSlot != "" {
		g.drawEquipPicker(screen, L, c)
		return
	}

	// Portrait
	vector.DrawFilledRect(screen, float32(L.portrait.x), float32(L.portrait.y), float32(L.portrait.w), float32(L.portrait.h), color.RGBA{40, 26, 14, 255}, false)
	if !drawPortrait(screen, c.TemplateID, L.portrait.x, L.portrait.y, L.portrait.w, rarityColor(c.Rarity), 1) {
		vector.StrokeRect(screen, float32(L.portrait.x), float32(L.portrait.y), float32(L.portrait.w), float32(L.portrait.h), 3, rarityColor(c.Rarity), false)
		drawIcon(screen, "hat", L.portrait.x+L.portrait.w/2, L.portrait.y+L.portrait.h/2, L.portrait.w*0.5, themeGold)
	}

	// Emplacements
	for _, slot := range equipSlots {
		r := L.slots[slot]
		cur := equippedIn(c, slot)
		selected := g.ui.CaptainEquipSlot == slot
		drawCard(screen, r.x, r.y, r.w, r.h, selected)
		clr := color.Color(themeMuted)
		if cur != nil {
			clr = rarityColor(cur.Rarity)
		}
		if cur == nil || !drawItemTile(screen, cur.ID, cur.Rarity, r.x+3, r.y+3, r.w-6) {
			if cur != nil {
				vector.StrokeRect(screen, float32(r.x+2), float32(r.y+2), float32(r.w-4), float32(r.h-4), 2.5, clr, false)
			}
			drawIcon(screen, "eq_"+slot, r.x+r.w/2, r.y+r.h/2, r.w*0.55, clr)
		}
		// Le nom de l'emplacement sous la case (une case vide se voit déjà).
		lclr := color.Color(themeMuted)
		if cur != nil {
			lclr = themeText
		}
		drawText(screen, equipSlotName[slot], bodyFace(12, cur != nil), r.x+r.w/2, r.y+r.h+4, lclr, alignCenter)
	}

	if g.ui.CaptainEquipSlot == "" {
		g.drawEquipStats(screen, L, c)
	} else {
		g.drawEquipPicker(screen, L, c)
	}
}

func (g *Game) drawEquipCaptainList(screen *ebiten.Image, L equipLayout) {
	if len(g.captains) == 0 {
		drawText(screen, "Aucun capitaine", bodyFace(14, false), L.left.x+L.left.w/2, L.left.y+30, themeMuted, alignCenter)
		return
	}
	scrollRegion(screen, &g.ui.CaptainUIScroll, L.left.x, L.left.y, L.left.w, L.left.h, float64(len(g.captains))*equipListRowH+16)
	view := clipTo(screen, L.left.x, L.left.y+2, L.left.w, L.left.h-4)
	for i := range g.captains {
		c := &g.captains[i]
		ry := L.left.y + 8 - g.ui.CaptainUIScroll + float64(i)*equipListRowH
		if ry+equipListRowH < L.left.y || ry > L.left.y+L.left.h {
			continue
		}
		sel := g.ui.CaptainUISelectedID != nil && c.ID == *g.ui.CaptainUISelectedID
		drawCard(view, L.left.x+6, ry, L.left.w-12, equipListRowH-6, sel)
		ps := equipListRowH - 18
		tx := L.left.x + 14 + ps + 10
		if !drawPortrait(view, c.TemplateID, L.left.x+14, ry+6, ps, rarityColor(c.Rarity), 1) {
			vector.DrawFilledCircle(view, float32(L.left.x+14+ps/2), float32(ry+6+ps/2), float32(ps/2-4), rarityColor(c.Rarity), false)
		}
		drawLabel(view, ellipsize(c.Name, bodyFace(15, true), L.left.x+L.left.w-16-tx), tx, ry+6, 15, true, themeText)
		drawLabel(view, fmt.Sprintf("Niv. %d · Puiss. %d", c.Level, c.Stats.Power), tx, ry+28, 12, false, themeMuted)
		// Pastilles : emplacements remplis
		for k, slot := range equipSlots {
			cx := float32(tx + 6 + float64(k)*16)
			cy := float32(ry + equipListRowH - 18)
			if cur := equippedIn(c, slot); cur != nil {
				vector.DrawFilledCircle(view, cx, cy, 5, rarityColor(cur.Rarity), false)
			} else {
				vector.StrokeCircle(view, cx, cy, 5, 1.2, themeMuted, false)
			}
		}
	}
}

func (g *Game) drawEquipStats(screen *ebiten.Image, L equipLayout, c *client.Captain) {
	b := L.bottom
	drawLabel(screen, "Stats du capitaine", b.x+4, b.y, 14, true, themeGold)
	type stat struct {
		name       string
		total, add string
	}
	t, gear := c.Stats.Total, c.Stats.Gear
	plus := func(v int) string {
		if v > 0 {
			return fmt.Sprintf("+%d", v)
		}
		return ""
	}
	critAdd := ""
	if gear.Crit > 0 {
		critAdd = "+" + trimFloat(gear.Crit) + " %"
	}
	stats := []stat{
		{"PV", fmt.Sprintf("%d", t.HP), plus(gear.HP)},
		{"Attaque", fmt.Sprintf("%d", t.Atk), plus(gear.Atk)},
		{"Défense", fmt.Sprintf("%d", t.Def), plus(gear.Def)},
		{"Vitesse", fmt.Sprintf("%d", t.Spd), plus(gear.Spd)},
		{"Critique", trimFloat(t.Crit) + " %", critAdd},
	}
	colW := b.w / 2
	for i, s := range stats {
		col, row := i%2, i/2
		sx := b.x + 4 + float64(col)*colW
		sy := b.y + 24 + float64(row)*24
		drawText(screen, s.name, bodyFace(13, false), sx, sy, themeMuted, alignLeft)
		vx := sx + 92
		drawText(screen, s.total, bodyFace(14, true), vx, sy-1, themeText, alignLeft)
		if s.add != "" {
			drawText(screen, s.add, bodyFace(12, true), vx+textWidth(s.total, bodyFace(14, true))+8, sy, themeGreen, alignLeft)
		}
	}
	ny := b.y + 24 + 3*24 + 4

	// Bonus de flotte des pièces portées
	var fleet []string
	for _, it := range c.Equipment {
		for _, l := range it.Lines {
			if strings.HasPrefix(l, "Flotte : ") {
				fleet = append(fleet, strings.TrimPrefix(l, "Flotte : "))
			}
		}
	}
	f := bodyFace(12, false)
	if len(fleet) > 0 {
		txt := "Bonus de flotte : " + strings.Join(fleet, " · ")
		for _, l := range wrapText(txt, f, b.w-8) {
			if ny > b.y+b.h-34 {
				break
			}
			drawText(screen, l, f, b.x+4, ny, themeText, alignLeft)
			ny += lineH(16)
		}
	} else {
		drawText(screen, "Touche un emplacement pour équiper une pièce de ton Sac.", f, b.x+4, ny, themeText, alignLeft)
		ny += lineH(16)
	}
	note := "Équipement à 100 % sur le navire amiral, à 50 % pour un second. Les stats serviront au duel des capitaines."
	noteLines := wrapText(note, bodyFace(11, false), b.w-8)
	ny = math.Max(ny+4, b.y+b.h-float64(len(noteLines))*lineH(14))
	for _, l := range noteLines {
		drawText(screen, l, bodyFace(11, false), b.x+4, ny, themeMuted, alignLeft)
		ny += lineH(14)
	}
}

func (g *Game) drawEquipPicker(screen *ebiten.Image, L equipLayout, c *client.Captain) {
	b := L.bottom
	slot := g.ui.CaptainEquipSlot
	drawLabel(screen, equipSlotName[slot]+" : choisis une pièce", b.x+4, b.y+4, 14, true, themeGold)
	drawButton(screen, L.pickClose.x, L.pickClose.y, L.pickClose.w, L.pickClose.h, "Fermer", btnSecondary)

	lr := L.pickList
	drawInset(screen, lr.x, lr.y, lr.w, lr.h)
	if len(L.rows) == 0 {
		msg := "Aucune pièce de ce type dans ton Sac."
		if g.inv.data == nil {
			msg = "Ouverture du Sac…"
		}
		drawText(screen, msg, bodyFace(13, false), lr.x+lr.w/2, lr.y+24, themeMuted, alignCenter)
		return
	}
	scrollRegion(screen, &g.ui.CaptainEquipScroll, lr.x, lr.y, lr.w, lr.h, L.rowsH)
	view := clipTo(screen, lr.x, lr.y+2, lr.w, lr.h-4)
	busy := g.ui.CaptainEquipBusy
	for _, row := range L.rows {
		r := row.r
		if r.y+r.h < lr.y || r.y > lr.y+lr.h {
			continue
		}
		drawCard(view, r.x, r.y, r.w, r.h, row.unequip)
		clr := rarityColor(row.rarity)
		is := r.h - 12
		if !drawItemTileCentered(view, row.iconID, row.rarity, r.x+8+is/2, r.y+r.h/2, is) {
			drawIcon(view, "eq_"+slot, r.x+8+is/2, r.y+r.h/2, is*0.7, clr)
		}
		tx := r.x + 8 + is + 12
		tw := row.btn.x - tx - 8
		name := row.name
		if row.unequip {
			name += " (portée)"
		} else if row.qty > 1 {
			name += fmt.Sprintf("  x%d", row.qty)
		}
		drawText(view, ellipsize(name, bodyFace(15, true), tw), bodyFace(15, true), tx, r.y+7, clr, alignLeft)
		lf := bodyFace(12.5, false)
		for i, l := range wrapText(strings.Join(row.lines, " · "), lf, tw) {
			if i == 2 {
				break
			}
			drawText(view, l, lf, tx, r.y+30+float64(i)*lineH(16), themeText, alignLeft)
		}
		kind, label := btnPrimary, "Équiper"
		if row.unequip {
			kind, label = btnSecondary, "Retirer"
		}
		if busy {
			kind = btnDisabled
		}
		drawButton(view, row.btn.x, row.btn.y, row.btn.w, row.btn.h, label, kind)
	}
}

// trimFloat : 8 -> "8", 7.5 -> "7,5".
func trimFloat(v float64) string {
	if math.Abs(v-math.Round(v)) < 0.05 {
		return fmt.Sprintf("%d", int(math.Round(v)))
	}
	return strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1)
}

// ---------------------------------------------------------------------------
// Clics

func (g *Game) updateCaptainEquipTab(x, y, w, h float64) bool {
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return false
	}
	L := g.equipLayout(x, y, w, h)
	mx, my := cursorPositionF()

	// Liste des capitaines
	if L.left.has(mx, my) {
		i := int((my - L.left.y - 8 + g.ui.CaptainUIScroll) / equipListRowH)
		if i >= 0 && i < len(g.captains) {
			id := g.captains[i].ID
			if g.ui.CaptainUISelectedID == nil || *g.ui.CaptainUISelectedID != id {
				g.ui.CaptainUISelectedID = &id
				g.ui.CaptainEquipScroll = 0
			}
		}
		return true
	}
	c := g.selectedCaptain()
	if c == nil || !L.right.has(mx, my) {
		return false
	}
	for _, slot := range equipSlots {
		if L.slots[slot].has(mx, my) {
			if g.ui.CaptainEquipSlot == slot {
				g.ui.CaptainEquipSlot = ""
			} else {
				g.ui.CaptainEquipSlot = slot
				g.ui.CaptainEquipScroll = 0
				if !g.inv.busy {
					g.fetchInventory()
				}
			}
			return true
		}
	}
	if g.ui.CaptainEquipSlot == "" {
		return true
	}
	if L.pickClose.has(mx, my) {
		g.ui.CaptainEquipSlot = ""
		return true
	}
	if g.ui.CaptainEquipBusy || !L.pickList.has(mx, my) {
		return true
	}
	for _, row := range L.rows {
		if row.btn.has(mx, my) {
			g.sendEquip(c.ID, row.itemID, g.ui.CaptainEquipSlot, row.unequip)
			return true
		}
	}
	return true
}

// sendEquip : équipe (ou retire) puis met à jour le capitaine et le Sac.
func (g *Game) sendEquip(captainID uuid.UUID, itemID, slot string, unequip bool) {
	g.ui.CaptainEquipBusy = true
	go func() {
		defer func() { g.ui.CaptainEquipBusy = false }()
		var resp *client.EquipResponse
		var err error
		if unequip {
			resp, err = g.api.UnequipCaptain(captainID, slot)
		} else {
			resp, err = g.api.EquipCaptain(captainID, itemID)
		}
		if err != nil {
			g.showToast(friendlyError(err))
			return
		}
		for i := range g.captains {
			if g.captains[i].ID == captainID {
				g.captains[i].Equipment = resp.Equipment
				g.captains[i].Stats = resp.Stats
			}
		}
		inv := resp.Inventory
		g.inv.data = &inv
		g.ui.CaptainEquipSlot = ""
		g.showToast(resp.Message)
	}()
}
