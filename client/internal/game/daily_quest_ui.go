package game

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

// daily_quest_ui.go : onglets « Du jour » et « Semaine » du journal de quêtes.
//   - Du jour : barre des points d'activité avec ses 5 coffres (toucher un
//     coffre prêt le prend ; toucher un autre coffre montre son contenu),
//     puis les quêtes du jour (terminées = points tout de suite) ;
//   - Semaine : 5 quêtes qui se réclament, remises à zéro le lundi.
// Données : GET /daily-quests, chargées avec le journal (quest_ui.go).

func (g *Game) claimDailyQuest(chest int, weekly string) {
	q := &g.quest
	if q.busy {
		return
	}
	q.busy = true
	q.err = ""
	go func() {
		defer func() { q.busy = false }()
		data, err := g.api.ClaimDailyQuest(chest, weekly)
		if err != nil {
			q.err = friendlyError(err)
			return
		}
		q.daily = data
		q.chestFocus = -1
		var parts []string
		for _, l := range data.Granted {
			parts = append(parts, fmt.Sprintf("%.0f x %s", l.Qty, l.Label))
		}
		if len(parts) > 0 {
			q.toast = "Reçu : " + strings.Join(parts, ", ")
			q.toastTill = time.Now().Add(4 * time.Second)
		}
		g.fetchInventory()
		if p, err := g.api.GetStatus(); err == nil {
			g.updateChan <- p
		}
	}()
}

// untilText : « 5 h 12 », « 2 j 4 h ».
func untilText(t time.Time) string {
	secs := int(time.Until(t).Seconds())
	if secs < 60 {
		secs = 60
	}
	return humanDuration(secs)
}

func (g *Game) drawActivityBar(screen *ebiten.Image, L questLayout) {
	d := g.quest.daily
	a := L.activity
	if d == nil || a.w <= 0 {
		return
	}
	drawCard(screen, a.x, a.y, a.w, a.h, false)
	f := bodyFace(13, true)
	drawText(screen, fmt.Sprintf("Points d'activité : %d", d.Points), f, a.x+14, a.y+8, themeGold, alignLeft)
	drawText(screen, "Nouvelles quêtes dans "+untilText(d.ResetsAt), bodyFace(12, false), a.x+a.w-14, a.y+9, themeMuted, alignRight)

	if len(L.chests) == 0 {
		return
	}
	maxP := d.Chests[len(d.Chests)-1].Points
	x0, x1 := a.x+40, a.x+a.w-40
	by := a.y + 58
	fillRoundRect(screen, x0, by, x1-x0, 8, 4, color.NRGBA{0, 0, 0, 120})
	p := float64(d.Points) / float64(maxP)
	if p > 1 {
		p = 1
	}
	drawProgressBar(screen, x0, by, x1-x0, 8, p, themeGold)

	focus := g.quest.chestFocus
	if focus < 0 || focus >= len(d.Chests) {
		focus = len(d.Chests) - 1
		for i, c := range d.Chests {
			if !c.Claimed {
				focus = i
				break
			}
		}
	}
	mx, my := cursorPositionF()
	for i, c := range d.Chests {
		r := L.chests[i]
		if r.has(mx, my) {
			focus = i
		}
		clr := color.Color(themeMuted)
		switch {
		case c.Claimed:
			clr = color.NRGBA{120, 110, 95, 255}
		case c.Ready:
			clr = themeGold
			pulse := 0.5 + 0.5*float64(time.Now().UnixMilli()%1000)/1000
			fillRoundRect(screen, r.x+2, r.y-6, r.w-4, r.h-4, 10, color.NRGBA{224, 176, 74, uint8(40 + 50*pulse)})
		}
		drawIcon(screen, "chest", r.x+r.w/2, r.y+10, 28, clr)
		if c.Claimed {
			drawText(screen, "✓", bodyFace(14, true), r.x+r.w-6, r.y-6, themeGreen, alignCenter)
		}
		drawText(screen, fmt.Sprintf("%d", c.Points), bodyFace(11, true), r.x+r.w/2, by+12, clr, alignCenter)
	}
	// Contenu du coffre visé.
	c := d.Chests[focus]
	var parts []string
	for _, l := range c.Preview {
		parts = append(parts, fmt.Sprintf("%.0f x %s", l.Qty, l.Label))
	}
	state := "à prendre !"
	if c.Claimed {
		state = "pris"
	} else if !c.Ready {
		state = fmt.Sprintf("encore %d points", c.Points-d.Points)
	}
	txt := fmt.Sprintf("Coffre %d (%s) : %s", c.Points, state, strings.Join(parts, ", "))
	bf := bodyFace(11, false)
	drawText(screen, ellipsize(txt, bf, a.w-28), bf, a.x+a.w/2, a.y+a.h-2, themeText, alignCenter)
}

func (g *Game) drawWeeklyHeader(screen *ebiten.Image, L questLayout) {
	d := g.quest.daily
	if d == nil {
		return
	}
	y := L.list.y + 14 - g.quest.scrollY
	drawText(screen, fmt.Sprintf("Cette semaine : %d points d'activité", d.WeekPoints), bodyFace(13, true), L.list.x+20, y, themeGold, alignLeft)
	drawText(screen, "Nouvelle semaine dans "+untilText(d.WeekEndsAt), bodyFace(12, false), L.list.x+L.list.w-20, y+1, themeMuted, alignRight)
}
