package game

import (
	"image"
	"image/color"
	"math"
)

// island_buildings_hd.go : harmonisation des sprites de la nouvelle série
// (planches de décembre 2026) avec le décor peint de l'île (option B choisie
// par Kevin le 11/12) : couleurs un peu adoucies et réchauffées, contours
// légèrement fondus, et bord du socle qui se fond dans l'herbe.

const (
	hdSaturation = 0.85 // saturation gardée (1 = inchangée)
	hdTintR      = 1.04 // lumière chaude du décor
	hdTintG      = 1.02
	hdTintB      = 0.92
	hdHaze       = 0.06 // part de la couleur moyenne du décor mélangée
	hdHazeR      = 142.0
	hdHazeG      = 125.0
	hdHazeB      = 62.0
	hdFeatherRef = 22.0 // largeur du fondu du socle pour un sprite de 285 px
	hdFeatherTop = 0.55 // le fondu commence à 55 % de la hauteur...
	hdFeatherRmp = 0.20 // ...et atteint sa pleine force 20 % plus bas
	hdBlurWeight = 0.35 // poids des voisins dans le léger flou (0 = net)
)

// harmonizeHD adoucit les couleurs du sprite et le floute très légèrement.
func harmonizeHD(img *image.NRGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.A == 0 {
				continue
			}
			r, g, bl := float64(c.R), float64(c.G), float64(c.B)
			l := 0.3*r + 0.59*g + 0.11*bl
			r = (l + (r-l)*hdSaturation) * hdTintR
			g = (l + (g-l)*hdSaturation) * hdTintG
			bl = (l + (bl-l)*hdSaturation) * hdTintB
			r = r*(1-hdHaze) + hdHazeR*hdHaze
			g = g*(1-hdHaze) + hdHazeG*hdHaze
			bl = bl*(1-hdHaze) + hdHazeB*hdHaze
			img.SetNRGBA(x, y, color.NRGBA{clamp255(r), clamp255(g), clamp255(bl), c.A})
		}
	}
	softBlurRGB(img)
}

// softBlurRGB : flou 3x3 très léger sur la couleur seulement (la
// transparence ne bouge pas), pondéré par l'opacité des voisins pour ne pas
// ramener de couleur depuis les pixels transparents.
func softBlurRGB(img *image.NRGBA) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	src := make([]uint8, len(img.Pix))
	copy(src, img.Pix)
	at := func(x, y int) (float64, float64, float64, float64) {
		i := y*img.Stride + x*4
		return float64(src[i]), float64(src[i+1]), float64(src[i+2]), float64(src[i+3])
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cr, cg, cb, ca := at(x, y)
			if ca == 0 {
				continue
			}
			sr, sg, sb, sw := cr, cg, cb, 1.0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					r, g, bl, a := at(nx, ny)
					k := hdBlurWeight * (a / 255)
					if dx != 0 && dy != 0 {
						k *= 0.5
					}
					sr += r * k
					sg += g * k
					sb += bl * k
					sw += k
				}
			}
			i := y*img.Stride + x*4
			img.Pix[i] = clamp255(sr / sw)
			img.Pix[i+1] = clamp255(sg / sw)
			img.Pix[i+2] = clamp255(sb / sw)
		}
	}
}

// featherBase rend progressivement transparent le bord du socle (bas du
// sprite) pour qu'il se fonde dans le sol au lieu de se découper.
func featherBase(img *image.NRGBA, opaque image.Rectangle) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	depth := hdFeatherRef * float64(opaque.Dx()) / 285.0
	// Distance au bord (chanfrein 3-4, en px) de chaque pixel opaque.
	const inf = math.MaxFloat32
	d := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if img.NRGBAAt(x, y).A >= 128 {
				d[y*w+x] = inf
			}
		}
	}
	get := func(x, y int) float64 {
		if x < 0 || y < 0 || x >= w || y >= h {
			return 0
		}
		return d[y*w+x]
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if d[i] == 0 {
				continue
			}
			v := d[i]
			v = math.Min(v, get(x-1, y)+1)
			v = math.Min(v, get(x, y-1)+1)
			v = math.Min(v, get(x-1, y-1)+1.4142)
			v = math.Min(v, get(x+1, y-1)+1.4142)
			d[i] = v
		}
	}
	for y := h - 1; y >= 0; y-- {
		for x := w - 1; x >= 0; x-- {
			i := y*w + x
			if d[i] == 0 {
				continue
			}
			v := d[i]
			v = math.Min(v, get(x+1, y)+1)
			v = math.Min(v, get(x, y+1)+1)
			v = math.Min(v, get(x+1, y+1)+1.4142)
			v = math.Min(v, get(x-1, y+1)+1.4142)
			d[i] = v
		}
	}
	oy, oh := float64(opaque.Min.Y), float64(opaque.Dy())
	for y := 0; y < h; y++ {
		zone := clampF(((float64(y)-oy)/oh-hdFeatherTop)/hdFeatherRmp, 0, 1)
		if zone == 0 {
			continue
		}
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			if c.A == 0 {
				continue
			}
			fade := clampF(d[y*w+x]/depth, 0, 1)
			fade = fade*zone + (1 - zone)
			c.A = clamp255(float64(c.A) * fade)
			img.SetNRGBA(x, y, c)
		}
	}
}
