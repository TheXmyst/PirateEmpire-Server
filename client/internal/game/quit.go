package game

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// quit.go : le bouton « Quitter le jeu » de la fenêtre Réglages et sa petite
// fenêtre de confirmation. Il n'existe que là où un jeu peut se fermer
// lui-même : le .exe PC et l'appli Android (quit_*.go). Dans le navigateur
// (/play), une page n'a pas le droit de fermer son onglet : bouton caché.

type quitLayout struct {
	x, y, w, h float64
	yes, no    uiBox
}

func (g *Game) quitConfirmLayout() quitLayout {
	const w, h = 440.0, 210.0
	L := quitLayout{w: w, h: h}
	L.x = math.Round(float64(g.screenWidth)/2 - w/2)
	L.y = math.Round(float64(g.screenHeight)/2 - h/2)
	L.no = uiBox{L.x + 30, L.y + h - 66, 170, 44}
	L.yes = uiBox{L.x + w - 30 - 170, L.y + h - 66, 170, 44}
	return L
}

// updateQuitConfirm : Oui ferme le jeu (au début de la prochaine mise à jour,
// voir Game.Update), Annuler / Échap / clic à côté revient aux Réglages.
func (g *Game) updateQuitConfirm() {
	s := &g.settingsUI
	if consumeEscape() {
		s.confirmQuit = false
		return
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	L := g.quitConfirmLayout()
	mx, my := cursorPositionF()
	switch {
	case L.yes.has(mx, my):
		saveSettings() // la progression, elle, est déjà sur le serveur
		s.confirmQuit = false
		s.quitNow = true
	case L.no.has(mx, my), !(uiBox{L.x, L.y, L.w, L.h}).has(mx, my):
		s.confirmQuit = false
	}
}

func (g *Game) drawQuitConfirm(screen *ebiten.Image) {
	L := g.quitConfirmLayout()
	drawDimBackground(screen, 120)
	drawWindowFrame(screen, L.x, L.y, L.w, L.h, "Quitter SeaDogs ?")
	f := bodyFace(15, false)
	drawText(screen, "Ta progression est gardée sur le serveur.", f,
		L.x+L.w/2, L.y+86-15*0.62, themeText, alignCenter)
	drawButton(screen, L.no.x, L.no.y, L.no.w, L.no.h, "Annuler", btnSecondary)
	drawButton(screen, L.yes.x, L.yes.y, L.yes.w, L.yes.h, "Quitter", btnDanger)
}
