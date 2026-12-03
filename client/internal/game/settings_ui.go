package game

import (
	"fmt"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// settings_ui.go : la fenêtre Réglages, ouverte par la roue crantée en haut à
// droite (sur l'île, en mer et sur la page de connexion). Tout s'applique en
// direct ; les réglages sont gardés quand on ferme la fenêtre ou qu'on
// lâche un curseur (voir settings.go).

type settingsUIState struct {
	open bool
	drag int // curseur en cours de glisser : 0 aucun, 1 luminosité, 2 musique
}

const (
	setDragNone = iota
	setDragBrightness
	setDragMusic
)

// Fenêtre et positions (calculées depuis la taille de l'écran).
type settingsLayout struct {
	x, y, w, h       float64
	closeCX, closeCY float64
	bright, music    uiBox // pistes des curseurs
	mute             uiBox
	sizes            []uiBox
	fonts            []uiBox
	preview          uiBox
	titles           uiBox
	quality          []uiBox
	lowRes           uiBox
	reset, done      uiBox
	rowY             [7]float64 // haut des intitulés de chaque ligne
}

type uiBox struct{ x, y, w, h float64 }

func (b uiBox) has(px, py float64) bool {
	return px >= b.x && px <= b.x+b.w && py >= b.y && py <= b.y+b.h
}

func (g *Game) settingsLayout() settingsLayout {
	const w, h = 580.0, 694.0
	L := settingsLayout{w: w, h: h}
	L.x = math.Round(float64(g.screenWidth)/2 - w/2)
	L.y = math.Round(float64(g.screenHeight)/2 - h/2)
	if L.y < 8 {
		L.y = 8
	}
	L.closeCX, L.closeCY = L.x+w-30, L.y+30
	pad := 30.0
	inner := w - 2*pad
	left := L.x + pad
	y := L.y + 68

	// Luminosité
	L.rowY[0] = y
	L.bright = uiBox{left + 8, y + 36, inner - 96, 10}
	y += 76
	// Musique
	L.rowY[1] = y
	L.music = uiBox{left + 8, y + 36, inner - 96 - 170, 10}
	L.mute = uiBox{left + inner - 140, y + 22, 140, 38}
	y += 80
	// Taille du texte
	L.rowY[2] = y
	n := float64(len(textScaleChoices))
	tw := (inner - (n-1)*8) / n
	for i := range textScaleChoices {
		L.sizes = append(L.sizes, uiBox{left + float64(i)*(tw+8), y + 28, tw, 40})
	}
	y += 82
	// Police
	L.rowY[3] = y
	n = float64(len(fontChoices))
	tw = (inner - (n-1)*8) / n
	for i := range fontChoices {
		L.fonts = append(L.fonts, uiBox{left + float64(i)*(tw+8), y + 28, tw, 40})
	}
	y += 78
	L.preview = uiBox{left, y, inner, 52}
	y += 66
	// Titres pirates
	L.rowY[4] = y
	L.titles = uiBox{left + inner - 140, y - 6, 140, 38}
	y += 50
	// Qualité graphique (mer)
	L.rowY[5] = y
	n = float64(len(qualityChoices))
	tw = (inner - (n-1)*8) / n
	for i := range qualityChoices {
		L.quality = append(L.quality, uiBox{left + float64(i)*(tw+8), y + 28, tw, 40})
	}
	y += 86
	// Résolution réduite (mer)
	L.rowY[6] = y
	L.lowRes = uiBox{left + inner - 140, y - 6, 140, 38}

	L.reset = uiBox{left, L.y + h - 60, 180, 42}
	L.done = uiBox{left + inner - 180, L.y + h - 60, 180, 42}
	return L
}

func (g *Game) toggleSettings() {
	s := &g.settingsUI
	if s.open {
		g.closeSettings()
		return
	}
	s.open = true
	s.drag = setDragNone
}

func (g *Game) closeSettings() {
	g.settingsUI.open = false
	g.settingsUI.drag = setDragNone
	saveSettings()
}

// updateSettingsUI : appelé au tout début de chaque Update, juste après la
// lecture du pointeur. Quand la fenêtre est ouverte, elle garde le pointeur
// pour elle : rien ne passe au jeu en dessous.
func (g *Game) updateSettingsUI() {
	pointerCaptured = false
	if g.audioManager != nil {
		g.audioManager.ApplyVolume()
	}
	s := &g.settingsUI
	if !s.open {
		return
	}
	defer capturePointer()

	if consumeEscape() {
		g.closeSettings()
		return
	}
	L := g.settingsLayout()
	mx, my := cursorPositionF()
	down := isPointerJustDown()
	clicked := isMouseJustPressed(ebiten.MouseButtonLeft)

	// Curseurs : on attrape la piste (ou la poignée) et on glisse.
	grab := func(b uiBox) bool {
		return mx >= b.x-14 && mx <= b.x+b.w+14 && my >= b.y-18 && my <= b.y+b.h+18
	}
	if down {
		switch {
		case grab(L.bright):
			s.drag = setDragBrightness
		case grab(L.music):
			s.drag = setDragMusic
		}
	}
	if s.drag != setDragNone {
		if isMousePressed(ebiten.MouseButtonLeft) {
			switch s.drag {
			case setDragBrightness:
				v := 0.5 + sliderValue(L.bright, mx)
				settings.Brightness = math.Round(v*20) / 20 // par pas de 5 %
			case setDragMusic:
				settings.Music = math.Round(sliderValue(L.music, mx)*20) / 20
				if settings.Music > 0 {
					settings.Muted = false
				}
			}
		} else {
			s.drag = setDragNone
			saveSettings()
		}
		return
	}

	if !clicked {
		return
	}
	switch {
	case math.Hypot(mx-L.closeCX, my-L.closeCY) <= 22,
		!(uiBox{L.x, L.y, L.w, L.h}).has(mx, my),
		L.done.has(mx, my):
		g.closeSettings()
		return
	case L.mute.has(mx, my):
		settings.Muted = !settings.Muted
		if !settings.Muted && settings.Music == 0 {
			settings.Music = 0.5
		}
	case L.titles.has(mx, my):
		settings.PirateTitles = !settings.PirateTitles
		resetFaceCache()
	case L.lowRes.has(mx, my):
		settings.LowRes = !settings.LowRes
	case L.reset.has(mx, my):
		settings = defaultSettings()
		resetFaceCache()
		seaAuto.reset()
	default:
		for i, b := range L.sizes {
			if b.has(mx, my) {
				settings.TextScale = textScaleChoices[i].scale
				resetFaceCache()
			}
		}
		for i, b := range L.fonts {
			if b.has(mx, my) {
				settings.Font = fontChoices[i].id
				resetFaceCache()
			}
		}
		for i, b := range L.quality {
			if b.has(mx, my) {
				settings.Quality = qualityChoices[i].id
				seaAuto.reset() // Auto repart de la qualité haute
			}
		}
	}
	saveSettings()
}

// capturePointer : le reste du jeu ne voit plus le pointeur pendant cette
// mise à jour (ni clic, ni glisser de carte, ni pincer, ni molette).
func capturePointer() {
	pointerCaptured = true
	p := &pointer
	p.justPressed, p.justDown, p.mouseTap = false, false, false
	p.panDX, p.panDY, p.zoomFactor = 0, 0, 1
	p.mouseDX, p.mouseDY = 0, 0
	p.scrollDY, p.wheelY = 0, 0
	p.mouseConsumed = true
}

// sliderValue : position du pointeur sur la piste, de 0 à 1.
func sliderValue(b uiBox, mx float64) float64 {
	return math.Max(0, math.Min(1, (mx-b.x)/b.w))
}

// ---------------------------------------------------------------------------
// Dessin

func (g *Game) drawSettingsUI(screen *ebiten.Image) {
	if !g.settingsUI.open {
		return
	}
	captureOwner = true
	defer func() { captureOwner = false }()

	L := g.settingsLayout()
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, L.x, L.y, L.w, L.h, "Réglages")
	drawCloseButton(screen, L.closeCX, L.closeCY, 18)

	left := L.x + 30
	right := L.x + L.w - 30
	label := func(s string, y float64) {
		drawLabel(screen, s, left, y, 15, true, themeGold)
	}

	// Luminosité
	label("Luminosité", L.rowY[0])
	g.drawSettingsSlider(screen, L.bright, (settings.Brightness-0.5)/1.0, g.settingsUI.drag == setDragBrightness)
	drawText(screen, fmt.Sprintf("%d %%", int(math.Round(settings.Brightness*100))), bodyFace(14, true),
		right, L.bright.y-4, themeText, alignRight)

	// Musique
	label("Musique", L.rowY[1])
	vol := settings.Music
	g.drawSettingsSlider(screen, L.music, vol, g.settingsUI.drag == setDragMusic)
	volTxt := fmt.Sprintf("%d %%", int(math.Round(vol*100)))
	volClr := color.Color(themeText)
	if settings.Muted {
		volClr = themeMuted
	}
	drawText(screen, volTxt, bodyFace(14, true), L.music.x+L.music.w+84, L.music.y-4, volClr, alignRight)
	if settings.Muted {
		drawButton(screen, L.mute.x, L.mute.y, L.mute.w, L.mute.h, "Son coupé", btnDanger)
	} else {
		drawButton(screen, L.mute.x, L.mute.y, L.mute.w, L.mute.h, "Couper le son", btnSecondary)
	}

	// Taille du texte
	label("Taille du texte", L.rowY[2])
	for i, c := range textScaleChoices {
		b := L.sizes[i]
		drawTab(screen, b.x, b.y, b.w, b.h, c.label, math.Abs(settings.TextScale-c.scale) < 0.001)
	}

	// Police : chaque choix est écrit dans sa propre police.
	label("Police", L.rowY[3])
	for i, c := range fontChoices {
		b := L.fonts[i]
		active := settings.Font == c.id
		drawTab(screen, b.x, b.y, b.w, b.h, "", active)
		f := choiceFace(c.id, 14)
		clr := color.Color(themeMuted)
		if active {
			clr = themeGold
		} else if isHovered(b.x, b.y, b.w, b.h) {
			clr = themeText
		}
		drawText(screen, ellipsize(c.label, f, b.w-10), f, b.x+b.w/2, b.y+b.h/2-14*0.62, clr, alignCenter)
	}

	// Aperçu avec les réglages en cours.
	p := L.preview
	drawInset(screen, p.x, p.y, p.w, p.h)
	pf := bodyFace(14, false)
	sample := ellipsize("Aperçu : le capitaine hisse les voiles à l'aube.", pf, p.w-28)
	drawText(screen, sample, pf, p.x+14, p.y+p.h/2-14*0.62, themeText, alignLeft)

	// Titres pirates
	label("Titres en police pirate", L.rowY[4])
	tb := L.titles
	if settings.PirateTitles {
		drawButton(screen, tb.x, tb.y, tb.w, tb.h, "Oui", btnPrimary)
	} else {
		drawButton(screen, tb.x, tb.y, tb.w, tb.h, "Non", btnSecondary)
	}

	// Qualité graphique de la mer
	label("Qualité graphique (mer)", L.rowY[5])
	if note := seaAutoNote(); note != "" {
		drawText(screen, note, bodyFace(12, false), right, L.rowY[5]+3, themeMuted, alignRight)
	}
	for i, c := range qualityChoices {
		b := L.quality[i]
		drawTab(screen, b.x, b.y, b.w, b.h, c.label, settings.Quality == c.id)
	}

	// Résolution réduite
	label("Mer en résolution réduite", L.rowY[6])
	lb := L.lowRes
	switch {
	case settings.LowRes:
		drawButton(screen, lb.x, lb.y, lb.w, lb.h, "Oui", btnPrimary)
	case seaLowRes():
		drawButton(screen, lb.x, lb.y, lb.w, lb.h, "Auto : oui", btnSecondary)
	default:
		drawButton(screen, lb.x, lb.y, lb.w, lb.h, "Non", btnSecondary)
	}

	drawButton(screen, L.reset.x, L.reset.y, L.reset.w, L.reset.h, "Réinitialiser", btnSecondary)
	drawButton(screen, L.done.x, L.done.y, L.done.w, L.done.h, "Fermer", btnPrimary)
}

// drawSettingsSlider : piste dorée remplie jusqu'à v (0 à 1) et poignée ronde.
func (g *Game) drawSettingsSlider(screen *ebiten.Image, b uiBox, v float64, active bool) {
	v = math.Max(0, math.Min(1, v))
	drawProgressBar(screen, b.x, b.y, b.w, b.h, v, themeGoldDark)
	kx, ky := b.x+b.w*v, b.y+b.h/2
	r := 13.0
	hover := active || isHovered(b.x-14, b.y-18, b.w+28, b.h+36)
	vector.DrawFilledCircle(screen, float32(kx+1), float32(ky+2), float32(r), color.RGBA{0, 0, 0, 80}, vecAA)
	fill := color.Color(themeGold)
	if hover {
		fill = color.RGBA{243, 207, 122, 255}
	}
	vector.DrawFilledCircle(screen, float32(kx), float32(ky), float32(r), fill, vecAA)
	vector.StrokeCircle(screen, float32(kx), float32(ky), float32(r), 2, themeInk, vecAA)
}

// choiceFace : la police d'un choix de la fenêtre Réglages (pour écrire
// chaque nom dans sa propre police), à la taille de texte en cours.
var choiceFaces = map[string]text.Face{}

func choiceFace(id string, size float64) text.Face {
	key := fmt.Sprintf("%s/%.2f/%.2f", id, size, settings.TextScale)
	if f, ok := choiceFaces[key]; ok {
		return f
	}
	var f text.Face
	if src := altFont(id, true); src != nil {
		f = &text.GoTextFace{Source: src, Size: size * settings.TextScale}
	} else {
		loadFonts()
		if fontBodySrc != nil {
			gf := &text.GoTextFace{Source: fontBodySrc, Size: size * settings.TextScale}
			gf.SetVariation(text.MustParseTag("wght"), 700)
			f = gf
		}
	}
	choiceFaces[key] = f
	if f != nil {
		faceInfos[f] = faceInfo{nominal: size, refAscent: refAscentRatio(false) * size}
	}
	return f
}
