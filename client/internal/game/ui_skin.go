package game

import (
	"bytes"
	"image"
	"image/color"
	_ "image/png"
	"math"
	"strings"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
)

// ui_skin.go : le style dessiné des fenêtres (planche de Kevin, 13/12/2026).
// Les pièces sont dans resources/ui/skin/ (déjà réduites de moitié : 1 pixel
// de l'image = 1 unité d'écran). Elles sont « découpées » à l'affichage :
// les coins et les ornements gardent leur taille, seuls les bords plats
// s'étirent. Chaque fenêtre garde ses propres zones de clic.

var skinCache = struct {
	sync.Mutex
	imgs map[string]*ebiten.Image
}{imgs: map[string]*ebiten.Image{}}

// skinImage : une pièce de la planche, ou nil si elle manque (on retombe
// alors sur l'ancien dessin en code).
func skinImage(name string) *ebiten.Image {
	skinCache.Lock()
	defer skinCache.Unlock()
	if img, ok := skinCache.imgs[name]; ok {
		return img
	}
	var img *ebiten.Image
	if data, err := readAsset("resources/ui/skin/" + name + ".png"); err == nil {
		if dec, _, err := image.Decode(bytes.NewReader(data)); err == nil {
			img = ebiten.NewImageFromImage(dec)
		}
	}
	skinCache.imgs[name] = img
	return img
}

// skinSeg : un morceau de la pièce le long d'un axe (en pixels de l'image).
// fixed : garde sa taille (coin, ornement) ; sinon il s'étire.
// optional : ornement du milieu, retiré si la place manque.
type skinSeg struct {
	a, b     float64
	fixed    bool
	optional bool
}

// skinAxis : découpe régulière « coin | bord | coin ».
func skinAxis(total, cap float64) []skinSeg {
	return []skinSeg{{0, cap, true, false}, {cap, total - cap, false, false}, {total - cap, total, true, false}}
}

// layoutSegs : taille à l'écran de chaque morceau pour une longueur donnée.
func layoutSegs(segs []skinSeg, dst, s float64) ([]skinSeg, []float64) {
	fixedLen := func(withOpt bool) float64 {
		t := 0.0
		for _, sg := range segs {
			if sg.fixed && (withOpt || !sg.optional) {
				t += (sg.b - sg.a) * s
			}
		}
		return t
	}
	keepOpt := fixedLen(true) <= dst*0.92
	var out []skinSeg
	for _, sg := range segs {
		if sg.optional && !keepOpt {
			continue
		}
		out = append(out, sg)
	}
	fl := fixedLen(keepOpt)
	stretchSrc := 0.0
	for _, sg := range out {
		if !sg.fixed {
			stretchSrc += sg.b - sg.a
		}
	}
	rest := math.Max(0, dst-fl)
	lens := make([]float64, len(out))
	for i, sg := range out {
		if sg.fixed {
			lens[i] = (sg.b - sg.a) * s
		} else if stretchSrc > 0 {
			lens[i] = rest * (sg.b - sg.a) / stretchSrc
		}
	}
	return out, lens
}

// minFixed : longueur minimale (coins seulement) à l'échelle 1.
func minFixed(segs []skinSeg) float64 {
	t := 0.0
	for _, sg := range segs {
		if sg.fixed && !sg.optional {
			t += sg.b - sg.a
		}
	}
	return t
}

// drawSkinSliced : dessine img dans (x, y, w, h), coins à l'échelle s.
// Retourne l'échelle réellement utilisée (plus petite si la place manque).
func drawSkinSliced(screen, img *ebiten.Image, x, y, w, h float64, xs, ys []skinSeg, s float64, alpha float32) float64 {
	if img == nil || w <= 1 || h <= 1 {
		return s
	}
	if mf := minFixed(xs); mf*s > w {
		s = w / mf
	}
	if mf := minFixed(ys); mf*s > h {
		s = h / mf
	}
	cx, cw := layoutSegs(xs, w, s)
	cy, ch := layoutSegs(ys, h, s)
	op := &ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterLinear
	py := y
	for j, sy := range cy {
		px := x
		for i, sx := range cx {
			dw, dh := cw[i], ch[j]
			// Un demi-pixel de plus évite les fentes entre deux morceaux.
			if dw > 0 && dh > 0 && sx.b > sx.a && sy.b > sy.a {
				sub := img.SubImage(image.Rect(int(sx.a), int(sy.a), int(sx.b), int(sy.b))).(*ebiten.Image)
				sw, sh := float64(sub.Bounds().Dx()), float64(sub.Bounds().Dy())
				op.GeoM.Reset()
				op.GeoM.Scale((dw+0.5)/sw, (dh+0.5)/sh)
				op.GeoM.Translate(px, py)
				op.ColorScale.Reset()
				if alpha < 1 {
					op.ColorScale.ScaleAlpha(alpha)
				}
				screen.DrawImage(sub, op)
			}
			px += dw
		}
		py += ch[j]
	}
	return s
}

// ---------------------------------------------------------------------------
// Fenêtre : cadre bois sculpté, barre de titre, corde et ancre, anneau de la
// croix en haut à droite.

// Découpe du cadre (image 570x332).
var (
	skinFrameX = []skinSeg{{0, 100, true, false}, {100, 195, false, false}, {195, 395, true, true}, {395, 457, false, false}, {457, 570, true, false}}
	skinFrameY = []skinSeg{{0, 120, true, false}, {120, 157, false, false}, {157, 193, true, true}, {193, 285, false, false}, {285, 332, true, false}}
)

const (
	skinFrameW, skinFrameH = 570.0, 332.0
	skinRingX, skinRingY   = 540.5, 30.5 // centre de l'anneau (croix)
	skinRingR              = 13.0
)

// Anneaux dessinés cette image : la croix vient s'y loger.
var skinRings []struct{ x, y, r float64 }

func beginSkinFrame() { skinRings = skinRings[:0] }

// drawSkinWindow : cadre dessiné autour de la fenêtre (x, y, w, h). Le
// contenu existant reste à sa place : le bois déborde un peu sur les côtés
// et en bas, la barre de titre occupe les 50 premiers pixels, l'anneau
// tombe sur la croix habituelle (x+w-30, y+27). false si l'image manque.
func drawSkinWindow(screen *ebiten.Image, x, y, w, h float64) bool {
	img := skinImage("frame")
	if img == nil {
		return false
	}
	// Le cadre déborde un peu de la fenêtre, mais jamais de l'écran
	// (téléphone : les grandes fenêtres touchent presque les bords).
	b := screen.Bounds()
	sw, sh := float64(b.Dx()), float64(b.Dy())
	fx, fy := math.Max(1, x-5.5), math.Max(1, y-3.5)
	right := math.Min(sw-1, x+w-0.5)
	bottom := math.Min(sh-2, y+h+24.5)
	fw, fh := right-fx, bottom-fy
	// Ombre portée douce.
	fillRoundRect(screen, fx+3, fy+7, fw-2, fh-6, 16, color.NRGBA{0, 0, 0, 80})
	s := drawSkinSliced(screen, img, fx, fy, fw, fh, skinFrameX, skinFrameY, 1, 1)
	// Position réelle de l'anneau (coin haut droit, taille fixe).
	skinRings = append(skinRings, struct{ x, y, r float64 }{
		fx + fw - (skinFrameW-skinRingX)*s, fy + skinRingY*s, skinRingR * s,
	})
	return true
}

// skinRingNear : un anneau de cadre tout près de (cx, cy) ?
func skinRingNear(cx, cy float64) (float64, float64, float64, bool) {
	for _, r := range skinRings {
		if math.Hypot(r.x-cx, r.y-cy) <= 10 {
			return r.x, r.y, r.r, true
		}
	}
	return 0, 0, 0, false
}

// ---------------------------------------------------------------------------
// Petites pièces : boutons, onglets, cartes, bouton rond, case d'objet.

// drawSkinButton : plaque bois/ardoise à rivets. name = button,
// button_hover ou button_disabled.
func drawSkinButton(screen *ebiten.Image, name string, x, y, w, h float64) bool {
	img := skinImage(name)
	if img == nil {
		return false
	}
	iw, ih := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	s := math.Min(1, h/ih)
	cap := 20.0
	if strings.Contains(name, "_primary") || strings.Contains(name, "_success") || strings.Contains(name, "_danger") {
		cap = 26 // plaques de couleur : rivets et volute plus larges
	}
	drawSkinSliced(screen, img, x, y, w, h, skinAxis(iw, cap), skinAxis(ih, 14), s, 1)
	return true
}

// drawSkinTab : onglet ; l'actif brille et porte deux petits ornements.
func drawSkinTab(screen *ebiten.Image, x, y, w, h float64, active bool) bool {
	if !active {
		img := skinImage("tab")
		if img == nil {
			return false
		}
		iw, ih := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
		s := math.Min(1, h/ih)
		drawSkinSliced(screen, img, x, y, w, h, skinAxis(iw, 16), skinAxis(ih, 12), s, 1)
		return true
	}
	img := skinImage("tab_active")
	if img == nil {
		return false
	}
	// Le corps de l'onglet occupe les lignes 6..50 de l'image (ornements
	// au-dessus et en dessous).
	iw, ih := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	const bodyTop, bodyBot = 6.0, 50.0
	s := math.Min(1, h/(bodyBot-bodyTop))
	xs := []skinSeg{{0, 22, true, false}, {22, 58, false, false}, {58, 113, true, true}, {113, iw - 22, false, false}, {iw - 22, iw, true, false}}
	ys := skinAxis(ih, 20)
	drawSkinSliced(screen, img, x, y-bodyTop*s, w, h+(ih-bodyBot+bodyTop)*s, xs, ys, s, 1)
	return true
}

// drawSkinCard : carte de ligne (cadre or fin, fond bois sombre).
func drawSkinCard(screen *ebiten.Image, x, y, w, h float64) bool {
	img := skinImage("card")
	if img == nil {
		return false
	}
	iw, ih := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	s := math.Min(0.75, math.Max(0.4, h/ih))
	drawSkinSliced(screen, img, x, y, w, h, skinAxis(iw, 24), skinAxis(ih, 22), s, 1)
	return true
}

// drawSkinRound : bouton rond (anneau or), centré sur (cx, cy).
func drawSkinRound(screen *ebiten.Image, cx, cy, r float64) bool {
	img := skinImage("round")
	if img == nil {
		return false
	}
	iw := float64(img.Bounds().Dx())
	d := 2 * r * 1.12
	op := &ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterLinear
	op.GeoM.Scale(d/iw, d/iw)
	op.GeoM.Translate(cx-d/2, cy-d/2)
	screen.DrawImage(img, op)
	return true
}

// drawSkinSlot : cadre carré d'objet (x, y, taille).
func drawSkinSlot(screen *ebiten.Image, x, y, size float64) bool {
	img := skinImage("slot")
	if img == nil {
		return false
	}
	iw, ih := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	s := math.Min(1, size/iw)
	drawSkinSliced(screen, img, x, y, size, size, skinAxis(iw, 18), skinAxis(ih, 18), s, 1)
	return true
}

// drawSkinSeparator : filet doré à volute centrale, centré sur cy.
func drawSkinSeparator(screen *ebiten.Image, x, cy, w float64) bool {
	img := skinImage("separator")
	if img == nil {
		return false
	}
	iw, ih := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	s := 0.8
	xs := []skinSeg{{0, 14, true, false}, {14, 182, false, false}, {182, 232, true, true}, {232, iw - 14, false, false}, {iw - 14, iw, true, false}}
	drawSkinSliced(screen, img, x, cy-ih*s/2, w, ih*s, xs, []skinSeg{{0, ih, true, false}}, s, 1)
	return true
}

// drawWindowPanel : fond d'une grande fenêtre (cadre dessiné, sinon
// l'ancien panneau du thème).
func drawWindowPanel(screen *ebiten.Image, x, y, w, h float64) {
	if w >= 300 && h >= 200 && drawSkinWindow(screen, x, y, w, h) {
		return
	}
	drawThemePanel(screen, x, y, w, h, 18)
}
