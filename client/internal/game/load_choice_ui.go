package game

import (
	"fmt"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/hajimehoshi/ebiten/v2"
)

// Chargement de la cale accepté pour le butin (surcharge possible, avec un
// malus de vitesse au retour : jusqu'à -80 % à 150 %).
var loadChoices = []struct {
	pct   int
	label string
	hint  string
}{
	{100, "Léger", "Ce qui rentre dans la cale, vitesse normale."},
	{125, "Chargé", "Jusqu'à +25 % de butin, jusqu'à -40 % de vitesse au retour."},
	{150, "À ras bord", "Jusqu'à +50 % de butin, jusqu'à -80 % de vitesse au retour."},
}

func normalizeLoad(v int) int {
	switch {
	case v >= 150:
		return 150
	case v >= 125:
		return 125
	default:
		return 100
	}
}

// fleetLoadPct : dernier chargement choisi pour une flotte.
func (g *Game) fleetLoadPct(fleetID string) int {
	if g.player != nil && len(g.player.Islands) > 0 {
		for _, f := range g.player.Islands[0].Fleets {
			if f.ID.String() == fleetID {
				return normalizeLoad(f.LoadPct)
			}
		}
	}
	return 100
}

// drawLoadSelector : les trois boutons de chargement + l'explication.
// Renvoie la hauteur occupée.
func (g *Game) drawLoadSelector(screen *ebiten.Image, x, y, w float64) float64 {
	g.ui.LoadChoice = normalizeLoad(g.ui.LoadChoice)
	drawLabel(screen, "Chargement de la cale", x, y, 13, true, themeGold)
	gap := 8.0
	bw := (w - 2*gap) / 3
	bh := 32.0
	by := y + 22
	click := isMouseJustPressed(ebiten.MouseButtonLeft)
	hint := ""
	for i, c := range loadChoices {
		bx := x + float64(i)*(bw+gap)
		kind := btnSecondary
		if c.pct == g.ui.LoadChoice {
			kind = btnPrimary
			hint = c.hint
		}
		drawButton(screen, bx, by, bw, bh, fmt.Sprintf("%s %d %%", c.label, c.pct), kind)
		if click && isHovered(bx, by, bw, bh) {
			g.ui.LoadChoice = c.pct
		}
	}
	drawLabel(screen, hint, x, by+bh+8, 12, false, themeMuted)
	return 22 + bh + 8 + 18
}

// overloadLabel : « Surchargée · -40 % vitesse » si la cale dépasse 100 %.
func overloadLabel(f *domain.Fleet) string {
	if f == nil || f.CargoCapacity <= 0 || f.CargoUsed <= f.CargoCapacity {
		return ""
	}
	over := (f.CargoUsed/f.CargoCapacity - 1) / 0.5
	if over > 1 {
		over = 1
	}
	return fmt.Sprintf("Surchargée · -%.0f %% vitesse", 80*over)
}
