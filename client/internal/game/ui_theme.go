package game

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// ui_theme.go : le style de l'interface (bois sombre et or).
//   - deux polices : Pirata One pour les titres, Inter pour le reste
//     (resources/ui/fonts, licence SIL OFL) ;
//   - panneaux arrondis, boutons ronds ;
//   - petites icônes dessinées au trait (pas d'images à charger).

var (
	themeGold     = color.RGBA{224, 176, 74, 255}
	themeGoldDim  = color.NRGBA{224, 176, 74, 150}
	themeGoldDark = color.RGBA{184, 134, 42, 255}
	themePanel    = color.RGBA{28, 18, 10, 214}
	themePanelHi  = color.NRGBA{255, 255, 255, 16}
	themeText     = color.RGBA{245, 234, 214, 255}
	themeMuted    = color.RGBA{205, 191, 159, 255}
	themeGreen    = color.RGBA{159, 224, 160, 255}
	themeOrange   = color.RGBA{240, 150, 80, 255}
	themeRed      = color.RGBA{192, 57, 43, 255}
	themeInk      = color.RGBA{42, 26, 14, 255}
)

// ---------------------------------------------------------------------------
// Polices

var (
	fontsLoaded  bool
	fontTitleSrc *text.GoTextFaceSource
	fontBodySrc  *text.GoTextFaceSource // Inter (variable : maigre à gras)
	faceCache    = map[faceKey]text.Face{}

	// Polices choisies dans les Réglages (chargées à la demande) :
	// [0] normal, [1] gras.
	altFontSrc = map[string]*[2]*text.GoTextFaceSource{}
)

var altFontFiles = map[string][2]string{
	fontAtkinson: {"resources/ui/fonts/AtkinsonHyperlegible-Regular.ttf", "resources/ui/fonts/AtkinsonHyperlegible-Bold.ttf"},
	fontDyslexic: {"resources/ui/fonts/OpenDyslexic-Regular.ttf", "resources/ui/fonts/OpenDyslexic-Bold.ttf"},
}

type faceKey struct {
	title bool
	size  float64
	bold  bool
}

func loadFonts() {
	if fontsLoaded {
		return
	}
	fontsLoaded = true
	if b, err := readAsset("resources/ui/fonts/PirataOne-Regular.ttf"); err == nil {
		fontTitleSrc, _ = text.NewGoTextFaceSource(bytes.NewReader(b))
	}
	if b, err := readAsset("resources/ui/fonts/Inter.ttf"); err == nil {
		fontBodySrc, _ = text.NewGoTextFaceSource(bytes.NewReader(b))
	}
	if fontTitleSrc == nil {
		fontTitleSrc = fontBodySrc
	}
}

// altFont : la police choisie dans les Réglages (nil = Inter, ou fichier
// introuvable).
func altFont(id string, bold bool) *text.GoTextFaceSource {
	files, ok := altFontFiles[id]
	if !ok {
		return nil
	}
	srcs := altFontSrc[id]
	if srcs == nil {
		srcs = &[2]*text.GoTextFaceSource{}
		for i, path := range files {
			if b, err := readAsset(path); err == nil {
				srcs[i], _ = text.NewGoTextFaceSource(bytes.NewReader(b))
			}
		}
		if srcs[1] == nil {
			srcs[1] = srcs[0]
		}
		altFontSrc[id] = srcs
	}
	if bold {
		return srcs[1]
	}
	return srcs[0]
}

// resetFaceCache : à appeler quand la taille ou la police du texte change.
func resetFaceCache() {
	faceCache = map[faceKey]text.Face{}
	faceInfos = map[text.Face]faceInfo{}
	choiceFaces = map[string]text.Face{}
}

// minReadable : les petits textes (moins de 14 px) sont remontés d'une
// partie de ce qui leur manque : 10 -> 12, 12 -> 13, 13 -> 13,5. Les
// fenêtres gardent leur place prévue (textTop recentre les lignes).
func minReadable(size float64) float64 {
	if size < 14 {
		return size + (14-size)*0.5
	}
	return size
}

func makeFace(k faceKey) text.Face {
	loadFonts()
	size := minReadable(k.size) * settings.TextScale
	if k.title {
		// Les titres sont déjà grands : ils grossissent deux fois moins que
		// le texte, sinon ils débordent sur les lignes en dessous.
		size = k.size * (1 + (settings.TextScale-1)/2)
	}
	if k.title && settings.PirateTitles && fontTitleSrc != nil {
		return &text.GoTextFace{Source: fontTitleSrc, Size: size}
	}
	// Sans titres pirates, les titres prennent la police des textes, en gras.
	bold := k.bold || k.title
	if src := altFont(settings.Font, bold); src != nil {
		return &text.GoTextFace{Source: src, Size: size}
	}
	if fontBodySrc == nil {
		return nil
	}
	f := &text.GoTextFace{Source: fontBodySrc, Size: size}
	if bold {
		f.SetVariation(text.MustParseTag("wght"), 700)
	} else {
		f.SetVariation(text.MustParseTag("wght"), 450)
	}
	return f
}

func getFace(k faceKey) text.Face {
	if f, ok := faceCache[k]; ok {
		return f
	}
	f := makeFace(k)
	faceCache[k] = f
	if f != nil {
		faceInfos[f] = faceInfo{nominal: k.size, refAscent: refAscentRatio(k.title) * k.size}
	}
	return f
}

// faceInfo : ce que le code des fenêtres attendait de cette police (taille et
// police d'origine), pour garder les textes à leur place quand le joueur
// choisit une autre taille ou une autre police dans les Réglages.
type faceInfo struct {
	nominal   float64 // taille demandée par la fenêtre
	refAscent float64 // hauteur au-dessus de la ligne d'écriture, police d'origine
}

var (
	faceInfos   = map[text.Face]faceInfo{}
	ascentRatio = map[bool]float64{}
)

// refAscentRatio : hauteur des lettres (au-dessus de la ligne) de la police
// d'origine (Pirata One pour les titres, Inter pour le reste), pour 1 px.
func refAscentRatio(title bool) float64 {
	if r, ok := ascentRatio[title]; ok {
		return r
	}
	loadFonts()
	src := fontBodySrc
	if title {
		src = fontTitleSrc
	}
	r := 0.97
	if src != nil {
		f := &text.GoTextFace{Source: src, Size: 100}
		r = f.Metrics().HAscent / 100
	}
	ascentRatio[title] = r
	return r
}

// textTop : où poser le haut d'un texte pour qu'il reste centré sur la ligne
// prévue par la fenêtre, quelle que soit la taille ou la police choisie.
// Sans Réglages (taille normale, police d'origine), y ne change pas.
func textTop(f text.Face, y float64) float64 {
	info, ok := faceInfos[f]
	if !ok {
		return y
	}
	gf, ok := f.(*text.GoTextFace)
	if !ok {
		return y
	}
	// Ligne d'écriture prévue, descendue d'un tiers de ce que le texte a
	// grossi (les lettres grandissent surtout vers le haut).
	baseline := y + info.refAscent + 0.35*(gf.Size-info.nominal)
	return baseline - gf.Metrics().HAscent
}

// titleFace : police pirate (titres, gros boutons).
func titleFace(size float64) text.Face { return getFace(faceKey{title: true, size: size}) }

// bodyFace : police lisible (chiffres, textes).
func bodyFace(size float64, bold bool) text.Face {
	return getFace(faceKey{size: size, bold: bold})
}

type textAlign int

const (
	alignLeft textAlign = iota
	alignCenter
	alignRight
)

// drawText écrit s avec le haut du texte en y. Sans police, on retombe sur
// l'ancienne écriture de debug.
func drawText(screen *ebiten.Image, s string, face text.Face, x, y float64, clr color.Color, align textAlign) {
	if face == nil {
		w := float64(len(s) * 6)
		switch align {
		case alignCenter:
			x -= w / 2
		case alignRight:
			x -= w
		}
		ebitenutil.DebugPrintAt(screen, s, int(x), int(y))
		return
	}
	op := &text.DrawOptions{}
	op.GeoM.Translate(x, textTop(face, y))
	op.ColorScale.ScaleWithColor(clr)
	if gf, ok := face.(*text.GoTextFace); ok {
		op.LineSpacing = gf.Size * 1.3
	}
	switch align {
	case alignCenter:
		op.PrimaryAlign = text.AlignCenter
	case alignRight:
		op.PrimaryAlign = text.AlignEnd
	}
	text.Draw(screen, s, face, op)
}

// uiTextSize : taille de la police lisible qui remplace la police de debug
// (6x16 pixels par caractère) dans les fenêtres du jeu.
const uiTextSize = 12.5

// uiPrint remplace ebitenutil.DebugPrintAt : même position (haut-gauche du
// texte), mais avec la police lisible du jeu et une ombre légère pour rester
// lisible sur tous les fonds.
func uiPrint(screen *ebiten.Image, s string, x, y int) {
	s = stripUnsupported(s)
	if s == "" {
		return
	}
	f := bodyFace(uiTextSize, false)
	if f == nil {
		ebitenutil.DebugPrintAt(screen, s, x, y)
		return
	}
	op := &text.DrawOptions{}
	op.LineSpacing = 16 * settings.TextScale // même interligne que l'ancienne police
	op.GeoM.Translate(float64(x)+1, textTop(f, float64(y))+2)
	op.ColorScale.ScaleWithColor(color.NRGBA{0, 0, 0, 150})
	text.Draw(screen, s, f, op)
	op.GeoM.Translate(-1, -1)
	op.ColorScale.Reset()
	op.ColorScale.ScaleWithColor(themeText)
	text.Draw(screen, s, f, op)
}

// stripUnsupported retire les émojis (la police n'en a pas : ils
// s'afficheraient en carrés vides).
func stripUnsupported(s string) string {
	clean := true
	for _, r := range s {
		if isEmojiRune(r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if !isEmojiRune(r) {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func isEmojiRune(r rune) bool {
	return r >= 0x1F000 || (r >= 0x2600 && r <= 0x27BF) || (r >= 0x2B00 && r <= 0x2BFF) ||
		r == 0xFE0F || r == 0x200D || (r >= 0x2300 && r <= 0x23FF)
}

// textWidth : largeur du texte en pixels.
func textWidth(s string, face text.Face) float64 {
	if face == nil {
		return float64(len(s) * 6)
	}
	w, _ := text.Measure(s, face, 0)
	return w
}

// ellipsize coupe s pour qu'il tienne dans maxW (avec « … »).
func ellipsize(s string, face text.Face, maxW float64) string {
	if textWidth(s, face) <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 0 {
		r = r[:len(r)-1]
		c := strings.TrimRight(string(r), " ") + "…"
		if textWidth(c, face) <= maxW {
			return c
		}
	}
	return "…"
}

// formatThousands : 12345 -> "12 345".
func formatThousands(v float64) string {
	n := int64(math.Round(v))
	neg := n < 0
	if neg {
		n = -n
	}
	s := []byte{}
	digits := []byte(itoa(n))
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			s = append(s, ' ')
		}
		s = append(s, d)
	}
	if neg {
		return "-" + string(s)
	}
	return string(s)
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [24]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// ---------------------------------------------------------------------------
// Formes

var (
	pathVerts   []ebiten.Vertex
	pathIndices []uint16
	whitePixel  *ebiten.Image
)

func whiteSrc() *ebiten.Image {
	if whitePixel == nil {
		img := ebiten.NewImage(3, 3)
		img.Fill(color.White)
		whitePixel = img.SubImage(image.Rect(1, 1, 2, 2)).(*ebiten.Image)
	}
	return whitePixel
}

func drawPath(screen *ebiten.Image, p *vector.Path, clr color.Color, stroke float32) {
	pathVerts, pathIndices = pathVerts[:0], pathIndices[:0]
	if stroke > 0 {
		pathVerts, pathIndices = p.AppendVerticesAndIndicesForStroke(pathVerts, pathIndices, &vector.StrokeOptions{
			Width: stroke, LineJoin: vector.LineJoinRound, LineCap: vector.LineCapRound,
		})
	} else {
		pathVerts, pathIndices = p.AppendVerticesAndIndicesForFilling(pathVerts, pathIndices)
	}
	r, g, b, a := clr.RGBA()
	for i := range pathVerts {
		pathVerts[i].SrcX, pathVerts[i].SrcY = 1, 1
		pathVerts[i].ColorR = float32(r) / 0xffff
		pathVerts[i].ColorG = float32(g) / 0xffff
		pathVerts[i].ColorB = float32(b) / 0xffff
		pathVerts[i].ColorA = float32(a) / 0xffff
	}
	op := &ebiten.DrawTrianglesOptions{AntiAlias: vecAA}
	if stroke <= 0 {
		op.FillRule = ebiten.FillRuleNonZero
	}
	screen.DrawTriangles(pathVerts, pathIndices, whiteSrc(), op)
}

func roundRectPath(x, y, w, h, r float32) *vector.Path {
	if r*2 > w {
		r = w / 2
	}
	if r*2 > h {
		r = h / 2
	}
	p := &vector.Path{}
	p.MoveTo(x+r, y)
	p.LineTo(x+w-r, y)
	p.Arc(x+w-r, y+r, r, -math.Pi/2, 0, vector.Clockwise)
	p.LineTo(x+w, y+h-r)
	p.Arc(x+w-r, y+h-r, r, 0, math.Pi/2, vector.Clockwise)
	p.LineTo(x+r, y+h)
	p.Arc(x+r, y+h-r, r, math.Pi/2, math.Pi, vector.Clockwise)
	p.LineTo(x, y+r)
	p.Arc(x+r, y+r, r, math.Pi, math.Pi*3/2, vector.Clockwise)
	p.Close()
	return p
}

func fillRoundRect(screen *ebiten.Image, x, y, w, h, r float64, clr color.Color) {
	drawPath(screen, roundRectPath(float32(x), float32(y), float32(w), float32(h), float32(r)), clr, 0)
}

func strokeRoundRect(screen *ebiten.Image, x, y, w, h, r, width float64, clr color.Color) {
	drawPath(screen, roundRectPath(float32(x), float32(y), float32(w), float32(h), float32(r)), clr, float32(width))
}

// drawThemePanel : panneau bois sombre translucide, bord or.
func drawThemePanel(screen *ebiten.Image, x, y, w, h, r float64) {
	fillRoundRect(screen, x+2, y+4, w, h, r, color.RGBA{0, 0, 0, 70}) // ombre
	fillRoundRect(screen, x, y, w, h, r, themePanel)
	strokeRoundRect(screen, x, y, w, h, r, 2, themeGold)
}

// drawRoundButton : bouton rond (icône seule).
func drawRoundButton(screen *ebiten.Image, cx, cy, radius float64, icon string, hover bool) {
	vector.DrawFilledCircle(screen, float32(cx+1), float32(cy+3), float32(radius), color.RGBA{0, 0, 0, 70}, vecAA)
	vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(radius), themePanel, vecAA)
	border := color.Color(themeGoldDim)
	if hover {
		border = themeGold
		vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(radius), themePanelHi, vecAA)
	}
	vector.StrokeCircle(screen, float32(cx), float32(cy), float32(radius), 2, border, vecAA)
	drawIcon(screen, icon, cx, cy, radius*0.9, themeText)
}

// drawBadge : pastille rouge avec un nombre (messages non lus...).
func drawBadge(screen *ebiten.Image, cx, cy float64, n int) {
	if n <= 0 {
		return
	}
	label := itoa(int64(n))
	if n > 99 {
		label = "99+"
	}
	f := bodyFace(12, true)
	w := math.Max(24, textWidth(label, f)+12)
	fillRoundRect(screen, cx-w/2, cy-12, w, 24, 12, themeRed)
	strokeRoundRect(screen, cx-w/2, cy-12, w, 24, 12, 2, themeText)
	drawText(screen, label, f, cx, cy-8, color.White, alignCenter)
}

// ---------------------------------------------------------------------------
// Icônes au trait, dessinées dans un carré de 24 unités centré sur (cx, cy).

func drawIcon(screen *ebiten.Image, name string, cx, cy, size float64, clr color.Color) {
	s := float32(size / 24)
	ox, oy := float32(cx)-12*s, float32(cy)-12*s
	pt := func(x, y float32) (float32, float32) { return ox + x*s, oy + y*s }
	p := &vector.Path{}
	m := func(x, y float32) { p.MoveTo(pt(x, y)) }
	l := func(x, y float32) { p.LineTo(pt(x, y)) }
	circle := func(x, y, r float32) {
		px, py := pt(x+r, y)
		p.MoveTo(px, py)
		cxp, cyp := pt(x, y)
		p.Arc(cxp, cyp, r*s, 0, 2*math.Pi, vector.Clockwise)
		p.Close()
	}
	arc := func(x, y, r, a0, a1 float32) {
		cxp, cyp := pt(x, y)
		p.MoveTo(cxp+r*s*float32(math.Cos(float64(a0))), cyp+r*s*float32(math.Sin(float64(a0))))
		p.Arc(cxp, cyp, r*s, a0, a1, vector.Clockwise)
	}
	width := float32(1.9) * s
	switch name {
	case "anchor": // Flotte
		circle(12, 5, 2)
		m(12, 7)
		l(12, 20)
		m(8, 10)
		l(16, 10)
		arc(12, 12, 7, 0, math.Pi)
		m(5, 12)
		l(3.5, 14)
		m(19, 12)
		l(20.5, 14)
	case "map": // Mer
		m(3, 6)
		l(9, 4)
		l(15, 6)
		l(21, 4)
		l(21, 18)
		l(15, 20)
		l(9, 18)
		l(3, 20)
		p.Close()
		m(9, 4)
		l(9, 18)
		m(15, 6)
		l(15, 20)
	case "island": // retour à l'île
		m(3, 19)
		l(21, 19)
		arc(12, 19, 6, math.Pi, 2*math.Pi)
		m(12, 13)
		l(12, 6)
		m(12, 6)
		l(7, 8)
		m(12, 6)
		l(17, 8)
		m(12, 6)
		l(9, 3)
		m(12, 6)
		l(15, 3)
	case "hammer": // Construire
		m(13, 4)
		l(19, 10)
		l(16.5, 12.5)
		l(10.5, 6.5)
		p.Close()
		m(12, 8)
		l(4, 16)
		l(6.5, 18.5)
		l(14.5, 10.5)
	case "hat": // Capitaines (tricorne)
		m(2, 12)
		l(6, 16)
		l(12, 14.5)
		l(18, 16)
		l(22, 12)
		l(18, 8)
		l(15, 10)
		l(12, 6)
		l(9, 10)
		l(6, 8)
		p.Close()
		circle(12, 11.2, 1.3)
	case "people": // Social
		circle(9, 8, 3)
		circle(17, 9, 2.5)
		arc(9, 20, 6, math.Pi, 2*math.Pi)
		arc(17, 19, 4.5, math.Pi*1.15, 2*math.Pi)
	case "chat":
		m(4, 5)
		l(20, 5)
		l(20, 16)
		l(10, 16)
		l(5, 20)
		l(5, 16)
		l(4, 16)
		p.Close()
		m(8, 9.5)
		l(16, 9.5)
		m(8, 12.5)
		l(13, 12.5)
	case "fullscreen":
		m(4, 9)
		l(4, 4)
		l(9, 4)
		m(20, 9)
		l(20, 4)
		l(15, 4)
		m(4, 15)
		l(4, 20)
		l(9, 20)
		m(20, 15)
		l(20, 20)
		l(15, 20)
	case "code": // menu dev
		m(8, 7)
		l(3, 12)
		l(8, 17)
		m(16, 7)
		l(21, 12)
		l(16, 17)
	case "gear": // Réglages (roue crantée)
		for k := 0; k < 8; k++ {
			a := float64(k) * math.Pi / 4
			pts := [4][2]float64{{a - 0.39, 7.2}, {a - 0.17, 10}, {a + 0.17, 10}, {a + 0.39, 7.2}}
			for j, q := range pts {
				x := float32(12 + q[1]*math.Cos(q[0]))
				y := float32(12 + q[1]*math.Sin(q[0]))
				if k == 0 && j == 0 {
					m(x, y)
				} else {
					l(x, y)
				}
			}
		}
		p.Close()
		circle(12, 12, 3)
	case "close":
		m(6, 6)
		l(18, 18)
		m(18, 6)
		l(6, 18)
		width = 2.4 * s
	case "scroll": // Quêtes (parchemin)
		m(7, 4)
		l(19, 4)
		arc(19, 6, 2, -math.Pi/2, math.Pi/2)
		m(17, 6)
		l(17, 20)
		l(5, 20)
		arc(5, 18, 2, math.Pi/2, 3*math.Pi/2)
		m(7, 16)
		l(7, 4)
		arc(7, 6, 2, -math.Pi/2, math.Pi)
		m(10, 9)
		l(14, 9)
		m(10, 12)
		l(14, 12)
	case "bag": // Sac
		m(9, 3.5)
		l(15, 3.5)
		l(13.5, 7)
		l(10.5, 7)
		p.Close()
		m(10.5, 7)
		l(6, 11.5)
		l(4.5, 16)
		l(6.5, 20.5)
		l(17.5, 20.5)
		l(19.5, 16)
		l(18, 11.5)
		l(13.5, 7)
		m(9, 13)
		l(15, 13)
	case "clock": // accélérateur
		circle(12, 13, 8)
		m(12, 13)
		l(12, 8.5)
		m(12, 13)
		l(15, 15)
		m(10, 3)
		l(14, 3)
	case "shield": // bouclier
		m(12, 3)
		l(19.5, 6)
		l(19, 13)
		l(12, 21)
		l(5, 13)
		l(4.5, 6)
		p.Close()
	case "letter": // Messages (enveloppe)
		m(3, 6)
		l(21, 6)
		l(21, 18)
		l(3, 18)
		p.Close()
		m(3, 6.5)
		l(12, 13)
		l(21, 6.5)
	case "chest": // Boutique (coffre)
		m(3, 11)
		l(21, 11)
		l(21, 20)
		l(3, 20)
		p.Close()
		m(3, 11)
		l(3, 8)
		arc(12, 9, 9, math.Pi*1.08, math.Pi*1.92)
		l(21, 11)
		m(10, 11)
		l(10, 15)
		l(14, 15)
		l(14, 11)
		m(7, 6.5)
		l(7, 20)
		m(17, 6.5)
		l(17, 20)
	case "crown": // VIP
		m(3, 18)
		l(4, 8)
		l(8.5, 12)
		l(12, 5)
		l(15.5, 12)
		l(20, 8)
		l(21, 18)
		p.Close()
		m(4, 21)
		l(20, 21)
	case "ticket": // tickets de recrutement
		m(3, 7)
		l(21, 7)
		l(21, 10)
		arc(21, 12, 2, -math.Pi/2, math.Pi/2)
		m(21, 14)
		l(21, 17)
		l(3, 17)
		l(3, 14)
		arc(3, 12, 2, math.Pi/2, 3*math.Pi/2)
		m(3, 10)
		l(3, 7)
		m(15, 8.5)
		l(15, 15.5)
	case "gift": // Offrir
		m(4, 9)
		l(20, 9)
		l(20, 12)
		l(4, 12)
		p.Close()
		m(5, 12)
		l(5, 20)
		l(19, 20)
		l(19, 12)
		m(12, 9)
		l(12, 20)
		m(12, 9)
		l(8, 5)
		l(6.5, 7)
		l(12, 9)
		m(12, 9)
		l(16, 5)
		l(17.5, 7)
		l(12, 9)
	case "sword": // passe de combat (sabres croisés)
		m(5, 4)
		l(18, 17)
		m(19, 4)
		l(6, 17)
		m(15.5, 19.5)
		l(20.5, 14.5)
		m(3.5, 14.5)
		l(8.5, 19.5)
	case "pearl": // perles de corail : trois perles
		circle(8, 15, 4.5)
		circle(16, 15, 4.5)
		circle(12, 7.5, 4.5)
	case "crate": // caisse de ressources
		m(4, 6)
		l(20, 6)
		l(20, 19)
		l(4, 19)
		p.Close()
		m(4, 6)
		l(20, 19)
		m(20, 6)
		l(4, 19)
		m(4, 12.5)
		l(20, 12.5)
	case "boost": // boost de production : flèche qui monte dans un cercle
		circle(12, 12, 9)
		m(12, 17)
		l(12, 7)
		m(8, 11)
		l(12, 7)
		l(16, 11)
	case "cross": // soin (croix de l'Infirmerie)
		m(9.5, 3.5)
		l(14.5, 3.5)
		l(14.5, 9.5)
		l(20.5, 9.5)
		l(20.5, 14.5)
		l(14.5, 14.5)
		l(14.5, 20.5)
		l(9.5, 20.5)
		l(9.5, 14.5)
		l(3.5, 14.5)
		l(3.5, 9.5)
		l(9.5, 9.5)
		p.Close()
	case "book": // recherche (livre ouvert)
		m(12, 6.5)
		l(12, 19.5)
		m(12, 6.5)
		l(7, 5)
		l(3, 5.5)
		l(3, 18.5)
		l(7, 18)
		l(12, 19.5)
		l(17, 18)
		l(21, 18.5)
		l(21, 5.5)
		l(17, 5)
		l(12, 6.5)
	case "eq_weapon": // équipement : sabre
		m(19, 4)
		l(21, 3)
		l(20, 5)
		l(8, 17)
		l(6.5, 15.5)
		p.Close()
		m(5, 14)
		l(10, 19)
		m(7.5, 16.5)
		l(4, 20)
	case "eq_arms": // équipement : brassard
		m(6, 5)
		l(18, 5)
		l(17, 19)
		l(7, 19)
		p.Close()
		m(6.5, 9.5)
		l(17.5, 9.5)
		m(7, 14.5)
		l(17, 14.5)
	case "eq_legs": // équipement : jambière (botte)
		m(8, 3)
		l(15, 3)
		l(15, 15)
		l(21, 17)
		l(21, 21)
		l(8, 21)
		p.Close()
		m(8, 8)
		l(15, 8)
	case "eq_necklace": // équipement : collier
		arc(12, 6, 8, 0, math.Pi)
		circle(12, 18, 3)
	case "eq_earrings": // équipement : boucle d'oreille
		circle(12, 4.5, 1.5)
		m(12, 6)
		l(12, 9)
		circle(12, 15, 6)
	case "send":
		m(4, 12)
		l(20, 4)
		l(14, 20)
		l(11, 13)
		p.Close()
	case "lock": // cadenas (avatar pas encore débloqué)
		m(5, 11)
		l(19, 11)
		l(19, 21)
		l(5, 21)
		p.Close()
		m(8, 11)
		l(8, 8)
		arc(12, 8, 4, math.Pi, 2*math.Pi)
		l(16, 11)
		m(12, 15)
		l(12, 17.5)
	case "pencil": // modifier
		m(4, 20)
		l(5, 15)
		l(16, 4)
		l(20, 8)
		l(9, 19)
		p.Close()
		m(14, 6)
		l(18, 10)
	default:
		circle(12, 12, 8)
	}
	drawPath(screen, p, clr, width)
}
