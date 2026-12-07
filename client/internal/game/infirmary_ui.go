package game

import (
	"image"
	"math"
	"sort"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

// Infirmerie : liste des capitaines blessés, chacun avec son chrono de
// guérison et un bouton « Soigner » (accélérateurs Soin du Sac, puis
// universels) ou « Gratuit » (moins de 5 minutes restantes).

type infirmaryRow struct {
	id, name, rarity string
	stars, maxStars  int
	remaining        time.Duration
	r, btn           hudRect
	action           string // "Soigner", "Gratuit" ou ""
	free             bool
}

type infirmaryLayout struct {
	win, close, list hudRect
	rows             []infirmaryRow
	contentH         float64
}

const infirmaryRowH, infirmaryRowGap = 66.0, 10.0

const infirmaryIntro = "Les capitaines blessés au combat se reposent ici. Les accélérateurs de soin (et les universels) les remettent sur pied plus vite."

func (g *Game) infirmaryLayout() infirmaryLayout {
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	w, h := math.Min(560, sw-40), math.Min(520, sh-40)
	L := infirmaryLayout{win: hudRect{(sw - w) / 2, (sh - h) / 2, w, h}}
	L.close = hudRect{L.win.x + w - 46, L.win.y + 11, 32, 32}
	L.list = hudRect{L.win.x, L.win.y + 100, w, h - 120}

	now := time.Now()
	for _, c := range g.captains {
		if c.InjuredUntil == nil || !c.InjuredUntil.After(now) {
			continue
		}
		L.rows = append(L.rows, infirmaryRow{id: c.ID.String(), name: c.Name, rarity: c.Rarity,
			stars: c.Stars, maxStars: captainMaxStars(c.Rarity), remaining: c.InjuredUntil.Sub(now)})
	}
	// Les plus proches de la guérison en premier (ordre stable d'une image à l'autre).
	sort.SliceStable(L.rows, func(i, j int) bool {
		if L.rows[i].remaining/time.Second != L.rows[j].remaining/time.Second {
			return L.rows[i].remaining < L.rows[j].remaining
		}
		return L.rows[i].id < L.rows[j].id
	})
	cy := L.list.y - g.ui.InfirmaryScrollY
	ix, iw := L.win.x+20, w-40
	for i := range L.rows {
		row := &L.rows[i]
		row.r = hudRect{ix, cy, iw, infirmaryRowH}
		row.action, row.free = g.timerAction("heal", row.remaining)
		if row.action == "Accélérer" {
			row.action = "Soigner"
		}
		if row.action != "" {
			row.btn = hudRect{ix + iw - 12 - 100, cy + (infirmaryRowH-32)/2, 100, 32}
		}
		cy += infirmaryRowH + infirmaryRowGap
	}
	L.contentH = float64(len(L.rows)) * (infirmaryRowH + infirmaryRowGap)
	return L
}

// DrawInfirmaryUI dessine la fenêtre de l'Infirmerie.
func (g *Game) DrawInfirmaryUI(screen *ebiten.Image) {
	if !g.ui.ShowInfirmaryUI {
		return
	}
	L := g.infirmaryLayout()
	win := L.win
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, win.x, win.y, win.w, win.h, "Infirmerie")
	drawCloseButton(screen, L.close.x+16, L.close.y+16, 16)
	for i, l := range wrapText(infirmaryIntro, bodyFace(13, false), win.w-44) {
		if i == 2 {
			break
		}
		drawText(screen, l, bodyFace(13, false), win.x+22, win.y+56+float64(i)*lineH(17), themeMuted, alignLeft)
	}

	if len(L.rows) == 0 {
		drawInset(screen, win.x+20, L.list.y, win.w-40, 90)
		drawText(screen, "Aucun capitaine blessé.", bodyFace(15, true), win.x+win.w/2, L.list.y+26, themeText, alignCenter)
		drawText(screen, "Tout l'équipage est d'attaque !", bodyFace(13, false), win.x+win.w/2, L.list.y+50, themeMuted, alignCenter)
		return
	}

	scrollRegion(screen, &g.ui.InfirmaryScrollY, L.list.x, L.list.y, L.list.w, L.list.h, L.contentH)
	view := screen.SubImage(image.Rect(int(L.list.x), int(L.list.y), int(L.list.x+L.list.w), int(L.list.y+L.list.h))).(*ebiten.Image)
	for _, row := range L.rows {
		r := row.r
		if r.y+r.h < L.list.y || r.y > L.list.y+L.list.h {
			continue
		}
		drawCard(view, r.x, r.y, r.w, r.h, false)
		fillRoundRect(view, r.x+14, r.y+r.h/2-5, 10, 10, 5, rarityColor(row.rarity))
		right := r.x + r.w - 16
		if row.action != "" {
			right = row.btn.x - 12
		}
		nameW := right - (r.x + 32) - 90
		drawText(view, ellipsize(row.name, titleFace(20), nameW), titleFace(20), r.x+32, r.y+8, themeGold, alignLeft)
		drawText(view, rarityLabel(row.rarity), bodyFace(12, false), r.x+32, r.y+38, themeMuted, alignLeft)
		drawStars(view, r.x+32+textWidth(rarityLabel(row.rarity), bodyFace(12, false))+10, r.y+46, row.stars, row.maxStars, 5, false)
		drawText(view, "Soigné dans", bodyFace(12, false), right, r.y+12, themeMuted, alignRight)
		drawText(view, formatDuration(int(row.remaining.Seconds())), bodyFace(17, true), right, r.y+30, themeOrange, alignRight)
		if row.action != "" {
			kind := btnPrimary
			if row.free {
				kind = btnSuccess
			}
			if g.inv.busy {
				kind = btnDisabled
			}
			drawButton(view, row.btn.x, row.btn.y, row.btn.w, row.btn.h, row.action, kind)
		}
	}
}

// openInfirmaryUI ouvre l'Infirmerie (et charge le Sac pour savoir quels
// accélérateurs de soin le joueur possède).
func (g *Game) openInfirmaryUI() {
	g.ui.ShowInfirmaryUI = true
	g.ui.InfirmaryScrollY = 0
	if !g.inv.busy && (g.inv.data == nil || time.Since(g.inv.lastFetch) > 10*time.Second) {
		g.fetchInventory()
	}
}

// UpdateInfirmaryUI : clics dans l'Infirmerie. Renvoie true si l'entrée a été utilisée.
func (g *Game) UpdateInfirmaryUI() bool {
	if !g.ui.ShowInfirmaryUI {
		return false
	}
	if isKeyJustPressed(ebiten.KeyEscape) {
		g.ui.ShowInfirmaryUI = false
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return true
	}
	L := g.infirmaryLayout()
	mx, my := cursorPositionF()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		g.ui.ShowInfirmaryUI = false
		return true
	}
	if !L.list.has(mx, my) || g.inv.busy {
		return true
	}
	for _, row := range L.rows {
		if row.action != "" && row.btn.has(mx, my) {
			g.speedupTimer("heal", row.id, row.free)
			return true
		}
	}
	return true
}
