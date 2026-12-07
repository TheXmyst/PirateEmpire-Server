package game

// Boss de l'événement quotidien (« Capitaine des brumes »).
//
// Le serveur l'ajoute à /pve/targets (is_boss + boss) : il est dessiné en
// mer comme une cible PvE (man-o'-war), avec son nom en rouge, une étoile
// rouge sous lui et sa barre de PV commune. On clique dessus pour envoyer la
// flotte active : elle navigue jusqu'à lui et l'attaque à l'arrivée. Le
// rapport (dégâts infligés) s'ouvre dans « Résultat du combat ».

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

var (
	bossRed     = color.NRGBA{226, 62, 52, 255}
	bossRedDark = color.NRGBA{120, 22, 18, 255}
	bossTitle   = color.NRGBA{255, 96, 84, 255}
)

// crewFR : nom d'un type d'équipage (au pluriel).
func crewFR(crew string) string {
	switch crew {
	case "warrior":
		return "guerriers"
	case "gunner":
		return "canonniers"
	case "archer":
		return "archers"
	}
	return ""
}

// fmtThousands : 123456 -> « 123 456 ».
func fmtThousands(v float64) string {
	s := fmt.Sprintf("%d", int64(math.Round(math.Abs(v))))
	var b strings.Builder
	if v < 0 {
		b.WriteByte('-')
	}
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// bossTimeLeft : « 42 min » / « 1 h 05 » / « 30 s ».
func bossTimeLeft(end time.Time) string {
	d := time.Until(end)
	if d < 0 {
		d = 0
	}
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%d h %02d", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%d min", int(math.Ceil(d.Minutes())))
	default:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
}

// currentBoss : copie du boss en mer (nil = pas d'événement).
func (g *Game) currentBoss() *domain.PveTarget {
	g.ui.PveTargetsMutex.RLock()
	defer g.ui.PveTargetsMutex.RUnlock()
	for i := range g.ui.PveTargets {
		if t := g.ui.PveTargets[i]; t.IsBoss && t.Boss != nil {
			return &t
		}
	}
	return nil
}

// bossLabel : l'étiquette du boss en mer (nom rouge, PV, étoile rouge
// dessous, barre de PV au-dessus). zk = zoom écran (pour placer l'étoile
// sous la coque), shipDY = distance étiquette -> coque en pixels.
func (g *Game) bossLabel(target domain.PveTarget, lx, ly, shipDY float64, hover bool) seaLabel {
	info := target.Boss
	l := seaLabel{x: lx, y: ly, title: target.Name, titleColor: bossTitle, accent: bossRed}
	if info != nil {
		l.sub = fmt.Sprintf("Boss · %s / %s PV · %s", fmtThousands(info.HP), fmtThousands(info.HPMax), bossTimeLeft(info.EndsAt))
	}
	l.extra = func(dst *ebiten.Image, cx, top float64) {
		w, h := seaPlaqueSize(l)
		if info != nil {
			drawBossHPBar(dst, cx-w/2, top-h-12, w, 7, info)
		}
		drawBossStar(dst, cx, top+shipDY)
		if hover && info != nil {
			g.bossHoverLine(dst, info, cx, top+6)
		}
	}
	return l
}

// drawBossHPBar : barre de PV commune, avec un cran par palier.
func drawBossHPBar(dst *ebiten.Image, x, y, w, h float64, info *domain.BossInfo) {
	ratio := 0.0
	if info.HPMax > 0 {
		ratio = math.Max(0, math.Min(1, info.HP/info.HPMax))
	}
	fillRoundRect(dst, x-1, y-1, w+2, h+2, 3, color.NRGBA{0, 0, 0, 170})
	fillRoundRect(dst, x, y, w, h, 2.5, bossRedDark)
	if ratio > 0 {
		fillRoundRect(dst, x, y, math.Max(h, w*ratio), h, 2.5, bossRed)
	}
	for _, p := range info.Tiers {
		if p <= 0 || p >= 100 {
			continue
		}
		tx := x + w*(1-float64(p)/100)
		vector.StrokeLine(dst, float32(tx), float32(y-1), float32(tx), float32(y+h+1), 1.4, themeGold, vecAA)
	}
	strokeRoundRect(dst, x, y, w, h, 2.5, 1, color.NRGBA{224, 176, 74, 200})
}

// drawBossStar : grande étoile rouge (sous le navire du boss), qui pulse.
func drawBossStar(dst *ebiten.Image, cx, cy float64) {
	t := float64(time.Now().UnixMilli()%2000) / 2000
	pulse := 0.5 + 0.5*math.Sin(t*2*math.Pi)
	r := 11.0
	vector.DrawFilledCircle(dst, float32(cx), float32(cy), float32(r*1.7), color.NRGBA{226, 62, 52, uint8(40 + 50*pulse)}, vecAA)
	drawPath(dst, starPath(float32(cx), float32(cy+1.5), float32(r)), color.NRGBA{0, 0, 0, 120}, 0)
	drawPath(dst, starPath(float32(cx), float32(cy), float32(r)), bossRed, 0)
	drawPath(dst, starPath(float32(cx), float32(cy), float32(r)), color.NRGBA{255, 205, 120, 230}, 1.2)
}

// bossHoverLine : au survol, mes attaques et le point faible du jour.
func (g *Game) bossHoverLine(dst *ebiten.Image, info *domain.BossInfo, cx, y float64) {
	line := fmt.Sprintf("Tes attaques : %d/%d", info.AttemptsUsed, info.AttemptsMax)
	if info.InFlight > 0 {
		line += fmt.Sprintf(" (%d en route)", info.InFlight)
	}
	if w := crewFR(info.WeakTo); w != "" {
		line += " · Point faible : " + w
	}
	f := bodyFace(12, false)
	tw := textWidth(line, f) + 20
	fillRoundRect(dst, cx-tw/2, y, tw, 22, 6, color.NRGBA{30, 18, 10, 230})
	strokeRoundRect(dst, cx-tw/2, y, tw, 22, 6, 1, bossRed)
	drawText(dst, line, f, cx, y+4, themeText, alignCenter)
}

// ---------------------------------------------------------------------------
// Bandeau en haut de la mer (clic = la caméra va au boss)
// ---------------------------------------------------------------------------

func (g *Game) bossBannerRect() hudRect {
	w := math.Min(440, float64(g.screenWidth)-32)
	return hudRect{(float64(g.screenWidth) - w) / 2, 80, w, 44}
}

// drawBossBanner : nom, temps restant, barre de PV et mes attaques.
func (g *Game) drawBossBanner(dst *ebiten.Image) {
	b := g.currentBoss()
	if b == nil || g.IsModalOpen() {
		return
	}
	info := b.Boss
	r := g.bossBannerRect()
	fillRoundRect(dst, r.x+2, r.y+3, r.w, r.h, 8, color.NRGBA{0, 0, 0, 90})
	fillRoundRect(dst, r.x, r.y, r.w, r.h, 8, color.NRGBA{59, 39, 22, 240})
	strokeRoundRect(dst, r.x, r.y, r.w, r.h, 8, 1.5, bossRed)
	drawBossStar(dst, r.x+22, r.y+r.h/2)
	tf := bodyFace(13, true)
	drawText(dst, b.Name, tf, r.x+42, r.y+5, bossTitle, alignLeft)
	right := fmt.Sprintf("Attaques %d/%d · %s", info.AttemptsUsed, info.AttemptsMax, bossTimeLeft(info.EndsAt))
	drawText(dst, right, bodyFace(12, false), r.x+r.w-12, r.y+6, themeMuted, alignRight)
	drawBossHPBar(dst, r.x+42, r.y+27, r.w-54, 9, info)
}

// bossBannerClick : un clic sur le bandeau centre la caméra sur le boss.
func (g *Game) bossBannerClick(mx, my float64) bool {
	b := g.currentBoss()
	if b == nil {
		return false
	}
	r := g.bossBannerRect()
	if mx < r.x || mx > r.x+r.w || my < r.y || my > r.y+r.h {
		return false
	}
	g.camX, g.camY = b.RealX, b.RealY
	return true
}

// ---------------------------------------------------------------------------
// Fenêtre « Attaquer le boss »
// ---------------------------------------------------------------------------

type bossEstEntry struct {
	dmg     float64
	err     string
	at      time.Time
	loading bool
}

var (
	bossEstMu    sync.Mutex
	bossEstCache = map[string]*bossEstEntry{}
)

// bossEstimate : dégâts attendus de la flotte (cache 30 s).
func (g *Game) bossEstimate(fleetID string, fresh bool) *bossEstEntry {
	if fleetID == "" || g.api == nil {
		return nil
	}
	bossEstMu.Lock()
	defer bossEstMu.Unlock()
	e := bossEstCache[fleetID]
	if e != nil && (e.loading || (!fresh && time.Since(e.at) < 30*time.Second)) {
		return e
	}
	if e == nil {
		e = &bossEstEntry{}
		bossEstCache[fleetID] = e
	}
	e.loading = true
	go func() {
		d, _, err := g.api.BossEstimate(fleetID)
		bossEstMu.Lock()
		defer bossEstMu.Unlock()
		e.loading, e.at, e.dmg, e.err = false, time.Now(), d, ""
		if err != nil {
			e.err = friendlyError(err)
		}
	}()
	return e
}

// DrawBossConfirmModal : avant d'envoyer la flotte vers le boss.
func (g *Game) DrawBossConfirmModal(screen *ebiten.Image) {
	panelW, panelH := 480.0, 430.0
	panelX, panelY := g.seaWindow(screen, panelW, panelH, "Attaquer le boss")
	b := g.currentBoss()

	drawLabel(screen, g.ui.PveConfirmTargetName, panelX+24, panelY+66, 18, true, bossTitle)
	y := panelY + 96
	if b != nil {
		info := b.Boss
		drawBossHPBar(screen, panelX+24, y, panelW-48, 12, info)
		y += 20
		drawLabel(screen, fmt.Sprintf("%s / %s PV · encore %s", fmtThousands(info.HP), fmtThousands(info.HPMax), bossTimeLeft(info.EndsAt)), panelX+24, y, 13, false, themeMuted)
		y += 26
		att := fmt.Sprintf("Tes attaques aujourd'hui : %d/%d", info.AttemptsUsed, info.AttemptsMax)
		if info.InFlight > 0 {
			att += fmt.Sprintf(" (%d flotte(s) en route)", info.InFlight)
		}
		drawLabel(screen, att, panelX+24, y, 14, true, themeText)
		y += 24
		if w := crewFR(info.WeakTo); w != "" {
			drawLabel(screen, "Point faible du jour : les "+w+" (+15 % de dégâts)", panelX+24, y, 13, false, themeGold)
			y += 22
		}
		if info.MyDamage > 0 {
			drawLabel(screen, fmt.Sprintf("Tes dégâts du jour : %s (%de sur %d)", fmtThousands(info.MyDamage), info.Rank, info.Players), panelX+24, y, 13, false, themeMuted)
			y += 22
		}
	}
	est := "Dégâts attendus : calcul…"
	if e := g.bossEstimate(g.ui.PveConfirmFleetID, false); e != nil && !e.loading {
		if e.err != "" {
			est = e.err
		} else {
			est = "Dégâts attendus par attaque : environ " + fmtThousands(e.dmg)
		}
	}
	drawLabel(screen, est, panelX+24, y+4, 14, true, themeGreen)
	y += 32
	seaWrap(screen, fmt.Sprintf("Ta flotte « %s » va naviguer jusqu'au boss et l'attaquer à l'arrivée. Il ne rend pas les coups : aucun risque pour tes navires. Une attaque compte au contact.", g.ui.PveConfirmFleetName), panelX+24, y, panelW-48, 13, themeText)

	btnW, btnH := 140.0, 42.0
	cancelX, cancelY := panelX+40, panelY+panelH-62
	confirmX, confirmY := panelX+panelW-40-btnW, cancelY
	drawButton(screen, cancelX, cancelY, btnW, btnH, "Annuler", btnSecondary)
	drawButton(screen, confirmX, confirmY, btnW, btnH, "Attaquer", btnDanger)

	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	if isHovered(cancelX, cancelY, btnW, btnH) {
		g.ui.ShowPveConfirmModal = false
		g.ui.PveConfirmBoss = false
		return
	}
	if isHovered(confirmX, confirmY, btnW, btnH) {
		g.confirmPveChase()
		g.ui.ShowPveConfirmModal = false
		g.ui.PveConfirmBoss = false
	}
}

// ---------------------------------------------------------------------------
// Rapport d'attaque (dans la fenêtre « Résultat du combat »)
// ---------------------------------------------------------------------------

// drawBossReport : dégâts de l'attaque, barre de PV, total du jour, et le
// duel contre le capitaine du boss (07/12/2026) s'il y en a eu un.
func (g *Game) drawBossReport(screen *ebiten.Image, rep *domain.BossReport, duel *domain.DuelReport, x, y, w float64) {
	title := "Attaque réussie !"
	clr := color.Color(themeGold)
	if rep.Killed {
		title, clr = "Le boss est tombé !", themeGreen
	}
	drawText(screen, title, titleFace(30), x, y-6, clr, alignLeft)
	y += 50
	drawText(screen, fmtThousands(rep.Damage)+" dégâts infligés", bodyFace(22, true), x, y, bossTitle, alignLeft)
	y += 40
	info := &domain.BossInfo{HP: rep.HP, HPMax: rep.HPMax, Tiers: []int{25, 50, 75, 100}}
	drawBossHPBar(screen, x, y, w, 14, info)
	y += 24
	pct := 0.0
	if rep.HPMax > 0 {
		pct = (1 - rep.HP/rep.HPMax) * 100
	}
	drawLabel(screen, fmt.Sprintf("PV restants : %s / %s (%.0f %% retirés)", fmtThousands(rep.HP), fmtThousands(rep.HPMax), math.Floor(pct)), x, y, 14, false, themeText)
	y += 30
	drawLabel(screen, fmt.Sprintf("Tes attaques : %d/%d · tes dégâts du jour : %s", rep.AttemptsUsed, rep.AttemptsMax, fmtThousands(rep.MyDamage)), x, y, 14, false, themeText)
	y += 26
	if wk := crewFR(rep.WeakTo); wk != "" {
		drawLabel(screen, "Point faible du jour : les "+wk+".", x, y, 13, false, themeGold)
		y += 26
	}
	if duel != nil {
		drawLabel(screen, "Duel des capitaines", x, y, 14, true, themeGold)
		y += 22
		for i, l := range duelReportLines(duel) {
			if i == 0 && duel.DamageBonusB > 0 {
				// le boss ne tire pas : perdre le duel ne lui donne rien
				if k := strings.Index(l, " : +"); k > 0 {
					l = l[:k] + " : sans effet, le boss ne rend pas les coups."
				}
			}
			drawLabel(screen, l, x+10, y, 13, false, themeText)
			y += 20
		}
		y += 8
	}
	msg := "Aucun dégât subi : le boss ne rend pas les coups. Ta flotte rentre au port."
	if rep.Killed {
		msg = "Bravo ! Les récompenses et le classement arrivent dans ta messagerie."
	} else if rep.AttemptsUsed < rep.AttemptsMax {
		msg += fmt.Sprintf(" Il te reste %d attaque(s).", rep.AttemptsMax-rep.AttemptsUsed)
	}
	seaWrap(screen, msg, x, y+6, w, 14, themeMuted)
}
