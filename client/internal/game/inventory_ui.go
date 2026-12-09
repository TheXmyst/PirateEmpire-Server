package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
)

// inventory_ui.go : le Sac et les accélérateurs.
//   - le Sac (bouton « Sac » de la barre du bas) : les objets du joueur,
//     avec « Utiliser » pour les caisses, coffres et boucliers ;
//   - les accélérateurs ne s'utilisent pas depuis le Sac mais sur un chrono :
//     bouton « Accélérer » dans le panneau « En cours » et dans la fenêtre
//     d'un bâtiment en chantier. Le serveur choisit ceux qui gâchent le
//     moins (les spécialisés d'abord) ;
//   - sous 5 minutes restantes, un chrono se termine gratuitement.
// Le Sac vient du serveur (GET /inventory), rafraîchi toutes les 30 s.

const inventoryPollEvery = 30 * time.Second

type invUI struct {
	data      *client.Inventory
	playerID  uuid.UUID
	busy      bool
	lastFetch time.Time

	open    bool
	scrollY float64
	err     string
}

// ---------------------------------------------------------------------------
// Données

func (g *Game) updateInventory() {
	if g.player == nil || g.state == StateLogin {
		return
	}
	v := &g.inv
	if v.playerID != g.player.ID {
		*v = invUI{playerID: g.player.ID}
	}
	if !v.busy && time.Since(v.lastFetch) >= inventoryPollEvery {
		g.fetchInventory()
	}
}

func (g *Game) fetchInventory() {
	v := &g.inv
	v.busy = true
	v.lastFetch = time.Now()
	go func() {
		defer func() { v.busy = false }()
		data, err := g.api.GetInventory()
		if err != nil {
			g.Log("[ITEMS] chargement du Sac impossible : %v", err)
			return
		}
		v.data = data
	}()
}

// refreshStatusSoon : recharge l'île tout de suite, puis une seconde plus
// tard (le serveur termine les chronos à son prochain tour de boucle).
func (g *Game) refreshStatusSoon() {
	if p, err := g.api.GetStatus(); err == nil {
		g.updateChan <- p
	}
	time.Sleep(1500 * time.Millisecond)
	if p, err := g.api.GetStatus(); err == nil {
		g.updateChan <- p
	}
}

func (g *Game) useItem(id string, qty int) {
	v := &g.inv
	if v.busy {
		return
	}
	v.busy = true
	v.err = ""
	go func() {
		defer func() { v.busy = false }()
		res, err := g.api.UseItem(id, qty)
		if err != nil {
			v.err = friendlyError(err)
			return
		}
		v.data = &res.Inventory
		v.lastFetch = time.Now()
		msg := res.Message
		if txt := g.grantsTextOf(res.Granted); txt != "" {
			msg = "Reçu : " + txt
		}
		g.showToast(msg)
		g.refreshStatusSoon()
	}()
}

// speedupTimer accélère (ou termine gratuitement) un chrono.
func (g *Game) speedupTimer(kind, id string, free bool) {
	v := &g.inv
	if v.busy {
		return
	}
	v.busy = true
	go func() {
		defer func() { v.busy = false }()
		res, err := g.api.SpeedupTimer(kind, id, free)
		if err != nil {
			g.showError = true
			g.errorMessage = friendlyError(err)
			g.errorDebounce = 60
			return
		}
		v.data = &res.Inventory
		v.lastFetch = time.Now()
		if res.Finished {
			g.showToast("Terminé !")
		} else {
			g.showToast("Encore " + humanDuration(res.RemainingSeconds))
		}
		g.refreshStatusSoon()
	}()
}

// showToast : petit message en haut de l'écran (même bandeau que les quêtes).
func (g *Game) showToast(msg string) {
	if msg == "" {
		return
	}
	g.quest.toast = msg
	g.quest.toastTill = time.Now().Add(4 * time.Second)
}

// freeFinishSeconds : sous ce temps restant, un chrono se termine gratuitement
// (0 avec un vieux serveur : pas de bouton).
func (g *Game) freeFinishSeconds() int {
	if g.inv.data != nil && g.inv.data.FreeFinishSeconds > 0 {
		return g.inv.data.FreeFinishSeconds
	}
	if g.player != nil && len(g.player.Islands) > 0 {
		return g.player.Islands[0].FreeFinishSeconds
	}
	return 0
}

// speedupSecondsFor : total des accélérateurs du Sac valables pour un chrono.
func (g *Game) speedupSecondsFor(kind string) int {
	if g.inv.data == nil {
		return 0
	}
	total := 0
	for _, it := range g.inv.data.Items {
		if it.Category != "speedup" {
			continue
		}
		if it.Scope == "any" || it.Scope == kind {
			total += it.Seconds * it.Qty
		}
	}
	return total
}

// timerAction : le bouton à montrer à côté d'un chrono ("" = aucun).
func (g *Game) timerAction(kind string, remaining time.Duration) (label string, free bool) {
	if free := g.freeFinishSeconds(); free > 0 && remaining.Seconds() <= float64(free) {
		return "Gratuit", true
	}
	if g.speedupSecondsFor(kind) > 0 {
		return "Accélérer", false
	}
	return "", false
}

// chestsToOpen : coffres et caisses qui attendent dans le Sac (pastille).
func (g *Game) chestsToOpen() int {
	if g.inv.data == nil {
		return 0
	}
	n := 0
	for _, it := range g.inv.data.Items {
		if it.Category == "chest" {
			n += it.Qty
		}
	}
	return n
}

// humanDuration : 3900 -> "1 h 05", 300 -> "5 min", 40 -> "40 s".
func humanDuration(secs int) string {
	switch {
	case secs <= 0:
		return "0 s"
	case secs < 60:
		return fmt.Sprintf("%d s", secs)
	case secs < 3600:
		return fmt.Sprintf("%d min", (secs+59)/60)
	case secs < 86400:
		h, m := secs/3600, (secs%3600)/60
		if m == 0 {
			return fmt.Sprintf("%d h", h)
		}
		return fmt.Sprintf("%d h %02d", h, m)
	}
	d, h := secs/86400, (secs%86400)/3600
	if h == 0 {
		return fmt.Sprintf("%d j", d)
	}
	return fmt.Sprintf("%d j %d h", d, h)
}

var resourceNameFR = map[string]string{
	"wood": "bois", "stone": "pierre", "gold": "or", "rum": "rhum", "tickets": "tickets",
}

// itemShortName : nom court d'un objet à partir de son identifiant, pour les
// récompenses (le Sac, lui, reçoit les vrais noms du serveur).
func (g *Game) itemShortName(id string) string {
	if g.inv.data != nil {
		for _, it := range g.inv.data.Items {
			if it.ID == id {
				return it.Name
			}
		}
	}
	if secs, scope, ok := speedupFromID(id); ok {
		switch scope {
		case "building":
			return "Accél. construction " + humanDuration(secs)
		case "research":
			return "Accél. recherche " + humanDuration(secs)
		case "ship":
			return "Accél. navire " + humanDuration(secs)
		case "heal":
			return "Accél. soin " + humanDuration(secs)
		}
		return "Accélérateur " + humanDuration(secs)
	}
	if n, ok := pearlsFromID(id); ok {
		return fmt.Sprintf("Bourse de %d perles", n)
	}
	if r, ok := eqChestFromID(id); ok {
		return "Coffre d'équipement " + strings.ToLower(rarityLabel(r))
	}
	parts := strings.Split(id, "_")
	switch {
	case len(parts) == 3 && parts[0] == "crate":
		return "Caisse de " + resourceNameFR[parts[1]] + " " + parts[2]
	case len(parts) == 2 && parts[0] == "shield":
		return "Bouclier " + strings.Replace(parts[1], "h", " h", 1)
	case parts[0] == "chest":
		return "Coffre"
	}
	return id
}

// pearlsFromID : "pearls_50" -> 50 perles de corail.
func pearlsFromID(id string) (int, bool) {
	if !strings.HasPrefix(id, "pearls_") {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(id, "pearls_"))
	return n, err == nil && n > 0
}

// eqChestFromID : "chest_eq_rare" -> "rare" (coffre d'équipement).
func eqChestFromID(id string) (string, bool) {
	if !strings.HasPrefix(id, "chest_eq_") {
		return "", false
	}
	return strings.TrimPrefix(id, "chest_eq_"), true
}

// crateFromID : "crate_wood_5k" -> ("wood", 5000). Faux si ce n'est pas
// une caisse de ressources.
func crateFromID(id string) (string, float64, bool) {
	parts := strings.Split(id, "_")
	if len(parts) != 3 || parts[0] != "crate" {
		return "", 0, false
	}
	d, mult := parts[2], 1.0
	if strings.HasSuffix(d, "k") {
		d, mult = strings.TrimSuffix(d, "k"), 1000
	}
	n, err := strconv.ParseFloat(d, 64)
	if err != nil || n <= 0 {
		return "", 0, false
	}
	return parts[1], n * mult, true
}

// crateTotals : valeur totale des caisses de ressources d'une récompense.
func crateTotals(items []client.ItemGrant) map[string]float64 {
	out := map[string]float64{}
	for _, it := range items {
		if res, v, ok := crateFromID(it.Item); ok {
			out[res] += v * it.Qty
		}
	}
	return out
}

// speedupFromID : "speed_build_1h" -> 3600 s, "building".
func speedupFromID(id string) (int, string, bool) {
	parts := strings.Split(id, "_")
	if len(parts) < 2 || parts[0] != "speed" {
		return 0, "", false
	}
	scope := "any"
	if len(parts) == 3 {
		scope = map[string]string{"build": "building", "research": "research", "ship": "ship", "heal": "heal"}[parts[1]]
	}
	d := parts[len(parts)-1]
	mult := 1
	switch {
	case strings.HasSuffix(d, "min"):
		d, mult = strings.TrimSuffix(d, "min"), 60
	case strings.HasSuffix(d, "h"):
		d, mult = strings.TrimSuffix(d, "h"), 3600
	default:
		return 0, "", false
	}
	n, err := strconv.Atoi(d)
	if err != nil || scope == "" {
		return 0, "", false
	}
	return n * mult, scope, true
}

// Couleurs des familles d'accélérateurs (Sac, Infirmerie).
var (
	speedColorBuild    = color.RGBA{232, 160, 96, 255}  // construction : orange
	speedColorResearch = color.RGBA{132, 186, 240, 255} // recherche : bleu
	speedColorShip     = color.RGBA{108, 206, 196, 255} // chantier naval : turquoise
	speedColorHeal     = color.RGBA{240, 128, 140, 255} // soin : rose
)

// speedupStyle : icône et couleur d'un accélérateur selon sa famille
// (les universels gardent l'horloge dorée).
func speedupStyle(scope string) (string, color.Color) {
	switch scope {
	case "building":
		return "hammer", speedColorBuild
	case "research":
		return "book", speedColorResearch
	case "ship":
		return "anchor", speedColorShip
	case "heal":
		return "cross", speedColorHeal
	}
	return "clock", themeGold
}

// grantsTextOf : « +1 000 bois, 2 x Accélérateur 5 min ».
func (g *Game) grantsTextOf(grants []client.ItemGrant) string {
	var parts []string
	for _, gr := range grants {
		if gr.Qty <= 0 {
			continue
		}
		if gr.Resource != "" {
			parts = append(parts, "+"+formatThousands(gr.Qty)+" "+resourceNameFR[gr.Resource])
		} else if gr.Item != "" {
			parts = append(parts, fmt.Sprintf("%d x %s", int(gr.Qty), g.itemShortName(gr.Item)))
		}
	}
	return strings.Join(parts, ", ")
}

// speedupTotalText : « accél. 1 h 10 » pour une liste d'objets de récompense
// (seulement les accélérateurs), "" s'il n'y en a pas.
func speedupTotalText(items []client.ItemGrant) string {
	secs := 0
	for _, it := range items {
		if s, _, ok := speedupFromID(it.Item); ok {
			secs += s * int(it.Qty)
		}
	}
	if secs == 0 {
		return ""
	}
	return "accél. " + humanDuration(secs)
}

// ---------------------------------------------------------------------------
// Sac : géométrie partagée par l'affichage et les clics

type invRow struct {
	item           client.InventoryItem
	r, use, useAll hudRect
	hasUse, hasAll bool
}

type invLayout struct {
	win, close, list hudRect
	rows             []invRow
	contentH         float64
}

const invRowH, invRowGap = 74.0, 8.0

func (g *Game) invLayout() invLayout {
	w := math.Min(640, float64(g.screenWidth)-40)
	h := math.Min(560, float64(g.screenHeight)-40)
	L := invLayout{win: hudRect{float64(g.screenWidth)/2 - w/2, float64(g.screenHeight)/2 - h/2, w, h}}
	x, y := L.win.x, L.win.y
	L.close = hudRect{x + w - 46, y + 11, 32, 32}
	L.list = hudRect{x + 20, y + 70, w - 40, h - 70 - 34}
	if g.inv.data == nil {
		return L
	}
	cy := L.list.y + 10 - g.inv.scrollY
	for _, it := range g.inv.data.Items {
		row := invRow{item: it, r: hudRect{L.list.x + 10, cy, L.list.w - 20, invRowH}}
		bx := row.r.x + row.r.w - 12 - 110
		if it.Usable {
			row.use, row.hasUse = hudRect{bx, cy + 10, 110, 30}, true
			if it.Qty > 1 && it.Category != "shield" && it.Category != "production_boost" {
				row.useAll, row.hasAll = hudRect{bx, cy + 44, 110, 24}, true
			}
		}
		L.rows = append(L.rows, row)
		cy += invRowH + invRowGap
	}
	L.contentH = cy + g.inv.scrollY - L.list.y
	return L
}

// ---------------------------------------------------------------------------
// Sac : affichage

func (g *Game) drawInventoryUI(screen *ebiten.Image) {
	v := &g.inv
	if !v.open {
		return
	}
	L := g.invLayout()
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Sac")
	drawCloseButton(screen, L.close.x+16, L.close.y+16, 16)
	if v.data != nil && v.data.Tickets > 0 {
		drawText(screen, fmt.Sprintf("Tickets de recrutement : %d", v.data.Tickets), bodyFace(13, true),
			L.close.x-14, L.win.y+20, themeGold, alignRight)
	}

	drawInset(screen, L.list.x, L.list.y, L.list.w, L.list.h)
	clip := screen.SubImage(image.Rect(int(L.list.x), int(L.list.y+2), int(L.list.x+L.list.w), int(L.list.y+L.list.h-2))).(*ebiten.Image)
	switch {
	case v.data == nil:
		drawText(screen, "Ouverture du Sac…", bodyFace(15, false), L.list.x+L.list.w/2, L.list.y+40, themeMuted, alignCenter)
	case len(L.rows) == 0:
		drawText(screen, "Ton Sac est vide. Les quêtes et les coffres le rempliront !", bodyFace(15, false),
			L.list.x+L.list.w/2, L.list.y+40, themeMuted, alignCenter)
	}
	for _, row := range L.rows {
		if row.r.y+row.r.h < L.list.y || row.r.y > L.list.y+L.list.h {
			continue
		}
		g.drawInvRow(clip, row, v.busy)
	}
	scrollRegion(screen, &v.scrollY, L.list.x, L.list.y, L.list.w, L.list.h, L.contentH)

	foot := "Les accélérateurs s'utilisent avec le bouton « Accélérer » d'un chrono."
	clr := color.Color(themeMuted)
	if v.err != "" {
		foot, clr = v.err, themeOrange
	}
	f := bodyFace(13, v.err != "")
	drawText(screen, ellipsize(foot, f, L.list.w), f, L.list.x+L.list.w/2, L.win.y+L.win.h-26, clr, alignCenter)
}

var categoryLabelFR = map[string]string{
	"speedup": "Accélérateur", "resource": "Caisse", "chest": "Coffre", "shield": "Bouclier",
	"summon_ticket": "Ticket garanti", "production_boost": "Boost de production",
	"equipment": "Équipement de capitaine",
}

func (g *Game) drawInvRow(screen *ebiten.Image, row invRow, busy bool) {
	it, r := row.item, row.r
	drawCard(screen, r.x, r.y, r.w, r.h, it.Category == "chest")

	// Pastille de catégorie, avec l'icône de la ressource pour les caisses.
	icon := map[string]*ebiten.Image{
		"wood": g.iconWood, "stone": g.iconStone, "gold": g.iconGold, "rum": g.iconRum,
	}[it.Resource]
	if drawItemTileCentered(screen, it.ID, it.Rarity, r.x+33, r.y+37, 50) {
		// icône peinte sur le fond de sa rareté
	} else if icon != nil {
		drawImgScaled(screen, icon, r.x+14, r.y+20, 34, 34)
	} else if it.Resource == "coral_pearl" {
		drawIcon(screen, "pearl", r.x+31, r.y+37, 32, pearlColor)
	} else if rar, ok := eqChestFromID(it.ID); ok {
		drawIcon(screen, "chest", r.x+31, r.y+37, 32, rarityColor(rar))
	} else {
		clr := color.Color(themeGold)
		if it.Category == "summon_ticket" {
			clr = rarityColor(it.Rarity)
		}
		if it.Category == "production_boost" {
			clr = themeGreen
		}
		if it.Category == "equipment" {
			clr = rarityColor(it.Rarity)
		}
		name := map[string]string{"speedup": "clock", "chest": "bag", "shield": "shield", "summon_ticket": "ticket", "production_boost": "boost"}[it.Category]
		if it.Category == "speedup" {
			name, clr = speedupStyle(it.Scope)
		}
		if it.Category == "equipment" {
			name = "eq_" + it.Slot
		}
		drawIcon(screen, name, r.x+31, r.y+37, 32, clr)
	}

	textW := r.w - 70 - 140
	tx := r.x + 62
	title := bodyFace(15, true)
	name := ellipsize(it.Name, title, textW-50)
	drawText(screen, name, title, tx, r.y+10, themeText, alignLeft)
	drawText(screen, fmt.Sprintf("x%d", it.Qty), bodyFace(15, true), tx+textWidth(name, title)+10, r.y+10, themeGold, alignLeft)

	desc := it.Description
	if desc == "" {
		desc = categoryLabelFR[it.Category]
	}
	body := bodyFace(12, false)
	for i, l := range wrapText(desc, body, textW) {
		if i == 2 {
			break
		}
		drawText(screen, l, body, tx, r.y+34+float64(i)*lineH(16), themeMuted, alignLeft)
	}

	if row.hasUse {
		kind := btnPrimary
		if busy {
			kind = btnDisabled
		}
		label := "Utiliser"
		if it.Category == "chest" {
			label = "Ouvrir"
		}
		if it.Category == "summon_ticket" {
			label = "À la Taverne"
		}
		drawButton(screen, row.use.x, row.use.y, row.use.w, row.use.h, label, kind)
		if it.ID == "chest_welcome" {
			tutMark("bag.chest", row.use)
		}
	} else if it.Category == "speedup" {
		drawText(screen, "Sur un chrono", bodyFace(12, true), r.x+r.w-12-55, r.y+r.h/2-8, themeMuted, alignCenter)
	} else if it.Category == "equipment" {
		drawText(screen, "Capitaines >", bodyFace(12, true), r.x+r.w-12-55, r.y+8, themeMuted, alignCenter)
		drawText(screen, "Équipement", bodyFace(12, true), r.x+r.w-12-55, r.y+26, themeMuted, alignCenter)
	}
	if row.hasAll {
		kind := btnSecondary
		if busy {
			kind = btnDisabled
		}
		drawButton(screen, row.useAll.x, row.useAll.y, row.useAll.w, row.useAll.h, fmt.Sprintf("Tout (%d)", it.Qty), kind)
	}
}

// ---------------------------------------------------------------------------
// Sac : clics

func (g *Game) openInventoryUI() {
	g.closeMainPanels()
	v := &g.inv
	v.open = true
	v.err = ""
	v.scrollY = 0
	if !v.busy {
		g.fetchInventory()
	}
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
		v.open = false
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return true
	}
	L := g.invLayout()
	mx, my := cursorPositionF()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		v.open = false
		return true
	}
	if !L.list.has(mx, my) {
		return true
	}
	for _, row := range L.rows {
		switch {
		case row.hasUse && row.use.has(mx, my):
			if row.item.Category == "summon_ticket" {
				g.openTavernFromBag()
				return true
			}
			if row.item.Category == "production_boost" {
				g.openBoostForItem(row.item)
				return true
			}
			g.useItem(row.item.ID, 1)
			return true
		case row.hasAll && row.useAll.has(mx, my):
			g.useItem(row.item.ID, row.item.Qty)
			return true
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Chronos du panneau « En cours »

// timerJob : un chrono en cours.
type timerJob struct {
	label     string
	remaining time.Duration
	progress  float64
	kind, id  string // pour /timers/speedup
	action    string // "Accélérer", "Gratuit" ou ""
	free      bool
	btn       hudRect
}

// buildingTimerLeft : temps restant d'un bâtiment en chantier (à jour).
func (g *Game) buildingTimerLeft(id uuid.UUID) (time.Duration, bool) {
	if g.player == nil || len(g.player.Islands) == 0 {
		return 0, false
	}
	for _, b := range g.player.Islands[0].Buildings {
		if b.ID == id && b.Constructing && !b.FinishTime.IsZero() {
			return time.Until(b.FinishTime), true
		}
	}
	return 0, false
}

// buildQueueState : chantiers en cours et nombre de files autorisées.
func (g *Game) buildQueueState() (busy, max int) {
	max = 1
	if g.player == nil || len(g.player.Islands) == 0 {
		return 0, max
	}
	island := g.player.Islands[0]
	if island.BuildQueues > 0 {
		max = island.BuildQueues
	}
	for _, b := range island.Buildings {
		if b.Constructing {
			busy++
		}
	}
	return busy, max
}

// buildQueueFull : toutes les files de construction sont prises ?
func (g *Game) buildQueueFull() bool {
	busy, max := g.buildQueueState()
	return busy >= max
}

// buildQueueFullMessage : même texte que le serveur.
func (g *Game) buildQueueFullMessage() string {
	_, max := g.buildQueueState()
	if max <= 1 {
		return "Un chantier est déjà en cours. La 2e file de construction s'ouvre à l'Hôtel de Ville niveau 3."
	}
	return fmt.Sprintf("Tes %d files de construction sont occupées.", max)
}

// buildingDurationFromServer : chrono envoyé par le serveur pour passer
// bType au niveau level (0 si inconnu).
func (g *Game) buildingDurationFromServer(bType string, level int) time.Duration {
	if g.player == nil || len(g.player.Islands) == 0 {
		return 0
	}
	island := g.player.Islands[0]
	secs := 0.0
	if level == 1 {
		secs = island.BuildTimes[bType]
	} else {
		for _, b := range island.Buildings {
			if b.Type == bType && b.Level == level-1 {
				secs = b.NextLevelTime
			}
		}
	}
	return time.Duration(secs * float64(time.Second))
}

// openTavernFromBag : « À la Taverne » sur un ticket garanti du Sac.
func (g *Game) openTavernFromBag() {
	hasTavern := false
	if g.player != nil && len(g.player.Islands) > 0 {
		for _, b := range g.player.Islands[0].Buildings {
			if b.Type == "Tavern" && b.Level >= 1 {
				hasTavern = true
			}
		}
	}
	if !hasTavern {
		g.inv.err = "Construis la Taverne pour utiliser ce ticket."
		return
	}
	g.closeMainPanels()
	if g.state == StateWorldMap {
		g.enterIslandView() // la Taverne s'ouvre sur l'île
	}
	g.ui.ShowTavernUI = true
}
