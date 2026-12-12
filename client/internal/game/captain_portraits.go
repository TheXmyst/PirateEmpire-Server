package game

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// Portraits des capitaines : resources/assets/captains/<template_id>.jpg.
//
// Ils sont chargés à la première demande, en arrière-plan : dans le
// navigateur ils sont téléchargés depuis le serveur (ils ne sont pas dans le
// .wasm, pour garder le jeu léger). En attendant, on dessine l'ancien
// médaillon avec l'initiale.

var portraitCache struct {
	sync.Mutex
	imgs    map[string]*ebiten.Image
	loading map[string]bool
}

// captainPortrait renvoie le portrait d'un modèle de capitaine, ou nil s'il
// n'est pas (encore) chargé.
func captainPortrait(templateID string) *ebiten.Image {
	if templateID == "" {
		return nil
	}
	portraitCache.Lock()
	defer portraitCache.Unlock()
	if portraitCache.imgs == nil {
		portraitCache.imgs = map[string]*ebiten.Image{}
		portraitCache.loading = map[string]bool{}
	}
	if img, ok := portraitCache.imgs[templateID]; ok {
		return img
	}
	if !portraitCache.loading[templateID] {
		portraitCache.loading[templateID] = true
		go func() {
			var img *ebiten.Image
			if data, err := readAsset("resources/assets/captains/" + templateID + ".jpg"); err == nil {
				if dec, _, err := image.Decode(bytes.NewReader(data)); err == nil {
					img = ebiten.NewImageFromImage(dec)
				}
			}
			portraitCache.Lock()
			portraitCache.imgs[templateID] = img // nil = pas de portrait, on n'insiste pas
			portraitCache.Unlock()
		}()
	}
	return nil
}

// drawPortrait dessine un portrait dans un carré (x, y, size) avec un cadre
// de la couleur de la rareté. Renvoie false si le portrait n'est pas prêt
// (l'appelant dessine alors son médaillon habituel).
func drawPortrait(screen *ebiten.Image, templateID string, x, y, size float64, border color.Color, alpha float64) bool {
	img := captainPortrait(templateID)
	if img == nil || size < 4 {
		return false
	}
	b := img.Bounds()
	op := &ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterLinear
	op.GeoM.Scale(size/float64(b.Dx()), size/float64(b.Dy()))
	op.GeoM.Translate(x, y)
	if alpha < 1 {
		op.ColorScale.ScaleAlpha(float32(alpha))
	}
	screen.DrawImage(img, op)
	if border != nil {
		vector.StrokeRect(screen, float32(x), float32(y), float32(size), float32(size), 2.5, withAlpha(border, alpha), true)
	}
	return true
}

// ---------------------------------------------------------------------------
// Avatars des joueurs : le visage d'un capitaine dans un médaillon rond.

// Recadrage sur le visage (même réglage pour les 40 portraits, vérifié sur
// tous) : un carré de 56 % du portrait, centré en (50 %, 31 %).
const (
	avatarCropSize = 0.56
	avatarCropCX   = 0.50
	avatarCropCY   = 0.31
)

type avatarKey struct {
	id   string
	size int
}

var avatarCache = map[avatarKey]*ebiten.Image{}

// avatarImage : le visage du capitaine en rond, de size pixels de côté, ou
// nil si le portrait n'est pas encore chargé. Gardé en cache par taille.
func avatarImage(templateID string, size int) *ebiten.Image {
	if templateID == "" || size < 4 {
		return nil
	}
	k := avatarKey{templateID, size}
	if img, ok := avatarCache[k]; ok {
		return img
	}
	src := captainPortrait(templateID)
	if src == nil {
		return nil
	}
	b := src.Bounds()
	side := avatarCropSize * float64(b.Dx())
	x0 := float64(b.Min.X) + avatarCropCX*float64(b.Dx()) - side/2
	y0 := float64(b.Min.Y) + avatarCropCY*float64(b.Dy()) - side/2
	face := src.SubImage(image.Rect(int(x0), int(y0), int(x0+side), int(y0+side))).(*ebiten.Image)

	img := ebiten.NewImage(size, size)
	r := float32(size) / 2
	vector.DrawFilledCircle(img, r, r, r, color.White, true)
	op := &ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterLinear
	// Une sous-image se dessine depuis son coin haut-gauche : pas de décalage.
	op.GeoM.Scale(float64(size)/side, float64(size)/side)
	op.Blend = ebiten.BlendSourceIn
	img.DrawImage(face, op)
	avatarCache[k] = img
	return img
}

// drawAvatar : médaillon rond d'un joueur centré en (cx, cy), de rayon r,
// avec un liseré de la couleur border. Sans avatar (ou en attendant le
// portrait) : l'initiale du nom sur fond bois, comme avant.
func drawAvatar(screen *ebiten.Image, templateID, name string, cx, cy, r float64, border color.Color) {
	size := int(math.Round(2 * r))
	if img := avatarImage(templateID, size); img != nil {
		op := &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		op.GeoM.Translate(cx-float64(size)/2, cy-float64(size)/2)
		screen.DrawImage(img, op)
	} else {
		vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r), color.RGBA{110, 66, 30, 255}, vecAA)
		initial := "?"
		if n := []rune(name); len(n) > 0 {
			initial = strings.ToUpper(string(n[0]))
		}
		fs := math.Max(10, math.Round(r*0.9))
		drawText(screen, initial, titleFace(fs), cx, cy-fs*0.62, themeGold, alignCenter)
	}
	if border != nil {
		w := float32(math.Max(1.5, r/14))
		vector.StrokeCircle(screen, float32(cx), float32(cy), float32(r), w, border, vecAA)
	}
}
