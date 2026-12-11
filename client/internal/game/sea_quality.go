package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

// sea_quality.go : garder la mer fluide sur les appareils modestes (tablettes
// d'entrée de gamme...).
//
//   - Qualité « Économie » (Réglages) : l'eau passe de 4 couches à 1, sans
//     reflets du soleil, moutons d'écume, halo, ombres de nuages, vignette ni
//     ombres des navires, et avec moins de sillages.
//   - « Mer en résolution réduite » : la mer (eau, îles, navires) est dessinée
//     à 75 % de la taille de l'écran puis agrandie ; les étiquettes et les
//     fenêtres restent nettes, dessinées en taille réelle.
//   - « Auto » (par défaut) : tout en qualité haute, et si le jeu tombe sous
//     seaAutoMinFPS images/s en mer pendant quelques secondes, il passe en
//     Économie, puis si ça ne suffit pas, en résolution réduite.
//
// Allègements valables pour tout le monde (sans rien changer à l'image) :
// tuiles d'eau regroupées quand on dézoome, reflets calculés une fois par
// image, étiquettes en bois gardées en mémoire.

const (
	seaAutoMinFPS  = 40.0
	seaAutoWarmup  = 4 * time.Second // on laisse le jeu se stabiliser
	seaAutoLowTime = 5 * time.Second // temps passé trop bas avant d'alléger
	seaLowResScale = 0.75
)

// seaAutoState : où en est le mode Auto pendant cette partie (pas gardé :
// on refait l'essai à chaque lancement).
type seaAutoState struct {
	level    int // 0 qualité haute, 1 Économie, 2 Économie + résolution réduite
	since    time.Time
	lowSince time.Time
	lastSeen time.Time
}

var seaAuto seaAutoState

func (a *seaAutoState) reset() { *a = seaAutoState{} }

// seaEco : effets réduits ?
func seaEco() bool {
	return settings.Quality == qualityEco || (settings.Quality == qualityAuto && seaAuto.level >= 1)
}

// seaLowRes : mer dessinée en résolution réduite ?
func seaLowRes() bool {
	return settings.LowRes || (settings.Quality == qualityAuto && seaAuto.level >= 2)
}

// seaAutoNote : petit texte de la fenêtre Réglages quand Auto a allégé la mer.
func seaAutoNote() string {
	if settings.Quality != qualityAuto {
		return ""
	}
	switch seaAuto.level {
	case 1:
		return "Auto : Économie en ce moment"
	case 2:
		return "Auto : Économie + résolution réduite"
	}
	return ""
}

// updateSeaAutoQuality : appelé à chaque mise à jour quand la mer est affichée.
func (g *Game) updateSeaAutoQuality() {
	a := &seaAuto
	if settings.Quality != qualityAuto || a.level >= 2 {
		return
	}
	now := time.Now()
	if a.lastSeen.IsZero() || now.Sub(a.lastSeen) > time.Second {
		// On (re)vient en mer : on attend que le jeu se stabilise.
		a.since, a.lowSince = now, time.Time{}
	}
	a.lastSeen = now
	if now.Sub(a.since) < seaAutoWarmup {
		return
	}
	if ebiten.ActualFPS() >= seaAutoMinFPS {
		a.lowSince = time.Time{}
		return
	}
	if a.lowSince.IsZero() {
		a.lowSince = now
		return
	}
	if now.Sub(a.lowSince) < seaAutoLowTime {
		return
	}
	a.level++
	a.since, a.lowSince = now, time.Time{}
	if a.level == 1 {
		g.showToast("Mer allégée pour plus de fluidité (Réglages › Qualité graphique)")
	} else {
		g.showToast("Mer en résolution réduite pour plus de fluidité")
	}
}

// ---------------------------------------------------------------------------
// Résolution réduite : image intermédiaire de la mer.

func (s *seaGfx) lowResBuffer(w, h int) *ebiten.Image {
	if s.lowBuf != nil {
		b := s.lowBuf.Bounds()
		if b.Dx() == w && b.Dy() == h {
			s.lowBuf.Clear()
			return s.lowBuf
		}
		s.lowBuf.Deallocate()
	}
	s.lowBuf = ebiten.NewImage(w, h)
	return s.lowBuf
}

// ---------------------------------------------------------------------------
// Tuiles d'eau regroupées : quand on dézoome, une tuile de 256 px ne fait plus
// que quelques dizaines de pixels à l'écran et il faut des centaines de dessins
// pour couvrir l'écran. On prépare une fois une image de 4×4 tuiles : 16 fois
// moins de dessins, même image.

const seaRepN = 4

func (s *seaGfx) repeated(tile *ebiten.Image) *ebiten.Image {
	if r, ok := s.rep[tile]; ok {
		return r
	}
	if s.rep == nil {
		s.rep = map[*ebiten.Image]*ebiten.Image{}
	}
	const n = seaRepN
	img := ebiten.NewImage(n*256+2, n*256+2)
	op := &ebiten.DrawImageOptions{}
	// Une tuile de plus tout autour : la bordure d'un pixel est la suite de
	// l'eau, donc pas de couture entre deux grandes tuiles.
	for j := -1; j <= n; j++ {
		for i := -1; i <= n; i++ {
			op.GeoM.Reset()
			op.GeoM.Translate(float64(1+i*256), float64(1+j*256))
			img.DrawImage(tile, op)
		}
	}
	r := img.SubImage(image.Rect(1, 1, n*256+1, n*256+1)).(*ebiten.Image)
	s.rep[tile] = r
	return r
}

// ---------------------------------------------------------------------------
// Étiquettes en bois gardées en mémoire : le cadre et les textes ne changent
// presque jamais, on ne les redessine que quand ils changent.

type seaPlaqueImg struct {
	img  *ebiten.Image
	w, h float64
}

const seaPlaquePad = 4 // marge pour l'ombre portée

func (g *Game) seaPlaqueCached(l seaLabel) seaPlaqueImg {
	var ar, ag, ab, aa, tr, tg, tb uint32
	if l.accent != nil {
		ar, ag, ab, aa = l.accent.RGBA()
	}
	if l.titleColor != nil {
		tr, tg, tb, _ = l.titleColor.RGBA()
	}
	var br, bg, bb uint32
	if l.badgeColor != nil {
		br, bg, bb, _ = l.badgeColor.RGBA()
	}
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%d,%d,%d,%d\x00%d,%d,%d\x00%.2f\x00%s\x00%v\x00%v\x00%s\x00%d,%d,%d",
		l.title, l.sub, l.stars, ar, ag, ab, aa, tr, tg, tb, settings.TextScale, settings.Font, settings.PirateTitles,
		l.compact, l.badge, br, bg, bb)
	if p, ok := g.sea.plaques[key]; ok {
		return p
	}
	if g.sea.plaques == nil || len(g.sea.plaques) > 300 {
		for _, p := range g.sea.plaques {
			p.img.Deallocate()
		}
		g.sea.plaques = map[string]seaPlaqueImg{}
	}
	w, h := seaPlaqueSize(l)
	img := ebiten.NewImage(int(math.Ceil(w))+seaPlaquePad*2, int(math.Ceil(h))+seaPlaquePad*2)
	drawSeaPlaqueAt(img, l, seaPlaquePad, seaPlaquePad, w, h)
	p := seaPlaqueImg{img: img, w: w, h: h}
	g.sea.plaques[key] = p
	return p
}

// seaPlaqueSize : largeur et hauteur du cadre d'une étiquette.
func seaPlaqueSize(l seaLabel) (float64, float64) {
	if l.compact {
		return seaPillSize(l)
	}
	tf, sf := bodyFace(12, true), bodyFace(11, false)
	w1 := textWidth(l.title, tf)
	w2 := 0.0
	if l.sub != "" {
		w2 = textWidth(l.sub, sf)
		if l.stars > 0 {
			w2 += 6 + float64(l.stars)*10
		}
	}
	h := 20.0
	if l.sub != "" {
		h = 34
	}
	return math.Max(w1, w2) + 18, h
}

// drawSeaPlaqueAt : le cadre bois et or et ses textes, coin haut gauche en (bx, by).
func drawSeaPlaqueAt(dst *ebiten.Image, l seaLabel, bx, by, w, h float64) {
	if l.compact {
		drawSeaPillAt(dst, l, bx, by, w, h)
		return
	}
	tf, sf := bodyFace(12, true), bodyFace(11, false)
	cx := bx + w/2
	accent := l.accent
	if accent == nil {
		accent = color.NRGBA{201, 154, 69, 255}
	}
	fillRoundRect(dst, bx+2, by+3, w, h, 5, color.NRGBA{0, 0, 0, 90})
	fillRoundRect(dst, bx, by, w, h, 5, color.NRGBA{59, 39, 22, 255})
	strokeRoundRect(dst, bx, by, w, h, 5, 1.2, accent)
	var titleClr color.Color = color.NRGBA{243, 220, 160, 255}
	if l.titleColor != nil {
		titleClr = l.titleColor
	}
	drawText(dst, l.title, tf, cx, by+3, titleClr, alignCenter)
	if l.sub != "" {
		if l.stars > 0 {
			w2 := textWidth(l.sub, sf) + 6 + float64(l.stars)*10
			sx := cx - w2/2
			drawText(dst, l.sub, sf, sx, by+18, color.NRGBA{199, 180, 141, 255}, alignLeft)
			// étoiles pleines seulement : jusqu'à 9 paliers (07/12/2026)
			drawStars(dst, sx+textWidth(l.sub, sf)+6, by+25, l.stars, l.stars, 4, false)
		} else {
			drawText(dst, l.sub, sf, cx, by+18, color.NRGBA{199, 180, 141, 255}, alignCenter)
		}
	}
}

// ---------- pastilles compactes (11/12/2026) ----------

// seaPillFaces : polices de la pastille (nom, badge).
func seaPillFaces() (text.Face, text.Face) { return bodyFace(10, true), bodyFace(9, true) }

// seaPillSize : une ligne, badge + nom, fond sombre translucide.
func seaPillSize(l seaLabel) (float64, float64) {
	tf, bf := seaPillFaces()
	w := textWidth(l.title, tf) + 10
	if l.badge != "" {
		w += math.Max(14, textWidth(l.badge, bf)+7) + 4
	}
	return w, 16
}

// drawSeaPillAt : la pastille, coin haut gauche en (bx, by).
func drawSeaPillAt(dst *ebiten.Image, l seaLabel, bx, by, w, h float64) {
	tf, bf := seaPillFaces()
	fillRoundRect(dst, bx, by, w, h, h/2, color.NRGBA{30, 20, 12, 175})
	x := bx + 5
	if l.badge != "" {
		bw := math.Max(14, textWidth(l.badge, bf)+7)
		bc := l.badgeColor
		if bc == nil {
			bc = color.NRGBA{176, 128, 40, 255}
		}
		fillRoundRect(dst, bx+2, by+2, bw, h-4, (h-4)/2, bc)
		drawText(dst, l.badge, bf, bx+2+bw/2, by+2.5, color.NRGBA{255, 246, 225, 255}, alignCenter)
		x = bx + 2 + bw + 4
	}
	var clr color.Color = color.NRGBA{243, 225, 180, 255}
	if l.titleColor != nil {
		clr = l.titleColor
	}
	drawText(dst, l.title, tf, x, by+2, clr, alignLeft)
}

// seaDeclutter : étiquettes à dessiner, sans chevauchement. Quand deux se
// recouvrent, la plus importante (prio) reste ; les autres navires gardent
// leur dessin, seule l'étiquette disparaît. Ordre de dessin : les plus
// importantes en dernier (au-dessus).
func (g *Game) seaDeclutter(labels []seaLabel) []seaLabel {
	W, H := float64(g.screenWidth), float64(g.screenHeight)
	type box struct{ x0, y0, x1, y1 float64 }
	idx := make([]int, 0, len(labels))
	for i, l := range labels {
		if l.y < -40 || l.y > H+60 || l.x < -150 || l.x > W+150 {
			continue
		}
		idx = append(idx, i)
	}
	sort.SliceStable(idx, func(a, b int) bool { return labels[idx[a]].prio > labels[idx[b]].prio })
	var placed []box
	var keep []int
	for _, i := range idx {
		l := labels[i]
		w, h := seaPlaqueSize(l)
		b := box{l.x - w/2 - 2, l.y - h - 2, l.x + w/2 + 2, l.y + 2}
		hit := false
		for _, p := range placed {
			if b.x0 < p.x1 && b.x1 > p.x0 && b.y0 < p.y1 && b.y1 > p.y0 {
				hit = true
				break
			}
		}
		if hit && l.prio < seaPrioHovered {
			continue
		}
		placed = append(placed, b)
		keep = append(keep, i)
	}
	out := make([]seaLabel, len(keep))
	for k := range keep {
		out[len(keep)-1-k] = labels[keep[k]]
	}
	return out
}
