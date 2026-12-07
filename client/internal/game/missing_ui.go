package game

import (
	"fmt"
	"image/color"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

// UpdateShipyardMenu handles shipyard logic and modal interactions.
func (g *Game) UpdateShipyardMenu() {
	if !g.ui.ShowShipyard {
		return
	}
	// Delegate to modal update if open
	if shipyardUI.ShowAddShipModal {
		g.UpdateAddShipModalShipyard()
		return
	}
	if isKeyJustPressed(ebiten.KeyEscape) {
		g.ui.ShowShipyard = false
	}
}

// anyWindowOpen : une fenêtre de jeu couvre l'île.
func (g *Game) anyWindowOpen() bool {
	u := &g.ui
	return u.ShowConstruction || u.ShowShipyard || u.ShowTechUI || u.ShowFleetUI ||
		u.ShowCaptainUI || u.ShowSocialUI || u.ShowTavernUI || u.ShowMilitiaUI ||
		u.ShowInfirmaryUI || g.forge.open || u.ShowPrereqModal || u.ShowCrewModal || u.ShowCaptainModal ||
		g.selectedBuilding != nil || (g.techUI != nil && g.techUI.Visible) || g.quest.open || g.inv.open || g.shop.open
}

// buildingDisplayName : nom français d'un type de bâtiment.
func buildingDisplayName(t string) string {
	switch t {
	case "Tavern":
		return "Taverne"
	case "Infirmary":
		return "Infirmerie"
	}
	return t
}

// dashboardJobs : les chronos du panneau « En cours » (constructions,
// recherche, navires, recrutement), avec la place de leur bouton.
func (g *Game) dashboardJobs() (panel hudRect, jobs []timerJob) {
	if g.player == nil || len(g.player.Islands) == 0 {
		return
	}
	island := g.player.Islands[0]
	now := time.Now()

	// progressOf : avancement à partir de la durée totale (en secondes) ;
	// sans durée connue, une estimation grossière comme avant.
	progressOf := func(finish time.Time, total float64, remaining time.Duration) float64 {
		p := 0.0
		if total > 0 {
			start := finish.Add(-time.Duration(total) * time.Second)
			p = now.Sub(start).Seconds() / total
		} else if remaining.Minutes() < 1 {
			p = 0.9
		} else if remaining.Minutes() < 5 {
			p = 0.7
		} else {
			p = 0.3
		}
		return math.Max(0, math.Min(1, p))
	}

	for _, b := range island.Buildings {
		if b.Constructing && !b.FinishTime.IsZero() && b.FinishTime.After(now) {
			rem := b.FinishTime.Sub(now)
			label := fmt.Sprintf("%s niv. %d", buildingDisplayName(b.Type), b.Level+1)
			jobs = append(jobs, timerJob{label: label, remaining: rem,
				progress: progressOf(b.FinishTime, b.ConstructionTotalDuration, rem), kind: "building", id: b.ID.String()})
		}
	}
	if g.player.ResearchingTechID != "" && !g.player.ResearchFinishTime.IsZero() && g.player.ResearchFinishTime.After(now) {
		rem := g.player.ResearchFinishTime.Sub(now)
		p := 0.0
		if g.player.ResearchTotalDurationSeconds > 0 {
			p = progressOf(g.player.ResearchFinishTime, g.player.ResearchTotalDurationSeconds, rem)
		}
		name := g.player.ResearchingTechID
		if g.techUI != nil {
			if t := g.techUI.GetTech(name); t != nil {
				name = t.Name
			}
		}
		jobs = append(jobs, timerJob{label: "Recherche : " + name, remaining: rem, progress: p, kind: "research"})
	}
	for _, s := range island.Ships {
		if s.State == "UnderConstruction" && !s.FinishTime.IsZero() && s.FinishTime.After(now) {
			rem := s.FinishTime.Sub(now)
			jobs = append(jobs, timerJob{label: "Navire : " + s.Type, remaining: rem,
				progress: progressOf(s.FinishTime, s.ConstructionTotalDuration, rem), kind: "ship", id: s.ID.String()})
		}
	}
	if island.MilitiaRecruiting && island.MilitiaRecruitDoneAt != nil && island.MilitiaRecruitDoneAt.After(now) {
		rem := island.MilitiaRecruitDoneAt.Sub(now)
		total := island.MilitiaRecruitWarriors + island.MilitiaRecruitArchers + island.MilitiaRecruitGunners
		// Durée estimée : 5 minutes.
		jobs = append(jobs, timerJob{label: fmt.Sprintf("Recrutement (%d)", total), remaining: rem,
			progress: progressOf(*island.MilitiaRecruitDoneAt, 300, rem), kind: "militia"})
	}
	for _, c := range g.captains {
		if c.InjuredUntil != nil && c.InjuredUntil.After(now) {
			rem := c.InjuredUntil.Sub(now)
			// Pas de début de blessure côté client : barre estimée.
			jobs = append(jobs, timerJob{label: "Soin : " + c.Name, remaining: rem,
				progress: progressOf(*c.InjuredUntil, 0, rem), kind: "heal", id: c.ID.String()})
		}
	}
	if len(jobs) == 0 {
		return
	}

	const w, rowH = 270.0, 50.0
	panel = hudRect{hudMargin, g.questTrackerBottom(), w, 40 + float64(len(jobs))*rowH}
	ry := panel.y + 36
	for i := range jobs {
		j := &jobs[i]
		j.action, j.free = g.timerAction(j.kind, j.remaining)
		if j.action != "" {
			j.btn = hudRect{panel.x + w - 12 - 82, ry + 19, 82, 24}
		}
		ry += rowH
	}
	return
}

// DrawDashboard : le panneau « En cours », à gauche sous l'encart des quêtes.
// Chaque chrono a son bouton « Accélérer » (accélérateurs du Sac) ou
// « Gratuit » (moins de 5 minutes restantes).
func (g *Game) DrawDashboard(screen *ebiten.Image) {
	panel, jobs := g.dashboardJobs()
	if len(jobs) == 0 {
		return
	}
	x, w := panel.x, panel.w
	drawThemePanel(screen, x, panel.y, w, panel.h, 14)
	drawText(screen, "En cours", titleFace(20), x+12, panel.y+6, themeGold, alignLeft)
	fLabel, fTime := bodyFace(13, false), bodyFace(13, true)
	ry := panel.y + 36
	for _, j := range jobs {
		t := formatDuration(int(j.remaining.Seconds()))
		tw := textWidth(t, fTime)
		drawText(screen, ellipsize(j.label, fLabel, w-24-tw-8), fLabel, x+12, ry, themeText, alignLeft)
		drawText(screen, t, fTime, x+w-12, ry, themeText, alignRight)
		bx, bw := x+12, w-24
		if j.action != "" {
			bw = j.btn.x - 8 - bx
		}
		by := ry + 27
		fillRoundRect(screen, bx, by, bw, 6, 3, color.NRGBA{255, 255, 255, 30})
		if j.progress > 0 {
			fillRoundRect(screen, bx, by, math.Max(6, bw*j.progress), 6, 3, themeGold)
		}
		if j.action != "" {
			kind := btnSecondary
			if j.free {
				kind = btnSuccess
			}
			if g.inv.busy || g.IsModalOpen() {
				kind = btnDisabled
			}
			drawButton(screen, j.btn.x, j.btn.y, j.btn.w, j.btn.h, j.action, kind)
			if kind != btnDisabled {
				if j.free {
					tutMark("timer.free", j.btn)
				} else {
					tutMark("timer.speedup", j.btn)
				}
			}
		}
		ry += 50
	}
}

// dashboardButtonAt : le bouton d'un chrono sous le point (x, y).
func (g *Game) dashboardButtonAt(x, y float64) (timerJob, bool) {
	if g.state != StatePlaying {
		return timerJob{}, false
	}
	_, jobs := g.dashboardJobs()
	for _, j := range jobs {
		if j.action != "" && j.btn.has(x, y) {
			return j, true
		}
	}
	return timerJob{}, false
}

// UpdateDashboard : clics sur « Accélérer » / « Gratuit ».
func (g *Game) UpdateDashboard() {
	if g.IsModalOpen() || g.inv.busy || !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	if j, ok := g.dashboardButtonAt(cursorPositionF()); ok {
		g.speedupTimer(j.kind, j.id, j.free)
	}
}

// DrawDevMenu renders the developer diagnostics menu.
func (g *Game) DrawDevMenu(screen *ebiten.Image) {
	if !g.showDevMenu {
		return
	}
	w := 400.0
	h := 300.0
	uiFillRect(screen, 10, 100, float32(w), float32(h), color.RGBA{0, 0, 80, 200}, vecAA)
	uiPrint(screen, "--- DEV MENU ---", 20, 110)
	uiPrint(screen, "FPS: "+fmt.Sprintf("%.1f", ebiten.ActualFPS()), 20, 130)
	uiPrint(screen, "TPS: "+fmt.Sprintf("%.1f", ebiten.ActualTPS()), 20, 145)
	uiPrint(screen, "State: "+fmt.Sprintf("%d", g.state), 20, 160)
}

// DrawBuildingTooltips renders tooltips when hovering over buildings.
func (g *Game) DrawBuildingTooltips(screen *ebiten.Image) {
	if g.player == nil || len(g.player.Islands) == 0 || g.anyWindowOpen() {
		return
	}

	mx, my := cursorPosition()

	// Bâtiment sous la souris (le plus en avant d'abord)
	b, ok := g.buildingAt(float64(mx), float64(my))
	if !ok {
		return
	}
	tooltipLines := []string{
		buildingDisplayName(b.Type),
		fmt.Sprintf("Niveau %d", b.Level),
	}
	if b.Constructing {
		tooltipLines = append(tooltipLines, "En construction...")
	}
	drawTooltip(screen, mx+15, my+15, tooltipLines)
}
