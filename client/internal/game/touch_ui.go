package game

import (
	"fmt"
	"image/color"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// touch_ui.go : ce qui rend le jeu jouable au doigt.
//   - mise à l'échelle pour les petits écrans (scaledLayout) ;
//   - petits boutons tactiles qui remplacent les touches du clavier
//     (Échap, F1, F11) ;
//   - liste des champs de texte affichés, pour ouvrir le clavier du téléphone
//     quand on touche l'un d'eux (voir softkeyboard_js.go).

const (
	designWidth  = 1280.0
	designHeight = 720.0
)

// layoutScale : taille d'un pixel du jeu en pixels de la page.
var layoutScale = 1.0

// worldZoomBase : zoom de départ de la caméra (île et mer). L'interface est
// agrandie par layoutScale, mais la carte doit garder la même étendue
// visible qu'avant : on compense donc avec le zoom de la caméra.
var worldZoomBase = 1.0

// Taille minimale de l'écran logique : toutes les fenêtres y tiennent.
const (
	minLogicalW = 1000.0
	minLogicalH = 560.0
)

// autoUIScale : taille de l'interface choisie selon l'écran (en points de
// la page, sans le réglage du joueur).
//   - téléphone en paysage (moins de 500 points de haut) : environ +30 % par
//     rapport à l'ancienne échelle, qui réduisait tout à ~55 % ;
//   - tablette, petit portable : un peu plus grand que 1280x720 ;
//   - grand écran de PC : agrandi, mais moins que l'écran (sinon les
//     fenêtres deviendraient énormes en 2K/4K).
func autoUIScale(w, h float64) float64 {
	fit := math.Min(w/designWidth, h/designHeight)
	switch {
	case h <= 500:
		return fit * 1.3
	case h <= 900 && fit < 1.25:
		return fit * 1.1
	case fit > 1:
		return 1 + (fit-1)*0.6
	}
	return fit
}

// clampCamZoom : zoom de la caméra entre 0,5 et 3 fois le zoom de départ.
func clampCamZoom(z float64) float64 {
	return math.Max(0.5*worldZoomBase, math.Min(3*worldZoomBase, z))
}

func scaledLayout(outsideWidth, outsideHeight int) (int, int) {
	if outsideWidth <= 0 || outsideHeight <= 0 {
		return outsideWidth, outsideHeight
	}
	w, h := float64(outsideWidth), float64(outsideHeight)
	k := autoUIScale(w, h) * settings.UIScale
	// Jamais plus petit que l'écran minimal (les fenêtres doivent tenir).
	k = math.Min(k, math.Min(w/minLogicalW, h/minLogicalH))
	if k <= 0 || math.IsNaN(k) {
		k = 1
	}
	// Ancienne échelle (le jeu ne faisait que rétrécir) : la caméra garde
	// la même vue qu'avec elle.
	old := math.Min(1, math.Min(w/designWidth, h/designHeight))
	layoutScale = k
	worldZoomBase = old / k
	return int(math.Ceil(w / k)), int(math.Ceil(h / k))
}

// Update : d'abord le tactile et le clavier du téléphone, puis le jeu.
func (g *Game) Update() error {
	t0 := time.Now()
	g.updatePointer()
	// Une fenêtre ouverte au début de l'image garde le clic pour elle,
	// même si ce clic la ferme : il ne doit pas toucher ce qui est dessous.
	modalAtFrameStart = g.IsModalOpen()
	g.updateSettingsUI() // avant le reste : la fenêtre prend le pointeur
	// « Quitter le jeu » confirmé dans les Réglages (quit.go).
	if g.settingsUI.quitNow {
		g.settingsUI.quitNow = false
		return quitApp()
	}
	applyScrollZones()
	// Le clavier du téléphone avant la fenêtre Profil : elle prend le toucher
	// (capturePointer), et l'appli Android n'ouvrirait plus le clavier en
	// touchant ses champs.
	syncSoftKeyboard(g)
	g.updateProfileUI() // après le défilement (sa grille défile), avant le jeu
	g.updateWeekCaptainUI()
	g.updateEventsUI()
	// Tutoriel : sa bulle prend ses clics, et en phase guidée il bloque ceux
	// qui sortent de la cible (avant que le reste du jeu ne les voie).
	g.updateTutorial()
	// Un clic vu par cette mise à jour reste visible jusqu'au prochain Draw :
	// quand le jeu affiche moins d'images qu'il ne fait de mises à jour, les
	// boutons gérés dans Draw ne le ratent plus.
	// Sauf si la fenêtre des prérequis est ouverte : elle gère ses clics
	// elle-même, et ils ne doivent pas atteindre les boutons en dessous.
	if isMouseJustPressed(ebiten.MouseButtonLeft) && !g.ui.ShowPrereqModal {
		pointer.clickForDraw = true
	}
	err := g.updateGame()
	diag.update += time.Since(t0)
	diag.updates++
	return err
}

// diag : temps passé dans le code du jeu, pour le compteur ?fps.
var diag struct {
	update, draw   time.Duration
	model          time.Duration // dont le capitaine en 3D
	updates, draws int
	since          time.Time
	updMs, drawMs  float64
	modelMs        float64
}

// Draw : le jeu, puis les boutons tactiles par-dessus.
func (g *Game) Draw(screen *ebiten.Image) {
	t0 := time.Now()
	beginTextFieldFrame()
	inDraw = true
	beginScrollZones()
	beginSkinFrame()
	// « Rhum à bord » passe par-dessus tout : les fenêtres en dessous (qui
	// gèrent leurs clics pendant le dessin) ne doivent pas voir le clic.
	rumOpen, rumClick := g.rum.open, pointer.clickForDraw
	if rumOpen {
		pointer.clickForDraw = false
	}
	g.drawGame(screen)
	g.drawProfileUI(screen) // dans les zones de défilement : sa grille défile
	g.drawEventsUI(screen)
	g.drawWeekCaptainUI(screen)
	endScrollZones()
	if rumOpen {
		pointer.clickForDraw = rumClick
	}
	g.drawRumGate(screen)
	g.drawTutorial(screen)
	// Combat animé : par-dessus le jeu et le tutoriel.
	g.drawCombatAnim(screen)
	g.drawTouchButtons(screen)
	g.drawSettingsUI(screen)
	drawBrightness(screen) // en dernier : s'applique à tout l'écran
	inDraw = false
	pointer.clickForDraw = false
	diag.draw += time.Since(t0)
	diag.draws++
	if showFPS() {
		g.drawDiag(screen)
	}
}

func (g *Game) drawDiag(screen *ebiten.Image) {
	if time.Since(diag.since) >= time.Second {
		if diag.updates > 0 {
			diag.updMs = float64(diag.update.Microseconds()) / 1000 / float64(diag.updates)
		}
		if diag.draws > 0 {
			diag.drawMs = float64(diag.draw.Microseconds()) / 1000 / float64(diag.draws)
			diag.modelMs = float64(diag.model.Microseconds()) / 1000 / float64(diag.draws)
		}
		diag.update, diag.draw, diag.model, diag.updates, diag.draws = 0, 0, 0, 0, 0
		diag.since = time.Now()
	}
	son := "son ON"
	if audioMuted() {
		son = "son OFF"
	}
	lines := []string{
		fmt.Sprintf("FPS %.0f  TPS %.0f  jeu %dx%d  %s", ebiten.ActualFPS(), ebiten.ActualTPS(), g.screenWidth, g.screenHeight, son),
		fmt.Sprintf("calcul: update %.1f ms  draw %.1f ms (par image)", diag.updMs, diag.drawMs),
	}
	if diag.modelMs > 0 {
		lines = append(lines, fmt.Sprintf("dont capitaine 3D %.1f ms", diag.modelMs))
	}
	if b := browserDiag(); b != "" {
		lines = append(lines, b)
	}
	maxLen := 0
	for _, l := range lines {
		if len(l) > maxLen {
			maxLen = len(l)
		}
	}
	vector.DrawFilledRect(screen, 8, 300, float32(maxLen*6+12), float32(len(lines)*16+8), color.RGBA{0, 0, 0, 200}, false)
	for i, l := range lines {
		uiPrint(screen, l, 14, 304+i*16)
	}
}

// ---------------------------------------------------------------------------
// Boutons tactiles

type touchButton struct {
	x, y, w, h float64
	icon       string
	label      string
	fullscreen bool // ce bouton passe en plein écran (géré par le navigateur)
	action     func()
}

// touchSeen : un doigt a déjà touché l'écran.
func touchSeen() bool { return pointer.everTouched }

// touchButtons : les petits boutons ronds en haut à droite (plein écran,
// menu dev, et sur téléphone « fermer la fenêtre », qui remplace Échap).
func (g *Game) touchButtons() []touchButton {
	const size, gap = 48.0, 10.0
	x := float64(g.screenWidth) - hudMargin - size
	y := hudMargin + (topBarH-size)/2

	var btns []touchButton
	add := func(icon, label string, fs bool, action func()) {
		btns = append(btns, touchButton{x: x, y: y, w: size, h: size, icon: icon, label: label, fullscreen: fs, action: action})
		x -= size + gap
	}

	if g.state != StateLogin && (g.showDevMenu || g.IsModalOpen()) {
		// Fenêtre ouverte : elle prend toute la place et a sa propre croix,
		// on n'ajoute rien (sinon deux croix côte à côte). Le menu dev, lui,
		// n'a pas de croix : on garde « Fermer » au doigt.
		if touchSeen() && g.showDevMenu {
			add("close", "Fermer", false, func() { g.showDevMenu = false })
		}
		return btns
	}
	add("gear", "Réglages", false, g.toggleSettings)
	if fullscreenAvailable() && !isFullscreenNow() {
		add("fullscreen", "Plein écran", true, func() {
			if !IsWebBuild {
				ebiten.SetFullscreen(true)
			}
		})
	}
	if g.state != StateLogin && g.hasDevMenu() {
		add("code", "Menu dev", false, func() { pressVirtualKey(ebiten.KeyF1) })
	}
	return btns
}

func (b touchButton) contains(x, y float64) bool {
	return x >= b.x && x <= b.x+b.w && y >= b.y && y <= b.y+b.h
}

// consumeTouchButtonTap : un tap (ou un clic) sur un bouton rond déclenche
// son action et n'est pas transmis au reste du jeu.
func (g *Game) consumeTouchButtonTap(x, y int) bool {
	for _, b := range g.touchButtons() {
		if b.contains(float64(x), float64(y)) {
			b.action()
			return true
		}
	}
	return false
}

// touchButtonAt sert au navigateur (plein écran) : quel bouton est sous le doigt ?
func (g *Game) touchButtonAt(x, y float64) (touchButton, bool) {
	for _, b := range g.touchButtons() {
		if b.contains(x, y) {
			return b, true
		}
	}
	return touchButton{}, false
}

func (g *Game) drawTouchButtons(screen *ebiten.Image) {
	mx, my := cursorPosition()
	for _, b := range g.touchButtons() {
		hover := b.contains(float64(mx), float64(my))
		drawRoundButton(screen, b.x+b.w/2, b.y+b.h/2, b.w/2, b.icon, hover)
		if hover && !pointer.usingTouch {
			f := bodyFace(12, false)
			tw := textWidth(b.label, f)
			tx := math.Min(b.x+b.w/2-tw/2, float64(g.screenWidth)-tw-hudMargin-8)
			fillRoundRect(screen, tx-8, b.y+b.h+6, tw+16, 22, 8, themePanel)
			drawText(screen, b.label, f, tx, b.y+b.h+9, themeText, alignLeft)
		}
	}
}

// ---------------------------------------------------------------------------
// Champs de texte

type textField struct {
	id       string
	x, y     float64
	w, h     float64
	value    *string
	focused  bool
	label    string
	password bool
	numeric  bool
	next     string         // champ suivant quand on appuie sur Entrée (ex. pseudo -> mot de passe)
	onChange func(v string) // appelé quand le clavier du téléphone modifie la valeur
}

var (
	textFields     []textField // champs dessinés pendant la frame en cours
	textFieldsDone []textField // champs de la dernière frame complète
)

func beginTextFieldFrame() {
	textFieldsDone = append(textFieldsDone[:0], textFields...)
	textFields = textFields[:0]
}

// registerTextField : à appeler en dessinant un champ de texte.
func registerTextField(f textField) {
	textFields = append(textFields, f)
}

func textFieldAt(x, y float64) (textField, bool) {
	for i := len(textFieldsDone) - 1; i >= 0; i-- {
		f := textFieldsDone[i]
		if x >= f.x && x <= f.x+f.w && y >= f.y && y <= f.y+f.h {
			return f, true
		}
	}
	return textField{}, false
}

func textFieldByID(id string) (textField, bool) {
	for _, f := range textFieldsDone {
		if f.id == id {
			return f, true
		}
	}
	return textField{}, false
}

// vecAA : anticrénelage des formes (rectangles, cadres, cercles).
// Dans le navigateur, Ebiten le fait en redessinant chaque forme dans une
// image 2x plus grande puis en la réduisant : avec ~300 formes par écran,
// ça écroulait les téléphones (7-9 images/s). Sur PC on le garde.
// L'appli Android fait pareil (même technique, même coût sur téléphone).
var vecAA = !IsWebBuild && !isAndroid
