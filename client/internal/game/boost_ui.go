package game

import (
	"fmt"
	"image/color"
	"math"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
)

// boost_ui.go : boosts de production (+50 % pendant 24 h ou 48 h).
//   - depuis le Sac : « Utiliser » ouvre une petite liste des bâtiments de
//     production (Scierie, Carrière, Mine d'Or, Distillerie) ;
//   - depuis la fenêtre d'un de ces bâtiments : « Booster » ouvre la liste
//     des boosts du Sac ;
//   - le bâtiment boosté affiche « +50 % » et le temps restant sur sa plaque.
// Un 2e boost sur un bâtiment déjà boosté ajoute du temps (le serveur décide).

var productionBuildingTypes = map[string]bool{"Scierie": true, "Carrière": true, "Mine d'Or": true, "Distillerie": true}

type boostUI struct {
	open bool
	// Depuis le Sac : l'objet est choisi, on choisit le bâtiment.
	itemID, itemName string
	// Depuis la fenêtre d'un bâtiment : le bâtiment est choisi, on choisit l'objet.
	buildingID uuid.UUID
	busy       bool
	err        string
	// shownFrame : la liste était encore ouverte à cette frame ; le Sac
	// en dessous ignore alors le clic ou le Échap qui l'a fermée.
	shownFrame uint64
}

// boostLeft : temps de boost restant d'un bâtiment (0 si aucun).
func boostLeft(b domain.Building) time.Duration {
	if b.BoostUntil == nil || b.BoostPercent <= 0 {
		return 0
	}
	if d := time.Until(*b.BoostUntil); d > 0 {
		return d
	}
	return 0
}

// boostLabel : « +50 % · 23 h 10 », ou "" sans boost actif.
func boostLabel(b domain.Building) string {
	left := boostLeft(b)
	if left <= 0 {
		return ""
	}
	return fmt.Sprintf("+%.0f %% · %s", b.BoostPercent, humanDuration(int(left.Seconds())))
}

// productionBuildings : les bâtiments de l'île qui peuvent être boostés.
func (g *Game) productionBuildings() []domain.Building {
	if g.player == nil || len(g.player.Islands) == 0 {
		return nil
	}
	var out []domain.Building
	for _, b := range g.player.Islands[0].Buildings {
		if productionBuildingTypes[b.Type] && b.Level >= 1 {
			out = append(out, b)
		}
	}
	return out
}

// boostItems : les boosts de production du Sac (le plus court d'abord).
func (g *Game) boostItems() []client.InventoryItem {
	if g.inv.data == nil {
		return nil
	}
	var out []client.InventoryItem
	for _, it := range g.inv.data.Items {
		if it.Category == "production_boost" && it.Qty > 0 {
			out = append(out, it)
		}
	}
	return out
}

func (g *Game) openBoostForItem(it client.InventoryItem) {
	g.boost = boostUI{open: true, itemID: it.ID, itemName: it.Name}
}

func (g *Game) openBoostForBuilding(id uuid.UUID) {
	g.boost = boostUI{open: true, buildingID: id}
	if g.inv.data == nil && !g.inv.busy {
		g.fetchInventory()
	}
}

func (g *Game) applyBoost(itemID string, buildingID uuid.UUID) {
	v := &g.boost
	if v.busy {
		return
	}
	v.busy, v.err = true, ""
	go func() {
		defer func() { v.busy = false }()
		res, err := g.api.UseItemOn(itemID, buildingID.String())
		if err != nil {
			v.err = friendlyError(err)
			return
		}
		g.inv.data = &res.Inventory
		g.inv.lastFetch = time.Now()
		v.open = false
		g.showToast(res.Message)
		g.refreshStatusSoon()
	}()
}

// ---------------------------------------------------------------------------
// Géométrie partagée par l'affichage et les clics

type boostRow struct {
	r, btn   hudRect
	building domain.Building
	item     client.InventoryItem
}

type boostLayout struct {
	win, close hudRect
	rows       []boostRow
	empty      string
}

const boostRowH = 62.0

func (g *Game) boostLayout() boostLayout {
	v := &g.boost
	var rows []boostRow
	empty := ""
	if v.itemID != "" {
		for _, b := range g.productionBuildings() {
			rows = append(rows, boostRow{building: b})
		}
		empty = "Construis d'abord une Scierie, une Carrière, une Mine d'Or ou une Distillerie."
	} else {
		for _, it := range g.boostItems() {
			rows = append(rows, boostRow{item: it})
		}
		empty = "Tu n'as pas de boost de production. Tu en trouveras à la Boutique !"
		if g.inv.data == nil {
			empty = "Ouverture du Sac…"
		}
	}
	n := math.Max(1, float64(len(rows)))
	w := math.Min(480, float64(g.screenWidth)-32)
	h := math.Min(96+n*(boostRowH+8)+40, float64(g.screenHeight)-32)
	L := boostLayout{win: hudRect{float64(g.screenWidth)/2 - w/2, float64(g.screenHeight)/2 - h/2, w, h}, empty: empty}
	L.close = hudRect{L.win.x + w - 46, L.win.y + 11, 32, 32}
	y := L.win.y + 84
	for _, row := range rows {
		row.r = hudRect{L.win.x + 20, y, w - 40, boostRowH}
		row.btn = hudRect{row.r.x + row.r.w - 12 - 110, y + (boostRowH-34)/2, 110, 34}
		L.rows = append(L.rows, row)
		y += boostRowH + 8
	}
	return L
}

// ---------------------------------------------------------------------------
// Affichage

func (g *Game) drawBoostUI(screen *ebiten.Image) {
	v := &g.boost
	if !v.open {
		return
	}
	L := g.boostLayout()
	drawDimBackground(screen, 150)
	title, sub := "Booster un bâtiment", ""
	if v.itemID != "" {
		sub = v.itemName + " : choisis le bâtiment à booster."
	} else {
		if b, ok := g.buildingByID(v.buildingID); ok {
			title = "Booster : " + buildingDisplayName(b.Type)
		}
		sub = "Choisis le boost à utiliser. Il s'ajoute au temps déjà en cours."
	}
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, title)
	drawCloseButton(screen, L.close.x+16, L.close.y+16, 16)
	f := bodyFace(13, false)
	drawText(screen, ellipsize(sub, f, L.win.w-40), f, L.win.x+L.win.w/2, L.win.y+58, themeMuted, alignCenter)

	if len(L.rows) == 0 {
		for i, l := range wrapText(L.empty, bodyFace(14, false), L.win.w-60) {
			drawText(screen, l, bodyFace(14, false), L.win.x+L.win.w/2, L.win.y+100+float64(i)*lineH(18), themeText, alignCenter)
		}
	}
	for _, row := range L.rows {
		r := row.r
		drawCard(screen, r.x, r.y, r.w, r.h, false)
		drawIcon(screen, "boost", r.x+28, r.y+r.h/2, 28, themeGreen)
		tx := r.x + 54
		var name, info string
		infoClr := color.Color(themeMuted)
		if v.itemID != "" {
			b := row.building
			name = fmt.Sprintf("%s  Niv. %d", buildingDisplayName(b.Type), b.Level)
			if lbl := boostLabel(b); lbl != "" {
				info, infoClr = "Déjà boosté : "+lbl, themeGreen
			} else {
				info = "Pas de boost en cours"
			}
		} else {
			name = fmt.Sprintf("%s  x%d", row.item.Name, row.item.Qty)
			info = fmt.Sprintf("+%.0f %% pendant %s", row.item.Percent, humanDuration(row.item.Seconds))
		}
		tw := row.btn.x - tx - 8
		drawText(screen, ellipsize(name, bodyFace(15, true), tw), bodyFace(15, true), tx, r.y+10, themeText, alignLeft)
		drawText(screen, ellipsize(info, bodyFace(12, true), tw), bodyFace(12, true), tx, r.y+34, infoClr, alignLeft)
		kind := btnSuccess
		if v.busy {
			kind = btnDisabled
		}
		drawButton(screen, row.btn.x, row.btn.y, row.btn.w, row.btn.h, "Booster", kind)
	}
	if v.err != "" {
		fe := bodyFace(13, true)
		drawText(screen, ellipsize(v.err, fe, L.win.w-40), fe, L.win.x+L.win.w/2, L.win.y+L.win.h-28, themeOrange, alignCenter)
	}
}

// ---------------------------------------------------------------------------
// Clics

// UpdateBoostUI : clics dans la liste. Renvoie true si l'entrée a été utilisée.
func (g *Game) UpdateBoostUI() bool {
	v := &g.boost
	if !v.open {
		return false
	}
	v.shownFrame = pointer.frame
	if consumeEscape() {
		v.open = false
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return true
	}
	L := g.boostLayout()
	mx, my := cursorPositionF()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		v.open = false
		return true
	}
	for _, row := range L.rows {
		if !row.btn.has(mx, my) {
			continue
		}
		if v.itemID != "" {
			g.applyBoost(v.itemID, row.building.ID)
		} else {
			g.applyBoost(row.item.ID, v.buildingID)
		}
		return true
	}
	return true
}

func (g *Game) buildingByID(id uuid.UUID) (domain.Building, bool) {
	if g.player == nil || len(g.player.Islands) == 0 {
		return domain.Building{}, false
	}
	for _, b := range g.player.Islands[0].Buildings {
		if b.ID == id {
			return b, true
		}
	}
	return domain.Building{}, false
}
