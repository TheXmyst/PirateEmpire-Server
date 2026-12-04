package game

import (
	"bytes"
	"image"
	"image/color"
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
