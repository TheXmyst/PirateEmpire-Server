package game

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
)

// Tuiles de récompense communes à la Boutique (calendrier, passe, offres) :
// l'icône peinte sur son fond de rareté, la quantité en petite pastille dans
// le coin, et le nom complet en bulle au survol (PC) ou au toucher (mobile).

// tipSpot : une zone qui affiche une bulle d'aide.
type tipSpot struct {
	r    hudRect
	text string
}

// grantName : le nom court d'une récompense, sans la quantité.
// Les cases sont étroites : « Caisse de bois (5 k) » devient « Bois 5 k »
// (le nom complet reste dans la bulle).
func grantName(l client.GrantLine) string {
	label := l.Label
	for _, r := range grantShortNames {
		label = strings.Replace(label, r[0], r[1], 1)
	}
	label = strings.NewReplacer("(", "", ")", "").Replace(label)
	return strings.TrimSpace(label)
}

var grantShortNames = [][2]string{
	{"Caisse de bois", "Bois"}, {"Caisse de pierre", "Pierre"}, {"Coffret d'or", "Or"},
	{"Tonneau de rhum", "Rhum"}, {"Bourse de perles", "Perles"},
	{"Boost de production", "Boost"}, {"Bouclier de paix", "Bouclier"},
	{"Chantier naval", "Chantier"}, {"Accélérateur", "Accél."},
	{"Coffre d'équipement", "Coffre"}, {" garanti", ""},
	{"Tickets de recrutement", "Tickets"}, {"Ticket de recrutement", "Ticket"},
}

// grantTip : le texte complet d'une récompense (bulle d'aide).
func grantTip(l client.GrantLine) string {
	if l.Qty == 1 {
		return l.Label
	}
	return formatThousands(l.Qty) + " x " + l.Label
}

// qtyShort : 2 500 -> « 2,5 k », 12 -> « 12 ».
func qtyShort(q float64) string {
	switch {
	case q >= 1e6:
		return trimFloat(math.Round(q/1e5)/10) + " M"
	case q >= 10000:
		return trimFloat(math.Round(q/1000)) + " k"
	case q >= 1000:
		return trimFloat(math.Round(q/100)/10) + " k"
	}
	return fmt.Sprintf("%d", int(q))
}

// drawQtyBadge : la pastille « x3 » calée dans le coin bas droit de la tuile
// (x, y, size), assez petite pour ne pas cacher le dessin.
func drawQtyBadge(screen *ebiten.Image, s string, x, y, size float64) {
	fs := math.Max(11, math.Min(13, size*0.2))
	f := bodyFace(fs, true)
	bh := fs + 8
	bw := textWidth(s, f) + 10
	bx, by := x+size-bw-2, y+size-bh-2
	fillRoundRect(screen, bx, by, bw, bh, 7, color.RGBA{20, 13, 7, 225})
	strokeRoundRect(screen, bx, by, bw, bh, 7, 1, color.NRGBA{224, 176, 74, 110})
	drawText(screen, s, f, bx+bw/2, by+2, themeText, alignCenter)
}

// drawRewardTile : une récompense dans le carré (x, y, size).
func (g *Game) drawRewardTile(screen *ebiten.Image, l client.GrantLine, x, y, size float64) {
	if !drawItemTile(screen, grantIconKey(l), l.Rarity, x, y, size) {
		rar := l.Rarity
		if rar == "" {
			rar = "common"
		}
		drawRarityFrame(screen, rar, x, y, size)
		res := map[string]*ebiten.Image{
			"wood": g.iconWood, "stone": g.iconStone, "gold": g.iconGold, "rum": g.iconRum,
		}[l.Resource]
		switch {
		case res != nil:
			drawImgScaled(screen, res, x+size*0.16, y+size*0.16, size*0.68, size*0.68)
		case l.Resource == "coral_pearl":
			drawIcon(screen, "pearl", x+size/2, y+size/2, size*0.6, pearlColor)
		default:
			icon, clr := grantIcon(l)
			drawIcon(screen, icon, x+size/2, y+size/2, size*0.6, clr)
		}
	}
	if l.Qty > 1 {
		drawQtyBadge(screen, "x"+qtyShort(l.Qty), x, y, size)
	}
}

// rewardTileRects : place n tuiles centrées dans la zone (x, y, w), au plus
// perRow par rangée et au plus maxSize de côté. Renvoie aussi la hauteur prise.
func rewardTileRects(n, perRow int, x, y, w, maxSize, gap float64) ([]hudRect, float64) {
	if n <= 0 {
		return nil, 0
	}
	cols := n
	if cols > perRow {
		cols = perRow
	}
	size := math.Min(maxSize, (w-float64(cols-1)*gap)/float64(cols))
	rows := (n + cols - 1) / cols
	out := make([]hudRect, 0, n)
	for i := 0; i < n; i++ {
		row, col := i/cols, i%cols
		inRow := cols
		if row == rows-1 && n%cols != 0 {
			inRow = n % cols
		}
		rowW := float64(inRow)*size + float64(inRow-1)*gap
		rx := x + w/2 - rowW/2 + float64(col)*(size+gap)
		out = append(out, hudRect{rx, y + float64(row)*(size+gap), size, size})
	}
	return out, float64(rows)*size + float64(rows-1)*gap
}

// drawTipBubble : bulle d'aide sous la zone r, gardée dans l'écran.
func (g *Game) drawTipBubble(screen *ebiten.Image, s string, r hudRect) {
	f := bodyFace(14, true)
	maxW := math.Min(360, float64(g.screenWidth)-40)
	lines := wrapText(s, f, maxW)
	tw := 0.0
	for _, l := range lines {
		tw = math.Max(tw, textWidth(l, f))
	}
	bh := float64(len(lines))*lineH(19) + 10
	tx := math.Max(16, math.Min(r.x+r.w/2-tw/2, float64(g.screenWidth)-tw-16))
	ty := r.y + r.h + 6
	if ty+bh > float64(g.screenHeight)-8 {
		ty = r.y - bh - 6
	}
	fillRoundRect(screen, tx-8, ty, tw+16, bh, 8, themePanel)
	strokeRoundRect(screen, tx-8, ty, tw+16, bh, 8, 1.5, themeGoldDim)
	for i, l := range lines {
		drawText(screen, l, f, tx, ty+5+float64(i)*lineH(19), themeText, alignLeft)
	}
}
