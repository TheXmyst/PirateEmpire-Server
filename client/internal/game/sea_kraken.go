package game

// Ennemis d'élite en mer (11/12/2026) : le Kraken animé dessiné par Kevin
// (planche IA, 32 images : il sort de l'eau, rugit, replonge). Les trois
// niveaux d'élite (I, II, III) utilisent ce même dessin, plus gros à chaque
// niveau. Planche : resources/sea/v3d/kraken.png, 8 x 4 images de 272 x 184,
// ligne d'eau à y = 176 (même ancrage que les navires).

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
)

const (
	krakenFrameW, krakenFrameH = 272, 184
	krakenAncX, krakenAncY     = 136.0, 176.0
	krakenFPS                  = 11.0
)

// krakenScale : taille selon le niveau d'élite (x la taille d'un navire).
func krakenScale(level int) float64 {
	switch level {
	case 3:
		return 1.6
	case 2:
		return 1.3
	}
	return 1.05
}

// krakenLabelUp : hauteur de l'étiquette au-dessus du Kraken (unités de mer).
func krakenLabelUp(level int) float64 {
	return (krakenAncY*krakenScale(level)*seaShipK + 14) * seaWS
}

func loadKrakenFrames(path string) []*ebiten.Image {
	atlas := loadImage(path)
	if atlas == nil {
		return nil
	}
	var out []*ebiten.Image
	for i := 0; i < 32; i++ {
		x, y := (i%8)*krakenFrameW, (i/8)*krakenFrameH
		out = append(out, atlas.SubImage(image.Rect(x, y, x+krakenFrameW, y+krakenFrameH)).(*ebiten.Image))
	}
	return out
}

// seaKraken : le Kraken animé en (x, y), avec un remous sombre dessous.
func (g *Game) seaKraken(dst *ebiten.Image, items *[]seaItem, x, y float64, level int, hover bool, t float64) {
	s := &g.sea
	k := g.camZoom * seaWS * seaShipK * krakenScale(level)
	// Chaque Kraken a son propre décalage dans l'animation.
	phase := math.Mod(math.Abs(x*0.37+y*0.73), 32)
	frame := s.kraken[int(t*krakenFPS+phase)%len(s.kraken)]
	*items = append(*items, seaItem{y: y, draw: func() {
		sx, sy := g.seaToScreen(x, y)
		// Remous : eau plus sombre et anneau rouge (élite).
		s.ellipse(dst, sx, sy, 100*k, 30*k, 0.05, 0.12, 0.16, 1, 0.35)
		if hover {
			n := float64(s.ringOutline.Bounds().Dx())
			rop := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
			rop.GeoM.Translate(-n/2, -n/2)
			rop.GeoM.Scale(230*k/n, 70*k/n)
			rop.GeoM.Translate(sx, sy+2)
			rop.ColorScale.Scale(0.89*0.9, 0.71*0.9, 0.33*0.9, 0.9)
			dst.DrawImage(s.ringOutline, rop)
		}
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		op.GeoM.Translate(-krakenAncX, -krakenAncY)
		op.GeoM.Scale(k, k)
		op.GeoM.Translate(sx, sy)
		dst.DrawImage(frame, op)
	}})
}

var (
	eliteTitle  = color.NRGBA{236, 120, 255, 255}
	eliteAccent = color.NRGBA{170, 70, 220, 255}
)

func romanLevel(n int) string {
	switch n {
	case 1:
		return "I"
	case 2:
		return "II"
	case 3:
		return "III"
	}
	return fmt.Sprint(n)
}

// eliteLabel : plaque d'une élite (nom violet, niveau, capitaine aux commandes).
// full : cadre complet (survol ou zoom proche) ; sinon pastille compacte
// avec le niveau en chiffres romains (11/12/2026).
func (g *Game) eliteLabel(target domain.PveTarget, lx, ly float64, full bool) seaLabel {
	sub := "Élite " + romanLevel(target.EliteLevel)
	if target.Captain != nil && target.Captain.Name != "" {
		sub += " · " + target.Captain.Name
	}
	l := seaLabel{x: lx, y: ly, title: target.Name, sub: sub, titleColor: eliteTitle, accent: eliteAccent, stars: target.EliteLevel, prio: seaPrioElite}
	hover := g.ui.HoverPveTarget == target.ID && !g.IsModalOpen()
	if hover {
		l.prio = seaPrioHovered
		l.extra = func(dst *ebiten.Image, cx, top float64) { g.seaDangerRating(dst, target, cx, top+6) }
	}
	if !full {
		l.compact, l.badge, l.badgeColor = true, romanLevel(target.EliteLevel), eliteAccent
	}
	return l
}

// eliteItemNames : objets que lâchent les élites (nom au singulier, pluriel).
var eliteItemNames = map[string][2]string{
	"mat_kraken_tear":     {"Larme de Kraken", "Larmes de Kraken"},
	"mat_leviathan_heart": {"Cœur de Léviathan", "Cœurs de Léviathan"},
}

// eliteDropText : « 6 Larmes de Kraken, 6 fragments de John » (rapport).
func eliteDropText(rep *domain.FleetCombatReport) string {
	var parts []string
	for _, id := range []string{"mat_kraken_tear", "mat_leviathan_heart"} {
		n := rep.Items[id]
		if n <= 0 {
			continue
		}
		name := eliteItemNames[id][1]
		if n == 1 {
			name = eliteItemNames[id][0]
		}
		parts = append(parts, fmt.Sprintf("%d %s", n, name))
	}
	// Pièces d'équipement (et tout autre objet), avec leur nom.
	var others []string
	for id, n := range rep.Items {
		if _, known := eliteItemNames[id]; known || n <= 0 {
			continue
		}
		name := rep.ItemNames[id]
		if name == "" {
			name = id
		}
		if n > 1 {
			name = fmt.Sprintf("%d x %s", n, name)
		}
		others = append(others, name)
	}
	sort.Strings(others)
	parts = append(others, parts...)
	if rep.Shards > 0 {
		who := rep.ShardsName
		if who == "" {
			who = "capitaine de la semaine"
		}
		parts = append(parts, fmt.Sprintf("%d fragment%s de %s", rep.Shards, map[bool]string{true: "s"}[rep.Shards > 1], who))
	}
	return strings.Join(parts, ", ")
}
