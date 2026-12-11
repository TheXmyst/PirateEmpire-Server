package game

import (
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// =============================================================================
//  DÉFILEMENT DES LISTES  (ui_scroll.go)
// =============================================================================
//
// Une seule façon de faire défiler une liste, partout :
//   - Draw appelle scrollRegion(&offset, x, y, w, h, hauteurContenu) : la zone
//     est enregistrée, le décalage est borné et une barre apparaît sur le côté
//     quand le contenu dépasse ;
//   - au début de l'Update suivant, la molette (PC) ou le doigt (téléphone,
//     pixel pour pixel) fait défiler la zone sous le pointeur. La zone dessinée
//     en dernier (la fenêtre du dessus) passe en premier.
//
// Comme l'entrée est lue dans Update et pas dans Draw, rien n'est perdu ni
// compté deux fois quand le jeu fait plus de mises à jour que d'images.
// =============================================================================

const (
	scrollWheelStep = 48.0 // pixels par cran de molette
	scrollBarW      = 5.0
)

type scrollZone struct {
	off            *float64
	x, y, w, h     float64
	contentH       float64
	offX           *float64 // zone qui défile aussi à l'horizontale (sinon nil)
	contentW       float64
	blocksOnly     bool // fenêtre qui arrête le défilement des zones en dessous
	blockX, blockY float64
	blockW, blockH float64
}

var (
	scrollZonesDrawing []scrollZone // zones de l'image en cours de dessin
	scrollZonesActive  []scrollZone // zones de la dernière image dessinée
	scrollConsumed     bool         // la molette / le doigt a déjà servi cette mise à jour
)

func beginScrollZones() { scrollZonesDrawing = scrollZonesDrawing[:0] }

func endScrollZones() {
	scrollZonesActive = append(scrollZonesActive[:0], scrollZonesDrawing...)
}

// scrollMax : décalage maximum pour un contenu de hauteur contentH dans h.
func scrollMax(h, contentH float64) float64 { return math.Max(0, contentH-h) }

// scrollRegion enregistre une zone qui défile, borne son décalage et dessine
// la barre de défilement si le contenu dépasse. À appeler pendant Draw.
func scrollRegion(screen *ebiten.Image, off *float64, x, y, w, h, contentH float64) {
	if off == nil || h <= 0 {
		return
	}
	maxOff := scrollMax(h, contentH)
	if *off > maxOff {
		*off = maxOff
	}
	if *off < 0 {
		*off = 0
	}
	scrollZonesDrawing = append(scrollZonesDrawing, scrollZone{off: off, x: x, y: y, w: w, h: h, contentH: contentH})
	if screen != nil && maxOff > 0 {
		drawScrollBar(screen, x+w-scrollBarW-3, y+4, h-8, h, contentH, *off)
	}
}

// scrollRegion2D : comme scrollRegion, mais le contenu peut aussi dépasser
// en largeur (contentW). Le doigt fait défiler dans les deux sens ; sur PC,
// la molette fait défiler à la verticale s'il y a de quoi, sinon à
// l'horizontale (Maj + molette : toujours à l'horizontale).
func scrollRegion2D(screen *ebiten.Image, offX, offY *float64, x, y, w, h, contentW, contentH float64) {
	if offX == nil || offY == nil || h <= 0 || w <= 0 {
		return
	}
	*offY = math.Max(0, math.Min(scrollMax(h, contentH), *offY))
	maxX := scrollMax(w, contentW)
	*offX = math.Max(0, math.Min(maxX, *offX))
	scrollZonesDrawing = append(scrollZonesDrawing, scrollZone{off: offY, offX: offX, x: x, y: y, w: w, h: h, contentH: contentH, contentW: contentW})
	if screen == nil {
		return
	}
	if scrollMax(h, contentH) > 0 {
		drawScrollBar(screen, x+w-scrollBarW-3, y+4, h-8, h, contentH, *offY)
	}
	if maxX > 0 {
		drawScrollBarH(screen, x+4, y+h-scrollBarW-3, w-8, w, contentW, *offX)
	}
}

func drawScrollBarH(screen *ebiten.Image, x, y, trackW, viewW, contentW, off float64) {
	fillRoundRect(screen, x, y, trackW, scrollBarW, scrollBarW/2, withAlpha(themeGoldDim, 0.35))
	barW := math.Max(28, trackW*viewW/contentW)
	maxOff := scrollMax(viewW, contentW)
	bx := x
	if maxOff > 0 {
		bx += (trackW - barW) * (off / maxOff)
	}
	fillRoundRect(screen, bx, y, barW, scrollBarW, scrollBarW/2, themeGold)
}

// scrollBlocker : une fenêtre (x, y, w, h) qui empêche de faire défiler les
// listes dessinées en dessous d'elle. À appeler pendant Draw, avant les
// scrollRegion de cette fenêtre.
func scrollBlocker(x, y, w, h float64) {
	scrollZonesDrawing = append(scrollZonesDrawing, scrollZone{blocksOnly: true, blockX: x, blockY: y, blockW: w, blockH: h})
}

func drawScrollBar(screen *ebiten.Image, x, y, trackH, viewH, contentH, off float64) {
	fillRoundRect(screen, x, y, scrollBarW, trackH, scrollBarW/2, withAlpha(themeGoldDim, 0.35))
	barH := math.Max(28, trackH*viewH/contentH)
	maxOff := scrollMax(viewH, contentH)
	by := y
	if maxOff > 0 {
		by += (trackH - barH) * (off / maxOff)
	}
	fillRoundRect(screen, x, by, scrollBarW, barH, scrollBarW/2, themeGold)
}

// applyScrollZones : début d'Update, la molette ou le doigt fait défiler la
// zone sous le pointeur.
func applyScrollZones() {
	scrollConsumed = false
	if pointerCaptured {
		scrollConsumed = true // fenêtre Réglages ouverte
		return
	}
	var px, py, delta, deltaX float64
	wheelX := false // molette d'une souris : peut basculer à l'horizontale
	p := &pointer
	if p.usingTouch {
		if !p.primaryActive || !p.moved || p.multi || !p.dragScrolls || (p.scrollDY == 0 && p.scrollDX == 0) {
			return
		}
		// Le doigt monte (dy < 0) : le contenu monte, on descend dans la liste.
		px, py, delta, deltaX = float64(p.startX), float64(p.startY), -p.scrollDY, -p.scrollDX
	} else {
		wx, wy := ebiten.Wheel()
		if wy == 0 && wx == 0 {
			return
		}
		if ebiten.IsKeyPressed(ebiten.KeyShift) {
			wx, wy = wx+wy, 0
		}
		mx, my := ebiten.CursorPosition()
		px, py, delta, deltaX = float64(mx), float64(my), -wy*scrollWheelStep, -wx*scrollWheelStep
		wheelX = true
	}
	for i := len(scrollZonesActive) - 1; i >= 0; i-- {
		z := scrollZonesActive[i]
		if z.blocksOnly {
			if px >= z.blockX && px <= z.blockX+z.blockW && py >= z.blockY && py <= z.blockY+z.blockH {
				scrollConsumed = true
				return
			}
			continue
		}
		if px < z.x || px > z.x+z.w || py < z.y || py > z.y+z.h {
			continue
		}
		if z.offX != nil {
			maxY, maxX := scrollMax(z.h, z.contentH), scrollMax(z.w, z.contentW)
			dy, dx := delta, deltaX
			if wheelX && maxY <= 0 && dx == 0 {
				dy, dx = 0, dy // rien à faire défiler en hauteur : la molette va sur le côté
			}
			*z.off = math.Max(0, math.Min(maxY, *z.off+dy))
			*z.offX = math.Max(0, math.Min(maxX, *z.offX+dx))
			scrollConsumed = true
			return
		}
		if delta == 0 {
			// Geste purement horizontal sur une liste verticale : rien à faire,
			// et on ne fait pas défiler ce qu'il y a derrière.
			scrollConsumed = true
			return
		}
		maxOff := scrollMax(z.h, z.contentH)
		if maxOff <= 0 {
			// Rien à faire défiler ici, mais la zone est sous le pointeur :
			// on ne fait pas défiler ce qu'il y a derrière.
			scrollConsumed = true
			return
		}
		v := *z.off + delta
		*z.off = math.Max(0, math.Min(maxOff, v))
		scrollConsumed = true
		return
	}
}

// clipTo : une vue de l'écran limitée au rectangle (x, y, w, h). Ce qui est
// dessiné dedans et dépasse est coupé net.
func clipTo(screen *ebiten.Image, x, y, w, h float64) *ebiten.Image {
	r := image.Rect(int(x), int(y), int(x+w), int(y+h)).Intersect(screen.Bounds())
	return screen.SubImage(r).(*ebiten.Image)
}
