package game

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// inventory_bag_ui.go : la fenêtre du Sac.
//   - 5 onglets en haut (Tout, Accélérateurs, Ressources & Coffres,
//     Équipements, Boosts & Divers), chacun avec son nombre d'objets et sa
//     propre position de défilement ;
//   - Équipements : grille de tuiles sur leur fond de rareté, filtres par
//     emplacement et par rareté, encart de la pièce choisie à droite ;
//   - les autres onglets : une ligne large par objet (grande icône, quantité,
//     description, vrais boutons). Les accélérateurs ont « Accélérer… », qui
//     liste les chronos en cours où ils servent ;
//   - ouvrir un coffre (ou « Tout (N) ») montre un seul récapitulatif du butin.
// Toute la géométrie est dans bagLayout, partagée par le dessin et les clics.

type bagTab struct{ id, label, short string }

var bagTabs = []bagTab{
	{"all", "Tout", "Tout"},
	{"speedup", "Accélérateurs", "Accél."},
	{"res", "Ressources & Coffres", "Ressources"},
	{"equip", "Équipements", "Équip."},
	{"misc", "Boosts & Divers", "Divers"},
	{"frags", "Fragments", "Frag."},
}

const (
	bagTabAll = iota
	bagTabSpeedup
	bagTabRes
	bagTabEquip
	bagTabMisc
	bagTabFrags // fragments de capitaine (pas des objets du Sac)
)

// bagWalletItems : les tickets de recrutement et les perles de corail ne
// sont pas des objets du serveur (ce sont des compteurs du joueur), mais on
// les montre dans Boosts & Divers comme des objets, avec leur icône.
func bagWalletItems(inv *client.Inventory) []client.InventoryItem {
	var out []client.InventoryItem
	if inv.Tickets > 0 {
		out = append(out, client.InventoryItem{ID: "tickets", Name: "Tickets de recrutement", Category: "wallet_tickets",
			Qty: inv.Tickets, Usable: true, Description: "Pour recruter des capitaines à la Taverne."})
	}
	if inv.CoralPearls > 0 {
		out = append(out, client.InventoryItem{ID: "coral_pearls", Name: "Perles de corail", Category: "wallet_pearls",
			Resource: "coral_pearl", Qty: inv.CoralPearls, Usable: true, Description: "Pour fusionner des pièces d'équipement à la Forge."})
	}
	return out
}

// bagTabOf : l'onglet d'un objet (hors « Tout »).
func bagTabOf(it client.InventoryItem) int {
	switch it.Category {
	case "speedup":
		return bagTabSpeedup
	case "resource", "chest":
		return bagTabRes
	case "equipment":
		return bagTabEquip
	}
	return bagTabMisc
}

var categoryLabelFR = map[string]string{
	"speedup": "Accélérateur", "resource": "Caisse", "chest": "Coffre", "shield": "Bouclier",
	"summon_ticket": "Ticket garanti", "production_boost": "Boost de production",
	"equipment": "Équipement de capitaine", "material": "Matériau (montée de rareté)",
}

// Emplacements d'équipement (même ordre que la fiche du capitaine).
var bagSlots = []struct{ id, label string }{
	{"", "Tous"}, {"weapon", "Arme"}, {"arms", "Brassards"}, {"legs", "Jambières"},
	{"necklace", "Collier"}, {"earrings", "Boucles"},
}

var bagSlotNames = map[string]string{
	"weapon": "Arme", "arms": "Brassard", "legs": "Jambières", "necklace": "Collier", "earrings": "Boucles d'oreilles",
}

var bagRarities = []string{"common", "uncommon", "rare", "epic", "legendary"}

func bagRarityRank(r string) int {
	for i, x := range bagRarities {
		if x == strings.ToLower(r) {
			return i
		}
	}
	return 0
}

// Familles d'accélérateurs, dans l'ordre d'affichage.
var bagSpeedFamilies = []struct{ scope, label string }{
	{"any", "Universels"}, {"building", "Construction"}, {"research", "Recherche"},
	{"ship", "Chantier naval"}, {"heal", "Soin"},
}

func bagSpeedFamilyRank(scope string) int {
	for i, f := range bagSpeedFamilies {
		if f.scope == scope {
			return i
		}
	}
	return len(bagSpeedFamilies)
}

// bagItems : les objets d'un onglet, triés et filtrés.
func (g *Game) bagItems(tab int) []client.InventoryItem {
	v := &g.inv
	if v.data == nil {
		return nil
	}
	var out []client.InventoryItem
	for _, it := range append(bagWalletItems(v.data), v.data.Items...) {
		if it.Qty <= 0 {
			continue
		}
		if tab != bagTabAll && bagTabOf(it) != tab {
			continue
		}
		if tab == bagTabEquip {
			if v.eqSlot != "" && it.Slot != v.eqSlot {
				continue
			}
			if v.eqRar != "" && !strings.EqualFold(it.Rarity, v.eqRar) {
				continue
			}
		}
		out = append(out, it)
	}
	tabRank := map[int]int{bagTabRes: 0, bagTabSpeedup: 1, bagTabMisc: 2, bagTabEquip: 3}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ta, tb := tabRank[bagTabOf(a)], tabRank[bagTabOf(b)]; ta != tb {
			return ta < tb
		}
		switch {
		case a.Category == "speedup" && b.Category == "speedup":
			if fa, fb := bagSpeedFamilyRank(a.Scope), bagSpeedFamilyRank(b.Scope); fa != fb {
				return fa < fb
			}
			return a.Seconds < b.Seconds
		case a.Category == "equipment" && b.Category == "equipment":
			if ra, rb := bagRarityRank(a.Rarity), bagRarityRank(b.Rarity); ra != rb {
				return ra > rb // les plus rares d'abord
			}
			if a.Slot != b.Slot {
				return bagSlotRank(a.Slot) < bagSlotRank(b.Slot)
			}
		case a.Category != b.Category:
			// tickets et perles d'abord, puis coffres avant les caisses,
			// boucliers avant les tickets garantis...
			if wa, wb := strings.HasPrefix(a.Category, "wallet_"), strings.HasPrefix(b.Category, "wallet_"); wa != wb {
				return wa
			}
			return a.Category < b.Category
		}
		return a.Name < b.Name
	})
	return out
}

func bagSlotRank(slot string) int {
	for i, s := range bagSlots {
		if s.id == slot {
			return i
		}
	}
	return len(bagSlots)
}

// bagTabCount : nombre d'objets différents d'un onglet (sans les filtres).
func (g *Game) bagTabCount(tab int) int {
	if tab == bagTabFrags {
		return len(g.bagFragCaptains())
	}
	if g.inv.data == nil {
		return 0
	}
	n := 0
	for _, it := range append(bagWalletItems(g.inv.data), g.inv.data.Items...) {
		if it.Qty > 0 && (tab == bagTabAll || bagTabOf(it) == tab) {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// Géométrie

type invRow struct {
	item           client.InventoryItem
	r, use, useAll hudRect
	hasUse, hasAll bool
	label          string
	kind           buttonKind
}

type invTile struct {
	item client.InventoryItem
	r    hudRect // la tuile (carrée)
	cell hudRect // tuile + nom dessous
}

type invChip struct {
	r      hudRect
	slot   string
	rarity string
	isSlot bool
}

type invSection struct {
	y     float64
	label string
}

type invLayout struct {
	win, close, list hudRect
	tabs             []hudRect
	short            bool // libellés courts (fenêtre étroite)
	chips            []invChip
	rows             []invRow
	tiles            []invTile
	sections         []invSection
	frags            []fragCard
	detail           hudRect // encart de la pièce choisie (Équipements)
	detailBtn        hudRect
	contentH         float64
}

const (
	invRowH, invRowGap = 92.0, 10.0
	invIconSize        = 68.0
	invBtnW, invBtnH   = 150.0, 40.0
	invTileSize        = 96.0
	invTileGap         = 14.0
	invTileNameH       = 26.0
	invSectionH        = 32.0
	invDetailW         = 270.0
)

func (g *Game) invLayout() invLayout {
	v := &g.inv
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	w := math.Min(920, sw-40)
	h := math.Min(640, sh-24)
	L := invLayout{win: hudRect{math.Round(sw/2 - w/2), math.Round(sh/2 - h/2), w, h}}
	x, y := L.win.x, L.win.y
	L.close = hudRect{x + w - 46, y + 11, 32, 32}
	L.short = w < 860

	tw := (w - 40 - float64(len(bagTabs)-1)*6) / float64(len(bagTabs))
	for i := range bagTabs {
		L.tabs = append(L.tabs, hudRect{x + 20 + float64(i)*(tw+6), y + 60, tw, 42})
	}
	top := y + 60 + 42 + 12

	if v.tab == bagTabEquip {
		// Filtres : emplacements à gauche, raretés à droite.
		chipH := 36.0
		rarW, dotW, gap := 74.0, 40.0, 6.0
		rarTotal := rarW + float64(len(bagRarities))*(dotW+gap)
		slotW := math.Min(96, (w-40-rarTotal-24-float64(len(bagSlots)-1)*gap)/float64(len(bagSlots)))
		cx := x + 20
		for _, s := range bagSlots {
			L.chips = append(L.chips, invChip{r: hudRect{cx, top, slotW, chipH}, slot: s.id, isSlot: true})
			cx += slotW + gap
		}
		cx = x + w - 20 - rarTotal + gap
		L.chips = append(L.chips, invChip{r: hudRect{cx, top, rarW, chipH}, rarity: ""})
		cx += rarW + gap
		for _, r := range bagRarities {
			L.chips = append(L.chips, invChip{r: hudRect{cx, top, dotW, chipH}, rarity: r})
			cx += dotW + gap
		}
		top += chipH + 12
	}
	L.list = hudRect{x + 20, top, w - 40, y + h - 40 - top}
	if v.data == nil {
		return L
	}
	scroll := v.scroll[v.tab]
	if v.tab == bagTabFrags {
		g.layoutFragCards(&L, scroll)
		return L
	}
	items := g.bagItems(v.tab)

	if v.tab == bagTabEquip {
		L.detail = hudRect{L.list.x + L.list.w - invDetailW, L.list.y, invDetailW, L.list.h}
		L.detailBtn = hudRect{L.detail.x + 16, L.detail.y + L.detail.h - 16 - 44, L.detail.w - 32, 44}
		gridW := L.list.w - invDetailW - 12
		cols := int(math.Max(1, math.Floor((gridW-12+invTileGap)/(invTileSize+invTileGap))))
		cellW := (gridW - 24 - float64(cols-1)*invTileGap) / float64(cols)
		cy := L.list.y + 12 - scroll
		for i, it := range items {
			col := i % cols
			if col == 0 && i > 0 {
				cy += invTileSize + invTileNameH + invTileGap
			}
			cx := L.list.x + 12 + float64(col)*(cellW+invTileGap)
			tile := hudRect{cx + (cellW-invTileSize)/2, cy, invTileSize, invTileSize}
			L.tiles = append(L.tiles, invTile{item: it, r: tile, cell: hudRect{cx, cy, cellW, invTileSize + invTileNameH}})
		}
		if len(items) > 0 {
			cy += invTileSize + invTileNameH
		}
		L.contentH = cy + 12 + scroll - L.list.y
		return L
	}

	// Lignes, avec un intertitre par famille (Tout : par onglet ;
	// Accélérateurs : par famille d'accélérateur).
	cy := L.list.y + 10 - scroll
	lastGroup := ""
	for _, it := range items {
		group := ""
		switch v.tab {
		case bagTabAll:
			group = bagTabs[bagTabOf(it)].label
		case bagTabSpeedup:
			group = "Accélérateurs"
			if r := bagSpeedFamilyRank(it.Scope); r < len(bagSpeedFamilies) {
				group = bagSpeedFamilies[r].label
			}
		}
		if group != "" && group != lastGroup {
			L.sections = append(L.sections, invSection{y: cy, label: group})
			cy += invSectionH
			lastGroup = group
		}
		row := g.bagRow(it, hudRect{L.list.x + 10, cy, L.list.w - 20, invRowH})
		L.rows = append(L.rows, row)
		cy += invRowH + invRowGap
	}
	L.contentH = cy + scroll - L.list.y
	return L
}

// bagRow : une ligne du Sac et ses boutons.
func (g *Game) bagRow(it client.InventoryItem, r hudRect) invRow {
	row := invRow{item: it, r: r, kind: btnPrimary}
	bx := r.x + r.w - 14 - invBtnW
	switch {
	case it.Category == "speedup":
		row.hasUse, row.label = true, "Accélérer…"
		if len(g.bagJobsFor(it)) == 0 {
			row.label, row.kind = "Aucun chrono", btnDisabled
		}
	case it.Category == "equipment":
		row.hasUse, row.label, row.kind = true, "Équiper", btnSecondary
	case it.Usable:
		row.hasUse, row.label = true, "Utiliser"
		switch it.Category {
		case "chest":
			row.label = "Ouvrir"
		case "summon_ticket", "wallet_tickets":
			row.label = "À la Taverne"
		case "wallet_pearls":
			row.label = "À la Forge"
		}
		if it.Qty > 1 && (it.Category == "chest" || it.Category == "resource") {
			row.hasAll = true
		}
	}
	if !row.hasUse {
		return row
	}
	if row.hasAll {
		row.use = hudRect{bx, r.y + 10, invBtnW, invBtnH}
		row.useAll = hudRect{bx, r.y + 10 + invBtnH + 6, invBtnW, 30}
	} else {
		row.use = hudRect{bx, r.y + (r.h-invBtnH)/2, invBtnW, invBtnH}
	}
	return row
}

// bagJobsFor : chronos en cours où un accélérateur peut servir.
func (g *Game) bagJobsFor(it client.InventoryItem) []timerJob {
	_, jobs := g.dashboardJobs()
	var out []timerJob
	for _, j := range jobs {
		if j.action == "" {
			continue
		}
		if it.Scope == "any" || it.Scope == "" || it.Scope == j.kind {
			out = append(out, j)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Dessin

func (g *Game) drawInventoryUI(screen *ebiten.Image) {
	v := &g.inv
	if !v.open {
		return
	}
	L := g.invLayout()
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Sac")
	drawCloseButton(screen, L.close.x+16, L.close.y+16, 16)

	// Onglets
	for i, t := range bagTabs {
		r := L.tabs[i]
		count := ""
		if n := g.bagTabCount(i); n > 0 {
			count = fmt.Sprintf(" (%d)", n)
		}
		// Libellé court si le long ne tient pas dans l'onglet.
		label := t.label + count
		if L.short || textWidth(label, bodyFace(13, true)) > r.w-14 {
			label = t.short + count
		}
		drawTab(screen, r.x, r.y, r.w, r.h, label, v.tab == i)
	}
	if v.tab == bagTabEquip {
		g.drawBagChips(screen, L)
	}

	drawInset(screen, L.list.x, L.list.y, L.list.w, L.list.h)
	clip := clipTo(screen, L.list.x, L.list.y+2, L.list.w, L.list.h-4)
	gridW := L.list.w
	if v.tab == bagTabEquip {
		gridW = L.list.w - invDetailW - 12
		clip = clipTo(screen, L.list.x, L.list.y+2, gridW, L.list.h-4)
	}
	empty := ""
	switch {
	case v.tab == bagTabFrags && len(L.frags) == 0:
		empty = "Aucun fragment. Les doublons de la Taverne en donnent."
		if len(g.captains) == 0 && g.ui.CaptainUIBusy {
			empty = "Chargement des capitaines…"
		}
	case v.tab == bagTabFrags:
	case v.data == nil:
		empty = "Ouverture du Sac…"
	case g.bagTabCount(bagTabAll) == 0:
		empty = "Ton Sac est vide. Les quêtes et les coffres le rempliront !"
	case len(L.rows) == 0 && len(L.tiles) == 0:
		empty = "Rien ici pour l'instant."
		if v.tab == bagTabEquip && (v.eqSlot != "" || v.eqRar != "") {
			empty = "Aucune pièce avec ces filtres."
		}
	}
	if empty != "" {
		drawText(screen, empty, bodyFace(16, false), L.list.x+gridW/2, L.list.y+40, themeMuted, alignCenter)
	}
	for _, s := range L.sections {
		if s.y+invSectionH < L.list.y || s.y > L.list.y+L.list.h {
			continue
		}
		drawText(clip, s.label, titleFace(20), L.list.x+16, s.y+4, themeGold, alignLeft)
	}
	busy := v.busy
	for _, row := range L.rows {
		if row.r.y+row.r.h < L.list.y || row.r.y > L.list.y+L.list.h {
			continue
		}
		g.drawInvRow(clip, row, busy)
	}
	for _, t := range L.tiles {
		if t.cell.y+t.cell.h < L.list.y || t.cell.y > L.list.y+L.list.h {
			continue
		}
		g.drawBagTile(clip, t, t.item.ID == v.selID)
	}
	for _, f := range L.frags {
		if f.r.y+f.r.h < L.list.y || f.r.y > L.list.y+L.list.h {
			continue
		}
		g.drawFragCard(clip, f)
	}
	scrollRegion(screen, &v.scroll[v.tab], L.list.x, L.list.y, gridW, L.list.h, L.contentH)
	if v.tab == bagTabEquip {
		g.drawBagDetail(screen, L)
	}

	foot, clr := "", color.Color(themeMuted)
	switch {
	case v.err != "":
		foot, clr = v.err, themeOrange
	case v.tab == bagTabSpeedup:
		foot = "« Accélérer… » montre tes chronos en cours. Le jeu prend d'abord les accélérateurs les plus adaptés."
	case v.tab == bagTabEquip:
		foot = "Les pièces s'équipent dans Capitaines › Équipement."
	case v.tab == bagTabFrags:
		foot = "Touche un capitaine pour l'améliorer. Les fragments viennent des doublons de la Taverne."
	}
	if foot != "" {
		f := bodyFace(14, v.err != "")
		drawText(screen, ellipsize(foot, f, L.list.w), f, L.list.x+L.list.w/2, L.win.y+L.win.h-30, clr, alignCenter)
	}

	if v.picker != "" {
		g.drawBagPicker(screen)
	}
	if v.loot != nil {
		g.drawBagLoot(screen)
	}
}

func (g *Game) drawBagChips(screen *ebiten.Image, L invLayout) {
	v := &g.inv
	for _, c := range L.chips {
		r := c.r
		if c.isSlot {
			label := ""
			for _, s := range bagSlots {
				if s.id == c.slot {
					label = s.label
				}
			}
			drawTab(screen, r.x, r.y, r.w, r.h, label, v.eqSlot == c.slot)
			continue
		}
		if c.rarity == "" {
			drawTab(screen, r.x, r.y, r.w, r.h, "Toutes", v.eqRar == "")
			continue
		}
		active := v.eqRar == c.rarity
		drawTab(screen, r.x, r.y, r.w, r.h, "", active)
		rad := 9.0
		if active {
			rad = 11
		}
		vector.DrawFilledCircle(screen, float32(r.x+r.w/2), float32(r.y+r.h/2), float32(rad), rarityColor(c.rarity), vecAA)
		vector.StrokeCircle(screen, float32(r.x+r.w/2), float32(r.y+r.h/2), float32(rad), 1.5, themeInk, vecAA)
		if isHovered(r.x, r.y, r.w, r.h) && !pointer.usingTouch {
			g.bagTooltip(screen, rarityLabel(c.rarity), r)
		}
	}
}

// bagTooltip : petite étiquette sous un élément survolé.
func (g *Game) bagTooltip(screen *ebiten.Image, s string, r hudRect) {
	f := bodyFace(14, true)
	tw := textWidth(s, f)
	tx := math.Min(r.x+r.w/2-tw/2, float64(g.screenWidth)-tw-16)
	fillRoundRect(screen, tx-8, r.y+r.h+4, tw+16, 26, 8, themePanel)
	drawText(screen, s, f, tx, r.y+r.h+8, themeText, alignLeft)
}

// drawInvIcon : icône d'un objet (peinte sur fond de rareté si elle existe,
// sinon pictogramme) centrée sur (cx, cy).
func (g *Game) drawInvIcon(screen *ebiten.Image, it client.InventoryItem, cx, cy, size float64) {
	if drawItemTileCentered(screen, it.ID, it.Rarity, cx, cy, size) {
		return
	}
	icon := map[string]*ebiten.Image{
		"wood": g.iconWood, "stone": g.iconStone, "gold": g.iconGold, "rum": g.iconRum,
	}[it.Resource]
	if icon != nil {
		drawImgScaled(screen, icon, cx-size*0.36, cy-size*0.36, size*0.72, size*0.72)
		return
	}
	is := size * 0.66
	if it.Resource == "coral_pearl" {
		drawIcon(screen, "pearl", cx, cy, is, pearlColor)
		return
	}
	if rar, ok := eqChestFromID(it.ID); ok {
		drawIcon(screen, "chest", cx, cy, is, rarityColor(rar))
		return
	}
	clr := color.Color(themeGold)
	switch it.Category {
	case "summon_ticket", "equipment":
		clr = rarityColor(it.Rarity)
	case "production_boost":
		clr = themeGreen
	}
	name := map[string]string{"speedup": "clock", "chest": "bag", "shield": "shield", "summon_ticket": "ticket", "production_boost": "boost"}[it.Category]
	if it.Category == "speedup" {
		name, clr = speedupStyle(it.Scope)
	}
	if it.Category == "equipment" {
		name = "eq_" + it.Slot
	}
	drawIcon(screen, name, cx, cy, is, clr)
}

func (g *Game) drawInvRow(screen *ebiten.Image, row invRow, busy bool) {
	it, r := row.item, row.r
	drawCard(screen, r.x, r.y, r.w, r.h, it.Category == "chest")
	g.drawInvIcon(screen, it, r.x+14+invIconSize/2, r.y+r.h/2, invIconSize)

	tx := r.x + 14 + invIconSize + 16
	textW := r.w - (tx - r.x) - 14
	if row.hasUse {
		textW -= invBtnW + 16
	}
	title := bodyFace(17, true)
	qty := fmt.Sprintf("x%d", it.Qty)
	qtyW := textWidth(qty, title)
	name := ellipsize(it.Name, title, textW-qtyW-12)
	nameClr := color.Color(themeText)
	if it.Category == "equipment" {
		nameClr = rarityColor(it.Rarity)
	}
	drawText(screen, name, title, tx, r.y+12, nameClr, alignLeft)
	drawText(screen, qty, title, tx+textWidth(name, title)+10, r.y+12, themeGold, alignLeft)

	desc := it.Description
	if it.Category == "equipment" {
		desc = bagSlotNames[it.Slot] + " · " + rarityLabel(it.Rarity)
		if len(it.Lines) > 0 {
			desc += " · " + strings.Join(it.Lines, ", ")
		}
	}
	if desc == "" {
		desc = categoryLabelFR[it.Category]
	}
	body := bodyFace(14, false)
	for i, l := range wrapText(desc, body, textW) {
		if i == 2 {
			break
		}
		drawText(screen, l, body, tx, r.y+40+float64(i)*lineH(20), themeMuted, alignLeft)
	}

	if row.hasUse {
		kind := row.kind
		if busy && kind != btnDisabled && it.Category != "equipment" {
			kind = btnDisabled
		}
		drawButton(screen, row.use.x, row.use.y, row.use.w, row.use.h, row.label, kind)
		if it.ID == "chest_welcome" {
			tutMark("bag.chest", row.use)
		}
	}
	if row.hasAll {
		kind := btnSecondary
		if busy {
			kind = btnDisabled
		}
		drawButton(screen, row.useAll.x, row.useAll.y, row.useAll.w, row.useAll.h, fmt.Sprintf("Tout (%d)", it.Qty), kind)
	}
}

// drawBagTile : une pièce d'équipement (tuile + nom). La quantité est une
// petite pastille calée dans le coin, pour ne pas cacher le dessin.
func (g *Game) drawBagTile(screen *ebiten.Image, t invTile, selected bool) {
	it, r := t.item, t.r
	if selected {
		fillRoundRect(screen, r.x-5, r.y-5, r.w+10, r.h+10, 14, color.NRGBA{224, 176, 74, 46})
		strokeRoundRect(screen, r.x-5, r.y-5, r.w+10, r.h+10, 14, 2, themeGold)
	} else if isHovered(t.cell.x, t.cell.y, t.cell.w, t.cell.h) {
		fillRoundRect(screen, r.x-5, r.y-5, r.w+10, r.h+10, 14, color.NRGBA{255, 255, 255, 22})
	}
	g.drawInvIcon(screen, it, r.x+r.w/2, r.y+r.h/2, r.w)
	if it.Qty > 1 {
		f := bodyFace(12, true)
		s := fmt.Sprintf("x%d", it.Qty)
		bw := textWidth(s, f) + 10
		bx, by := r.x+r.w-bw-3, r.y+r.h-20-3
		fillRoundRect(screen, bx, by, bw, 20, 7, color.RGBA{20, 13, 7, 220})
		drawText(screen, s, f, bx+bw/2, by+2, themeText, alignCenter)
	}
	f := bodyFace(13, true)
	drawText(screen, ellipsize(it.Name, f, t.cell.w), f, t.cell.x+t.cell.w/2, r.y+r.h+6, rarityColor(it.Rarity), alignCenter)
}

// bagSelected : la pièce choisie, si elle est encore dans le Sac.
func (g *Game) bagSelected() (client.InventoryItem, bool) {
	if g.inv.data == nil || g.inv.selID == "" {
		return client.InventoryItem{}, false
	}
	for _, it := range g.inv.data.Items {
		if it.ID == g.inv.selID && it.Qty > 0 {
			return it, true
		}
	}
	return client.InventoryItem{}, false
}

func (g *Game) drawBagDetail(screen *ebiten.Image, L invLayout) {
	d := L.detail
	drawCard(screen, d.x, d.y, d.w, d.h, false)
	it, ok := g.bagSelected()
	if !ok {
		f := bodyFace(15, false)
		for i, l := range wrapText("Touche une pièce pour voir ses bonus et l'équiper.", f, d.w-40) {
			drawText(screen, l, f, d.x+d.w/2, d.y+40+float64(i)*lineH(22), themeMuted, alignCenter)
		}
		return
	}
	const big = 112.0
	g.drawInvIcon(screen, it, d.x+d.w/2, d.y+16+big/2, big)
	cy := d.y + 16 + big + 12
	tf := titleFace(22)
	for _, l := range wrapText(it.Name, tf, d.w-28) {
		drawText(screen, l, tf, d.x+d.w/2, cy, rarityColor(it.Rarity), alignCenter)
		cy += titleLineH(26)
	}
	sub := bodyFace(14, true)
	drawText(screen, bagSlotNames[it.Slot]+" · "+rarityLabel(it.Rarity), sub, d.x+d.w/2, cy+2, themeMuted, alignCenter)
	cy += lineH(24)
	body := bodyFace(15, false)
	for _, line := range it.Lines {
		for _, l := range wrapText(line, body, d.w-36) {
			if cy > L.detailBtn.y-lineH(46) {
				break
			}
			drawText(screen, l, body, d.x+18, cy, themeGreen, alignLeft)
			cy += lineH(21)
		}
	}
	drawText(screen, fmt.Sprintf("Dans ton Sac : x%d", it.Qty), bodyFace(14, true), d.x+d.w/2, L.detailBtn.y-28, themeGold, alignCenter)
	b := L.detailBtn
	drawButton(screen, b.x, b.y, b.w, b.h, "Équiper un capitaine", btnPrimary)
}

// ---------------------------------------------------------------------------
// « Accélérer… » : choix du chrono

type bagPickerLayout struct {
	win, close, done hudRect
	jobs             []timerJob // btn = bouton de chaque chrono
}

func (g *Game) bagPickerItem() (client.InventoryItem, bool) {
	if g.inv.data != nil {
		for _, it := range g.inv.data.Items {
			if it.ID == g.inv.picker {
				return it, true
			}
		}
	}
	return client.InventoryItem{}, false
}

func (g *Game) bagPickerLayout() bagPickerLayout {
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	it, _ := g.bagPickerItem()
	jobs := g.bagJobsFor(it)
	const rowH = 64.0
	w := math.Min(560, sw-60)
	h := math.Min(150+math.Max(1, float64(len(jobs)))*rowH+60, sh-40)
	P := bagPickerLayout{win: hudRect{math.Round(sw/2 - w/2), math.Round(sh/2 - h/2), w, h}}
	P.close = hudRect{P.win.x + w - 46, P.win.y + 11, 32, 32}
	P.done = hudRect{P.win.x + w/2 - 90, P.win.y + h - 60, 180, 44}
	y := P.win.y + 120
	for _, j := range jobs {
		if y+rowH > P.done.y-8 {
			break
		}
		j.btn = hudRect{P.win.x + w - 24 - 140, y + (rowH-40)/2 - 4, 140, 40}
		P.jobs = append(P.jobs, j)
		y += rowH
	}
	return P
}

func (g *Game) drawBagPicker(screen *ebiten.Image) {
	it, ok := g.bagPickerItem()
	if !ok {
		g.inv.picker = ""
		return
	}
	P := g.bagPickerLayout()
	drawDimBackground(screen, 120)
	drawWindowFrame(screen, P.win.x, P.win.y, P.win.w, P.win.h, "Accélérer un chrono")
	drawCloseButton(screen, P.close.x+16, P.close.y+16, 16)
	g.drawInvIcon(screen, it, P.win.x+24+24, P.win.y+62+24, 48)
	drawText(screen, fmt.Sprintf("%s  x%d", it.Name, it.Qty), bodyFace(16, true), P.win.x+84, P.win.y+66, themeText, alignLeft)
	drawText(screen, ellipsize(it.Description, bodyFace(14, false), P.win.w-110), bodyFace(14, false), P.win.x+84, P.win.y+90, themeMuted, alignLeft)
	if len(P.jobs) == 0 {
		drawText(screen, "Aucun chrono en cours pour cet accélérateur.", bodyFace(15, false), P.win.x+P.win.w/2, P.win.y+140, themeMuted, alignCenter)
	}
	for _, j := range P.jobs {
		y := j.btn.y + 4 - (64-40)/2
		drawCard(screen, P.win.x+16, y, P.win.w-32, 58, false)
		f := bodyFace(15, true)
		drawText(screen, ellipsize(j.label, f, P.win.w-210), f, P.win.x+30, y+8, themeText, alignLeft)
		drawText(screen, "Reste "+humanDuration(int(j.remaining.Seconds())), bodyFace(14, false), P.win.x+30, y+32, themeMuted, alignLeft)
		kind := btnPrimary
		if g.inv.busy {
			kind = btnDisabled
		}
		drawButton(screen, j.btn.x, j.btn.y, j.btn.w, j.btn.h, j.action, kind)
	}
	drawButton(screen, P.done.x, P.done.y, P.done.w, P.done.h, "Fermer", btnSecondary)
}

// ---------------------------------------------------------------------------
// Récapitulatif du butin

type bagLoot struct {
	from   string
	grants []client.ItemGrant
}

// lootSource : « 3 x Coffre d'équipement rare » (nom pris avant l'envoi).
func (g *Game) lootSource(id string, qty int) string {
	name := g.itemShortName(id)
	if qty > 1 {
		return fmt.Sprintf("%d x %s", qty, name)
	}
	return name
}

type bagLootLayout struct {
	win, ok hudRect
	cells   []hudRect
	grants  []client.ItemGrant
}

const bagLootTile = 72.0

func (g *Game) bagLootLayout() bagLootLayout {
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	var grants []client.ItemGrant
	if g.inv.loot != nil {
		for _, gr := range g.inv.loot.grants {
			if gr.Qty > 0 {
				grants = append(grants, gr)
			}
		}
	}
	w := math.Min(620, sw-60)
	cellW, gap := 104.0, 10.0
	cols := int(math.Max(1, math.Floor((w-40+gap)/(cellW+gap))))
	rows := (len(grants) + cols - 1) / cols
	cellH := bagLootTile + 44
	h := 128 + float64(rows)*(cellH+gap) + 70
	maxRows := rows
	if h > sh-40 {
		maxRows = int(math.Max(1, math.Floor((sh-40-198)/(cellH+gap))))
		h = 128 + float64(maxRows)*(cellH+gap) + 70
	}
	L := bagLootLayout{win: hudRect{math.Round(sw/2 - w/2), math.Round(sh/2 - h/2), w, h}}
	n := len(grants)
	if n > maxRows*cols {
		n = maxRows * cols
	}
	inRow := math.Min(float64(cols), float64(n))
	startX := L.win.x + w/2 - (inRow*cellW+(inRow-1)*gap)/2
	for i := 0; i < n; i++ {
		c, r := i%cols, i/cols
		L.cells = append(L.cells, hudRect{startX + float64(c)*(cellW+gap), L.win.y + 110 + float64(r)*(cellH+gap), cellW, cellH})
	}
	L.grants = grants[:n]
	L.ok = hudRect{L.win.x + w/2 - 100, L.win.y + h - 62, 200, 46}
	return L
}

func (g *Game) drawBagLoot(screen *ebiten.Image) {
	lt := g.inv.loot
	L := g.bagLootLayout()
	drawDimBackground(screen, 140)
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Butin")
	f := bodyFace(15, false)
	drawText(screen, ellipsize("Ouvert : "+lt.from, f, L.win.w-40), f, L.win.x+L.win.w/2, L.win.y+68, themeMuted, alignCenter)
	for i, c := range L.cells {
		gr := L.grants[i]
		cx, cy := c.x+c.w/2, c.y+bagLootTile/2
		name, qty := "", ""
		if gr.Resource != "" {
			fillRoundRect(screen, cx-bagLootTile/2, c.y, bagLootTile, bagLootTile, 12, color.NRGBA{255, 255, 255, 22})
			icon := map[string]*ebiten.Image{"wood": g.iconWood, "stone": g.iconStone, "gold": g.iconGold, "rum": g.iconRum}[gr.Resource]
			switch {
			case icon != nil:
				drawImgScaled(screen, icon, cx-26, cy-26, 52, 52)
			case gr.Resource == "coral_pearl" || gr.Resource == "pearls":
				drawIcon(screen, "pearl", cx, cy, 44, pearlColor)
			case gr.Resource == "tickets":
				drawIcon(screen, "ticket", cx, cy, 44, themeGold)
			default:
				drawIcon(screen, "bag", cx, cy, 44, themeGold)
			}
			name, qty = resourceNameFR[gr.Resource], "+"+formatThousands(gr.Qty)
			if name == "" {
				name = gr.Resource
			}
		} else {
			it := client.InventoryItem{ID: gr.Item}
			if g.inv.data != nil {
				for _, x := range g.inv.data.Items {
					if x.ID == gr.Item {
						it = x
					}
				}
			}
			if it.Name == "" {
				it.Name = g.itemShortName(gr.Item)
				if s, scope, ok := speedupFromID(gr.Item); ok {
					it.Category, it.Scope, it.Seconds = "speedup", scope, s
				}
			}
			g.drawInvIcon(screen, it, cx, cy, bagLootTile)
			name, qty = it.Name, fmt.Sprintf("x%d", int(gr.Qty))
		}
		qf := bodyFace(15, true)
		drawText(screen, qty, qf, cx, c.y+bagLootTile+4, themeGold, alignCenter)
		nf := bodyFace(12, false)
		drawText(screen, ellipsize(name, nf, c.w), nf, cx, c.y+bagLootTile+24, themeMuted, alignCenter)
	}
	if extra := len(lt.grants) - len(L.cells); extra > 0 {
		drawText(screen, fmt.Sprintf("… et %d autre(s)", extra), bodyFace(14, false), L.win.x+L.win.w/2, L.ok.y-24, themeMuted, alignCenter)
	}
	drawButton(screen, L.ok.x, L.ok.y, L.ok.w, L.ok.h, "Super !", btnPrimary)
}

// ---------------------------------------------------------------------------
// Clics

func (g *Game) openInventoryUI() {
	g.closeMainPanels()
	v := &g.inv
	v.open = true
	v.err = ""
	v.picker = ""
	v.loot = nil
	if !v.busy {
		g.fetchInventory()
	}
	g.loadCaptainsForUI() // pour l'onglet Fragments
}

// openCaptainEquipFromBag : « Équiper » sur une pièce du Sac -> fiche
// Capitaines, onglet Équipement, emplacement de la pièce déjà choisi.
func (g *Game) openCaptainEquipFromBag(slot string) {
	g.closeMainPanels()
	if g.state == StateWorldMap {
		g.enterIslandView()
	}
	g.ui.ShowCaptainUI = true
	g.loadCaptainsForUI()
	g.ui.CaptainUITab = "equip"
	g.ui.CaptainUIScroll = 0
	g.ui.CaptainEquipSlot = slot
}

// UpdateInventoryUI : clics dans le Sac. Renvoie true si l'entrée a été utilisée.
func (g *Game) UpdateInventoryUI() bool {
	v := &g.inv
	if !v.open {
		return false
	}
	if g.boost.open || g.boost.shownFrame == pointer.frame {
		return true // la liste des bâtiments à booster est par-dessus
	}
	if isKeyJustPressed(ebiten.KeyEscape) {
		switch {
		case v.loot != nil:
			v.loot = nil
		case v.picker != "":
			v.picker = ""
		default:
			v.open = false
		}
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return true
	}
	mx, my := cursorPositionF()

	if v.loot != nil {
		L := g.bagLootLayout()
		if L.ok.has(mx, my) || !L.win.has(mx, my) {
			v.loot = nil
		}
		return true
	}
	if v.picker != "" {
		P := g.bagPickerLayout()
		if P.close.has(mx, my) || P.done.has(mx, my) || !P.win.has(mx, my) {
			v.picker = ""
			return true
		}
		for _, j := range P.jobs {
			if j.btn.has(mx, my) && !v.busy {
				g.speedupTimer(j.kind, j.id, j.free)
				return true
			}
		}
		return true
	}

	L := g.invLayout()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		v.open = false
		return true
	}
	for i, r := range L.tabs {
		if r.has(mx, my) {
			v.tab = i
			v.err = ""
			if i == bagTabFrags {
				g.loadCaptainsForUI() // fragments à jour
			}
			return true
		}
	}
	for _, c := range L.chips {
		if !c.r.has(mx, my) {
			continue
		}
		if c.isSlot {
			v.eqSlot = c.slot
		} else {
			v.eqRar = c.rarity
		}
		v.scroll[bagTabEquip] = 0
		return true
	}
	if v.tab == bagTabEquip && L.detail.has(mx, my) {
		if it, ok := g.bagSelected(); ok && L.detailBtn.has(mx, my) {
			g.openCaptainEquipFromBag(it.Slot)
		}
		return true
	}
	if !L.list.has(mx, my) {
		return true
	}
	for _, f := range L.frags {
		if f.r.has(mx, my) {
			g.inv.open, g.inv.picker, g.inv.loot = false, "", nil
			g.openCaptainUpgradeFromBag()
			return true
		}
	}
	for _, t := range L.tiles {
		if t.cell.has(mx, my) {
			if v.selID == t.item.ID {
				v.selID = ""
			} else {
				v.selID = t.item.ID
			}
			return true
		}
	}
	for _, row := range L.rows {
		switch {
		case row.hasUse && row.use.has(mx, my):
			it := row.item
			switch it.Category {
			case "equipment":
				g.openCaptainEquipFromBag(it.Slot)
			case "speedup":
				if row.kind != btnDisabled {
					v.picker = it.ID
				}
			case "summon_ticket", "wallet_tickets":
				g.openTavernFromBag()
			case "wallet_pearls":
				g.inv.open, g.inv.picker, g.inv.loot = false, "", nil
				g.openForgeUI()
			case "production_boost":
				g.openBoostForItem(it)
			default:
				g.useItem(it.ID, 1)
			}
			return true
		case row.hasAll && row.useAll.has(mx, my):
			g.useItem(row.item.ID, row.item.Qty)
			return true
		}
	}
	return true
}
