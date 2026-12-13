package game

// =============================================================================
//  MENU ÉVÉNEMENTS  (events_ui.go, 13/12/2026)
// =============================================================================
//
// Bouton rond à droite de la Boutique (remplace l'ancien bouton portrait du
// capitaine de la semaine). La fenêtre a une liste à gauche :
//   - Capitaine de la semaine : 8 objectifs tirés chaque lundi (3 « tous les
//     jours », qui rapportent le plus), une barre n/8 et un gros coffre ;
//   - Capitaine des brumes : le boss du monde (12 h et 20 h), prochaine
//     apparition, PV, attaques restantes, paliers de récompense.
// Données : GET /week-event (le serveur y compte aussi la connexion du jour,
// d'où la lecture en arrière-plan dès la connexion).
// =============================================================================

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

type eventsUI struct {
	playerID  string
	open      bool
	tab       int // 0 capitaine de la semaine, 1 boss
	data      *client.WeekEventResponse
	fetching  bool
	busy      bool
	nextFetch time.Time
	err       string
	errTill   time.Time
	scroll    float64
}

const eventsRefresh = 5 * time.Minute

// updateEvents : lecture en arrière-plan (connexion du jour + pastille).
func (g *Game) updateEvents() {
	e := &g.evt
	if g.player == nil || g.state == StateLogin {
		if e.playerID != "" {
			*e = eventsUI{}
		}
		return
	}
	if id := g.player.ID.String(); e.playerID != id {
		*e = eventsUI{playerID: id}
	}
	if e.fetching || e.busy {
		return
	}
	d := e.data
	due := d == nil || time.Now().After(e.nextFetch) || time.Now().After(d.EndsAt) ||
		(d.Boss.Live == nil && !d.Boss.NextStart.IsZero() && time.Now().After(d.Boss.NextStart)) ||
		(d.Boss.Live != nil && time.Now().After(d.Boss.Live.EndsAt))
	if !due {
		return
	}
	e.fetching = true
	e.nextFetch = time.Now().Add(eventsRefresh)
	go func() {
		defer func() { e.fetching = false }()
		if res, err := g.api.GetWeekEvent(); err == nil {
			e.data = res
		}
	}()
}

func (g *Game) openEvents(tab int) {
	e := &g.evt
	g.closeMainPanels()
	e.open = true
	e.tab = tab
	e.scroll = 0
	e.nextFetch = time.Time{} // relecture fraîche à l'ouverture
}

func (g *Game) claimWeekEvent(objective string, bonus bool) {
	e := &g.evt
	if e.busy {
		return
	}
	e.busy = true
	go func() {
		defer func() { e.busy = false }()
		res, err := g.api.ClaimWeekEvent(objective, bonus)
		if err != nil {
			e.err = friendlyError(err)
			e.errTill = time.Now().Add(4 * time.Second)
			return
		}
		e.data = res
		e.nextFetch = time.Now().Add(eventsRefresh)
		if len(res.Granted) > 0 {
			g.showToast("Reçu : " + grantLinesText(res.Granted))
		}
		g.weekCpt.nextFetch = time.Time{} // fragments à jour dans la bannière
		g.fetchInventory()
	}()
}

// eventsBadge : récompense à prendre, ou boss en mer avec des attaques.
func (g *Game) eventsBadge() bool {
	d := g.evt.data
	if d == nil {
		return false
	}
	return d.Claimable > 0 || g.bossBadge()
}

func (g *Game) bossBadge() bool {
	d := g.evt.data
	if d == nil || d.Boss.Live == nil {
		return false
	}
	l := d.Boss.Live
	return time.Now().Before(l.EndsAt) && l.HP > 0 && l.AttemptsUsed+l.InFlight < l.AttemptsMax
}

// ---------------------------------------------------------------------------
// Géométrie (partagée par le dessin et les clics)

type eventObjRow struct {
	r     hudRect
	claim hudRect // vide si rien à prendre
	idx   int
}

type eventsLayout struct {
	win, close     hudRect
	side           []hudRect
	right          hudRect
	head, view     hudRect // capitaine : en-tête, bouton Voir
	bonusBox, open hudRect
	list           hudRect
	rows           []eventObjRow
	contentH       float64
	sea            hudRect // boss : Aller en mer
}

const eventRowH, eventRowGap = 66.0, 8.0

func (g *Game) eventsLayout() eventsLayout {
	var L eventsLayout
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	w := math.Min(1020, sw-40)
	h := math.Min(620, sh-40)
	x, y := (sw-w)/2, (sh-h)/2
	L.win = hudRect{x, y, w, h}
	L.close = hudRect{x + w - 46, y + 11, 32, 32}
	sideW := math.Min(250, w*0.27)
	top := y + 66
	for i := 0; i < 2; i++ {
		L.side = append(L.side, hudRect{x + 22, top + float64(i)*96, sideW, 86})
	}
	rx := x + 22 + sideW + 18
	L.right = hudRect{rx, top, x + w - 24 - rx, y + h - 34 - top}
	R := L.right
	if g.evt.tab == 0 {
		L.head = hudRect{R.x, R.y, R.w, 64}
		L.view = hudRect{R.x + R.w - 170, R.y + 12, 170, 40}
		L.bonusBox = hudRect{R.x, R.y + 74, R.w, 78}
		L.open = hudRect{R.x + R.w - 14 - 130, L.bonusBox.y + 19, 130, 40}
		L.list = hudRect{R.x, L.bonusBox.y + L.bonusBox.h + 12, R.w, R.y + R.h - (L.bonusBox.y + L.bonusBox.h + 12)}
		if d := g.evt.data; d != nil {
			yy := L.list.y - g.evt.scroll
			for i, o := range d.Objectives {
				row := eventObjRow{r: hudRect{L.list.x, yy, L.list.w - 14, eventRowH}, idx: i}
				if o.Done && !o.Claimed {
					row.claim = hudRect{row.r.x + row.r.w - 14 - 128, yy + (eventRowH-38)/2, 128, 38}
				}
				L.rows = append(L.rows, row)
				yy += eventRowH + eventRowGap
			}
			L.contentH = float64(len(d.Objectives))*(eventRowH+eventRowGap) - eventRowGap
		}
	} else {
		L.sea = hudRect{R.x + R.w - 180, R.y + 4, 180, 42}
	}
	return L
}

// ---------------------------------------------------------------------------
// Clics

func (g *Game) updateEventsUI() {
	e := &g.evt
	if !e.open {
		return
	}
	if g.state != StatePlaying && g.state != StateWorldMap {
		e.open = false
		return
	}
	if g.settingsUI.open {
		return
	}
	defer capturePointer()
	if consumeEscape() {
		e.open = false
		return
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	mx, my := cursorPositionF()
	L := g.eventsLayout()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		e.open = false
		return
	}
	for i, r := range L.side {
		if r.has(mx, my) && e.tab != i {
			e.tab = i
			e.scroll = 0
			return
		}
	}
	d := e.data
	if d == nil {
		return
	}
	if e.tab == 0 {
		if L.view.has(mx, my) && d.Owns {
			e.open = false
			g.openCaptainUpgradeFromBag()
			return
		}
		if L.open.has(mx, my) && d.Bonus.Ready && !d.Bonus.Claimed {
			g.claimWeekEvent("", true)
			return
		}
		if L.list.has(mx, my) {
			for _, row := range L.rows {
				if row.claim.w > 0 && row.claim.has(mx, my) {
					g.claimWeekEvent(d.Objectives[row.idx].ID, false)
					return
				}
			}
		}
		return
	}
	if L.sea.has(mx, my) && g.state == StatePlaying {
		e.open = false
		g.onDockButton("sea")
	}
}

// ---------------------------------------------------------------------------
// Dessin

func (g *Game) drawEventsUI(screen *ebiten.Image) {
	e := &g.evt
	if !e.open {
		return
	}
	L := g.eventsLayout()
	drawDimBackground(screen, 150)
	scrollBlocker(0, 0, float64(g.screenWidth), float64(g.screenHeight))
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Événements")
	drawCloseButton(screen, L.close.x+L.close.w/2, L.close.y+L.close.h/2, L.close.w/2)

	g.drawEventsSide(screen, L)
	d := e.data
	if d == nil {
		drawText(screen, "Chargement…", bodyFace(15, false), L.right.x+L.right.w/2, L.right.y+L.right.h/2-10, themeMuted, alignCenter)
		return
	}
	if e.tab == 0 {
		g.drawWeekEventTab(screen, L, d)
	} else {
		g.drawBossEventTab(screen, L, d)
	}
	if e.err != "" && time.Now().Before(e.errTill) {
		f := bodyFace(13, true)
		drawText(screen, ellipsize(e.err, f, L.right.w), f, L.right.x, L.win.y+L.win.h-30, themeRed, alignLeft)
	}
}

func (g *Game) drawEventsSide(screen *ebiten.Image, L eventsLayout) {
	d := g.evt.data
	for i, r := range L.side {
		drawCard(screen, r.x, r.y, r.w, r.h, g.evt.tab == i)
		cx, cy, cr := r.x+40, r.y+r.h/2, 27.0
		title, sub := "", ""
		subClr := color.Color(themeMuted)
		badge := false
		if i == 0 {
			title = "Capitaine de la semaine"
			vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(cr), color.RGBA{70, 40, 16, 235}, vecAA)
			rc := color.Color(themeGold)
			if d != nil {
				drawRoundPortrait(screen, d.TemplateID, cx, cy, cr-2)
				rc = rarityColor(d.Rarity)
				sub = fmt.Sprintf("%d/%d objectifs", d.DoneCount, len(d.Objectives))
				badge = d.Claimable > 0
			}
			vector.StrokeCircle(screen, float32(cx), float32(cy), float32(cr), 2, rc, vecAA)
		} else {
			title = "Capitaine des brumes"
			vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(cr), color.RGBA{40, 46, 58, 240}, vecAA)
			drawIcon(screen, "sword", cx, cy, cr*1.1, color.RGBA{200, 214, 230, 255})
			vector.StrokeCircle(screen, float32(cx), float32(cy), float32(cr), 2, color.RGBA{150, 170, 200, 255}, vecAA)
			if d != nil {
				if l := d.Boss.Live; l != nil && time.Now().Before(l.EndsAt) && l.HP > 0 {
					sub, subClr = "En mer maintenant !", themeGreen
					badge = g.bossBadge()
				} else {
					sub = "Chaque jour " + d.Boss.TimesLabel
				}
			}
		}
		tx := cx + cr + 14
		tw := r.x + r.w - 10 - tx
		tf := bodyFace(14, true)
		lines := wrapText(title, tf, tw)
		if len(lines) > 2 {
			lines = lines[:2]
		}
		ty := cy - float64(len(lines))*9 - 9
		for _, ln := range lines {
			drawText(screen, ln, tf, tx, ty, themeText, alignLeft)
			ty += 18
		}
		if sub != "" {
			sf := bodyFace(12, false)
			drawText(screen, ellipsize(sub, sf, tw), sf, tx, ty+2, subClr, alignLeft)
		}
		if badge {
			bx, by := r.x+r.w-10, r.y+10
			vector.DrawFilledCircle(screen, float32(bx), float32(by), 9, themeRed, vecAA)
			vector.StrokeCircle(screen, float32(bx), float32(by), 9, 1.5, themeText, vecAA)
			drawText(screen, "!", bodyFace(12, true), bx, by-8, color.White, alignCenter)
		}
	}
}

var weekDayLetters = []string{"L", "M", "M", "J", "V", "S", "D"}

func (g *Game) drawWeekEventTab(screen *ebiten.Image, L eventsLayout, d *client.WeekEventResponse) {
	// En-tête : portrait, nom, rareté, fin de semaine.
	H := L.head
	if !drawPortrait(screen, d.TemplateID, H.x, H.y, H.h, rarityColor(d.Rarity), 1) {
		fillRoundRect(screen, H.x, H.y, H.h, H.h, 8, themePanel)
	}
	nx := H.x + H.h + 14
	nw := L.view.x - 14 - nx
	size := 26.0
	for size > 16 && textWidth(d.Name, titleFace(size)) > nw {
		size -= 2
	}
	drawText(screen, d.Name, titleFace(size), nx, H.y+2, color.RGBA{255, 241, 207, 255}, alignLeft)
	cf := bodyFace(12, true)
	chip := strings.ToUpper(rarityLabel(d.Rarity))
	cw := textWidth(chip, cf) + 18
	fillRoundRect(screen, nx, H.y+38, cw, 22, 11, rarityColor(d.Rarity))
	drawText(screen, chip, cf, nx+cw/2, H.y+41, themeInk, alignCenter)
	lf := bodyFace(13, false)
	drawText(screen, ellipsize("Se termine dans "+formatLeft(time.Until(d.EndsAt)), lf, nw-cw-12), lf, nx+cw+12, H.y+41, themeMuted, alignLeft)
	if d.Owns {
		drawButton(screen, L.view.x, L.view.y, L.view.w, L.view.h, "Voir le capitaine", btnSecondary)
	}

	// Barre n/8 et gros coffre.
	B := L.bonusBox
	drawInset(screen, B.x, B.y, B.w, B.h)
	total := len(d.Objectives)
	hf := bodyFace(15, true)
	drawText(screen, fmt.Sprintf("Objectifs accomplis : %d / %d", d.DoneCount, total), hf, B.x+16, B.y+12, themeGold, alignLeft)
	barX, barY := B.x+16, B.y+44
	barW := L.open.x - 24 - barX - 210
	if barW < 120 {
		barW = L.open.x - 24 - barX
	}
	p := 0.0
	if total > 0 {
		p = float64(d.DoneCount) / float64(total)
	}
	drawEventBar(screen, barX, barY, barW, 14, p, themeGreen)
	for i := 1; i < total; i++ {
		tx := float32(barX + barW*float64(i)/float64(total))
		vector.StrokeLine(screen, tx, float32(barY+2), tx, float32(barY+12), 1.5, color.NRGBA{0, 0, 0, 110}, false)
	}
	// Le coffre et son contenu.
	chestX := barX + barW + 30
	if L.open.x-chestX > 110 {
		glow := d.Bonus.Ready && !d.Bonus.Claimed
		if glow {
			a := 0.25 + 0.2*math.Sin(float64(time.Now().UnixMilli())/300)
			vector.DrawFilledCircle(screen, float32(chestX+14), float32(B.y+B.h/2), 26, withAlpha(themeGold, a), vecAA)
		}
		drawIcon(screen, "chest", chestX+14, B.y+B.h/2, 34, themeGold)
		sf := bodyFace(12, false)
		txt := fmt.Sprintf("%d fragments", d.Bonus.Shards)
		drawText(screen, ellipsize(txt, sf, L.open.x-chestX-44), sf, chestX+38, B.y+B.h/2-20, themeText, alignLeft)
		for _, it := range d.Bonus.Items {
			drawText(screen, ellipsize(fmt.Sprintf("+ %.0f %s", it.Qty, it.Label), sf, L.open.x-chestX-44), sf, chestX+38, B.y+B.h/2-2, themeText, alignLeft)
			break
		}
	}
	switch {
	case d.Bonus.Claimed:
		drawButton(screen, L.open.x, L.open.y, L.open.w, L.open.h, "Pris", btnDisabled)
	case d.Bonus.Ready:
		drawButton(screen, L.open.x, L.open.y, L.open.w, L.open.h, "Ouvrir", btnPrimary)
	default:
		drawButton(screen, L.open.x, L.open.y, L.open.w, L.open.h, fmt.Sprintf("%d / %d", d.DoneCount, total), btnDisabled)
	}

	// Objectifs.
	V := L.list
	scrollRegion(screen, &g.evt.scroll, V.x, V.y, V.w, V.h, L.contentH)
	clip := clipTo(screen, V.x, V.y, V.w, V.h)
	for _, row := range L.rows {
		if row.r.y+row.r.h < V.y || row.r.y > V.y+V.h {
			continue
		}
		g.drawWeekObjective(clip, row, d.Objectives[row.idx], d)
	}
}

func (g *Game) drawWeekObjective(screen *ebiten.Image, row eventObjRow, o client.WeekObjective, d *client.WeekEventResponse) {
	r := row.r
	drawCard(screen, r.x, r.y, r.w, r.h, o.Done && !o.Claimed)
	x := r.x + 16
	right := r.x + r.w - 14 - 128 - 12
	// Récompense à droite (avant le bouton).
	rf := bodyFace(14, true)
	reward := fmt.Sprintf("+%d", o.Shards)
	rw := textWidth(reward, rf)
	px := right - rw - 30
	if drawRoundPortrait(screen, d.TemplateID, px+11, r.y+r.h/2, 11) {
		vector.StrokeCircle(screen, float32(px+11), float32(r.y+r.h/2), 11, 1.5, rarityColor(d.Rarity), vecAA)
	}
	drawText(screen, reward, rf, px+28, r.y+r.h/2-9, themeGold, alignLeft)

	tw := px - 14 - x
	tf := bodyFace(14, true)
	ty := r.y + 10
	if o.Kind == "days" {
		tag := "TOUS LES JOURS"
		gf := bodyFace(10, true)
		gw := textWidth(tag, gf) + 12
		fillRoundRect(screen, x, ty+1, gw, 16, 8, themeGoldDark)
		drawText(screen, tag, gf, x+gw/2, ty+2, themeInk, alignCenter)
		drawText(screen, ellipsize(o.Title, tf, tw-gw-8), tf, x+gw+8, ty, themeText, alignLeft)
	} else {
		drawText(screen, ellipsize(o.Title, tf, tw), tf, x, ty, themeText, alignLeft)
	}
	ly := r.y + 40
	pf := bodyFace(12, false)
	if o.Kind == "days" && len(o.Days) == 7 {
		dx := x + 10
		for i, on := range o.Days {
			fill := color.Color(color.NRGBA{255, 255, 255, 22})
			txt := color.Color(themeMuted)
			if on {
				fill, txt = themeGreen, themeInk
			}
			vector.DrawFilledCircle(screen, float32(dx), float32(ly+6), 10, fill, vecAA)
			if i == d.DayIndex {
				vector.StrokeCircle(screen, float32(dx), float32(ly+6), 10, 1.5, themeGold, vecAA)
			}
			drawText(screen, weekDayLetters[i], bodyFace(10, true), dx, ly, txt, alignCenter)
			dx += 25
		}
		drawText(screen, fmt.Sprintf("%.0f / %.0f jours", math.Min(o.Progress, o.Target), o.Target), pf, dx+6, ly-1, themeMuted, alignLeft)
	} else {
		bw := math.Min(220, tw-90)
		p := 0.0
		if o.Target > 0 {
			p = o.Progress / o.Target
		}
		drawEventBar(screen, x, ly+1, bw, 10, p, themeGreen)
		drawText(screen, fmt.Sprintf("%.0f / %.0f", math.Min(o.Progress, o.Target), o.Target), pf, x+bw+10, ly-2, themeMuted, alignLeft)
	}

	bx := r.x + r.w - 14 - 128
	switch {
	case o.Claimed:
		drawText(screen, "Récupéré", bodyFace(14, true), bx+64, r.y+r.h/2-9, themeGreen, alignCenter)
	case o.Done:
		drawButton(screen, row.claim.x, row.claim.y, row.claim.w, row.claim.h, "Récupérer", btnPrimary)
	default:
		drawText(screen, "En cours", bodyFace(13, false), bx+64, r.y+r.h/2-8, themeMuted, alignCenter)
	}
}

func (g *Game) drawBossEventTab(screen *ebiten.Image, L eventsLayout, d *client.WeekEventResponse) {
	R := L.right
	b := d.Boss
	y := R.y
	headW := R.w
	if g.state == StatePlaying {
		headW = L.sea.x - 14 - R.x
	}
	drawText(screen, ellipsize(b.Name, titleFace(26), headW), titleFace(26), R.x, y, color.RGBA{255, 241, 207, 255}, alignLeft)
	y += 36
	mf := bodyFace(14, false)
	drawText(screen, ellipsize(fmt.Sprintf("Chaque jour à %s · %d min · %d attaques par apparition",
		b.TimesLabel, b.DurationMin, b.Attempts), mf, headW), mf, R.x, y, themeMuted, alignLeft)
	y += 30

	box := hudRect{R.x, y, R.w, 112}
	drawInset(screen, box.x, box.y, box.w, box.h)
	l := b.Live
	hf := bodyFace(16, true)
	if l != nil && time.Now().Before(l.EndsAt) && l.HP > 0 {
		drawText(screen, "En mer maintenant !", hf, box.x+16, box.y+12, themeGreen, alignLeft)
		drawText(screen, "Fin dans "+formatLeft(time.Until(l.EndsAt)), mf, box.x+box.w-16, box.y+13, themeMuted, alignRight)
		p := 0.0
		if l.HPMax > 0 {
			p = l.HP / l.HPMax
		}
		drawEventBar(screen, box.x+16, box.y+42, box.w-32, 16, p, themeRed)
		drawText(screen, fmt.Sprintf("%s / %s PV", qtyShort(l.HP), qtyShort(l.HPMax)), bodyFace(11, true), box.x+box.w/2, box.y+43, color.White, alignCenter)
		left := l.AttemptsMax - l.AttemptsUsed - l.InFlight
		if left < 0 {
			left = 0
		}
		info := fmt.Sprintf("Attaques restantes : %d / %d", left, l.AttemptsMax)
		if l.MyDamage > 0 {
			info += fmt.Sprintf(" · Tes dégâts : %s", qtyShort(l.MyDamage))
			if l.Rank > 0 {
				info += fmt.Sprintf(" (%de sur %d)", l.Rank, l.Players)
			}
		}
		drawText(screen, ellipsize(info, mf, box.w-32), mf, box.x+16, box.y+68, themeText, alignLeft)
		if l.WeakTo != "" {
			drawText(screen, ellipsize(fmt.Sprintf("Équipage %s · faible contre %s", crewLabelFR(l.Crew), crewLabelFR(l.WeakTo)), bodyFace(13, false), box.w-32),
				bodyFace(13, false), box.x+16, box.y+88, themeMuted, alignLeft)
		}
	} else {
		drawText(screen, "Prochaine apparition", hf, box.x+16, box.y+14, themeGold, alignLeft)
		when := "bientôt"
		if b.NextLabel != "" {
			when = fmt.Sprintf("%s (dans %s)", b.NextLabel, formatLeft(time.Until(b.NextStart)))
		}
		drawText(screen, ellipsize(when, titleFace(22), box.w-32), titleFace(22), box.x+16, box.y+40, themeText, alignLeft)
		drawText(screen, ellipsize("Envoie tes flottes dessus dès qu'il apparaît en mer : il ne rend pas les coups.", mf, box.w-32), mf, box.x+16, box.y+80, themeMuted, alignLeft)
	}
	y += box.h + 16

	// Paliers : PV retirés par tous les joueurs ; chacun ayant attaqué reçoit le meilleur palier atteint.
	drawText(screen, "Récompenses (PV retirés par tous les joueurs)", bodyFace(14, true), R.x, y, themeGold, alignLeft)
	y += 26
	done := 0.0
	if l != nil && l.HPMax > 0 {
		done = (1 - l.HP/l.HPMax) * 100
	}
	bottom := R.y + R.h
	n := len(b.Tiers)
	rowH := 56.0
	if n > 0 {
		rowH = math.Max(40, math.Min(60, (bottom-y)/float64(n)-6))
	}
	mx, my := cursorPositionF()
	for _, t := range b.Tiers {
		if y+rowH > bottom+2 {
			break
		}
		reached := float64(t.Pct) <= done
		drawCard(screen, R.x, y, R.w, rowH, reached)
		pf := titleFace(20)
		clr := color.Color(themeGold)
		if reached {
			clr = themeGreen
		}
		drawText(screen, fmt.Sprintf("%d %%", t.Pct), pf, R.x+16, y+rowH/2-13, clr, alignLeft)
		size := rowH - 12
		tx := R.x + 86
		for _, gl := range t.Grants {
			if tx+size > R.x+R.w-8 {
				break
			}
			g.drawRewardTile(screen, gl, tx, y+6, size)
			if (hudRect{tx, y + 6, size, size}).has(mx, my) && !pointer.usingTouch {
				defer g.drawTipBubble(screen, grantTip(gl), hudRect{tx, y + 6, size, size})
			}
			tx += size + 6
		}
		y += rowH + 6
	}
	if g.state == StatePlaying {
		drawButton(screen, L.sea.x, L.sea.y, L.sea.w, L.sea.h, "Aller en mer", btnPrimary)
	}
}

// drawEventBar : barre de progression sur un rail sombre bien visible.
func drawEventBar(screen *ebiten.Image, x, y, w, h, p float64, clr color.Color) {
	fillRoundRect(screen, x-1, y-1, w+2, h+2, (h+2)/2, color.NRGBA{0, 0, 0, 120})
	strokeRoundRect(screen, x-1, y-1, w+2, h+2, (h+2)/2, 1, color.NRGBA{224, 176, 74, 90})
	drawProgressBar(screen, x, y, w, h, p, clr)
}

// crewLabelFR : type d'équipage lisible.
func crewLabelFR(c string) string {
	switch c {
	case "gunner":
		return "canonniers"
	case "archer":
		return "tireurs"
	case "warrior":
		return "abordeurs"
	}
	return c
}

// ---------------------------------------------------------------------------
// Bouton rond (à droite de la Boutique)

func (g *Game) eventsButtonCircle() (cx, cy, r float64) {
	sx, sy, sr := g.shopButtonCircle()
	return sx + 2*sr + 12, sy, sr
}

func (g *Game) eventsButtonVisible() bool { return g.evt.data != nil }

func (g *Game) eventsButtonHit(x, y float64) bool {
	if !g.eventsButtonVisible() {
		return false
	}
	cx, cy, r := g.eventsButtonCircle()
	return math.Hypot(x-cx, y-cy) <= r+2
}

func (g *Game) drawEventsButton(screen *ebiten.Image) {
	if !g.eventsButtonVisible() {
		return
	}
	cx, cy, r := g.eventsButtonCircle()
	mx, my := cursorPositionF()
	hover := g.eventsButtonHit(mx, my)
	badge := g.eventsBadge()
	if badge {
		a := 0.25 + 0.2*math.Sin(float64(time.Now().UnixMilli())/300)
		vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r+7), withAlpha(themeGold, a), vecAA)
	}
	vector.DrawFilledCircle(screen, float32(cx+1), float32(cy+3), float32(r), color.RGBA{0, 0, 0, 70}, vecAA)
	vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r), color.RGBA{70, 40, 16, 235}, vecAA)
	if hover || g.evt.open {
		vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r), themePanelHi, vecAA)
	}
	vector.StrokeCircle(screen, float32(cx), float32(cy), float32(r), 2.5, themeGold, vecAA)
	vector.StrokeCircle(screen, float32(cx), float32(cy), float32(r-4), 1, themeGoldDim, vecAA)
	drawEventFlag(screen, cx, cy-2, r*0.62)
	// Ruban « Événements » sous le bouton.
	rf := bodyFace(9, true)
	label := "ÉVÉNEMENTS"
	rw := textWidth(label, rf) + 10
	fillRoundRect(screen, cx-rw/2, cy+r-10, rw, 15, 7, themeGoldDark)
	drawText(screen, label, rf, cx, cy+r-9, themeInk, alignCenter)
	if badge {
		bx, by := cx+r*0.72, cy-r*0.72
		vector.DrawFilledCircle(screen, float32(bx), float32(by), 9, themeRed, vecAA)
		vector.StrokeCircle(screen, float32(bx), float32(by), 9, 1.5, themeText, vecAA)
		drawText(screen, "!", bodyFace(12, true), bx, by-8, color.White, alignCenter)
	}
	if hover && !pointer.usingTouch {
		label := "Événements"
		if g.evt.data != nil && g.evt.data.Claimable > 0 {
			label = "Événements · récompense à prendre !"
		} else if g.bossBadge() {
			label = "Événements · le boss est en mer !"
		}
		f := bodyFace(12, false)
		tw := textWidth(label, f)
		bx := math.Min(cx-tw/2-8, float64(g.screenWidth)-tw-24)
		fillRoundRect(screen, bx, cy+r+10, tw+16, 22, 8, themePanel)
		drawText(screen, label, f, bx+8, cy+r+13, themeText, alignLeft)
	}
}

// drawEventFlag : drapeau pirate qui flotte (mât + tête de mort stylisée).
func drawEventFlag(screen *ebiten.Image, cx, cy, s float64) {
	px := cx - s*0.75
	vector.StrokeLine(screen, float32(px), float32(cy-s), float32(px), float32(cy+s*1.05), 2.2, themeGold, vecAA)
	vector.DrawFilledCircle(screen, float32(px), float32(cy-s-1.5), 2.4, themeGold, vecAA)
	t := float64(time.Now().UnixMilli()) / 400
	p := &vector.Path{}
	top, bot := cy-s+1, cy+s*0.25
	right := cx + s*0.95
	p.MoveTo(float32(px+1), float32(top))
	for i := 1; i <= 8; i++ {
		fx := px + 1 + (right-px-1)*float64(i)/8
		p.LineTo(float32(fx), float32(top+math.Sin(t+float64(i)*0.8)*s*0.06*float64(i)/8))
	}
	for i := 8; i >= 0; i-- {
		fx := px + 1 + (right-px-1)*float64(i)/8
		p.LineTo(float32(fx), float32(bot+math.Sin(t+float64(i)*0.8)*s*0.06*float64(i)/8))
	}
	p.Close()
	drawPath(screen, p, color.RGBA{30, 22, 18, 255}, 0)
	drawPath(screen, p, themeGold, 1.2)
	// Tête de mort.
	mx, my := (px+right)/2+1, (top+bot)/2
	vector.DrawFilledCircle(screen, float32(mx), float32(my-s*0.05), float32(s*0.2), color.RGBA{240, 230, 205, 255}, vecAA)
	vector.DrawFilledRect(screen, float32(mx-s*0.11), float32(my+s*0.08), float32(s*0.22), float32(s*0.1), color.RGBA{240, 230, 205, 255}, vecAA)
	vector.DrawFilledCircle(screen, float32(mx-s*0.075), float32(my-s*0.06), float32(s*0.055), color.RGBA{30, 22, 18, 255}, vecAA)
	vector.DrawFilledCircle(screen, float32(mx+s*0.075), float32(my-s*0.06), float32(s*0.055), color.RGBA{30, 22, 18, 255}, vecAA)
}
