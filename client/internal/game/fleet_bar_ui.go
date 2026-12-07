package game

// Barre « Flotte 1 / 2 / 3 » de la vue mer (07/12/2026) : montre où est
// chaque flotte et choisit celle qui reçoit les ordres en mer (déplacement,
// Retour au port, passages). Un tap sur une flotte en mer la choisit et
// centre la vue sur elle (fleet_dispatch.go).

import (
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	fleetBarX, fleetBarY = 14.0, 82.0
	fleetBarW, fleetBarH = 190.0, 46.0
	fleetBarGap          = 6.0
)

// fleetBarRow : rectangle de la ligne i.
func fleetBarRow(i int) (x, y, w, h float64) {
	return fleetBarX, fleetBarY + float64(i)*(fleetBarH+fleetBarGap), fleetBarW, fleetBarH
}

// fleetBarIndexAt : ligne sous (mx, my), ou -1.
func (g *Game) fleetBarIndexAt(mx, my float64) int {
	for i := range g.orderedFleets() {
		x, y, w, h := fleetBarRow(i)
		if mx >= x && mx <= x+w && my >= y && my <= y+h {
			return i
		}
	}
	return -1
}

func (g *Game) drawFleetBar(screen *ebiten.Image) {
	fleets := g.orderedFleets()
	sel := g.commandFleet()
	for i, f := range fleets {
		x, y, w, h := fleetBarRow(i)
		locked := !g.fleetUsable(f)
		atSea := !shipDocked(f) && len(f.Ships) > 0
		selected := sel != nil && sel.ID == f.ID

		fillRoundRect(screen, x+1, y+3, w, h, 10, color.NRGBA{0, 0, 0, 80})
		fillRoundRect(screen, x, y, w, h, 10, themePanel)
		drawCard(screen, x, y, w, h, selected)

		// Pastille d'état : verte au port, dorée en mer, grise si verrouillée.
		dot := color.Color(themeGreen)
		sub := "Au port"
		switch {
		case locked:
			dot, sub = color.NRGBA{120, 110, 95, 255}, "Verrouillée"
		case len(f.Ships) == 0:
			dot, sub = color.NRGBA{120, 110, 95, 255}, "Vide"
		case atSea:
			dot, sub = themeGold, fleetStateLabel(*f)
		}
		fillRoundRect(screen, x+12, y+h/2-5, 10, 10, 5, dot)

		nameClr := color.Color(themeText)
		if locked {
			nameClr = themeMuted
		}
		drawLabel(screen, f.Name, x+30, y+6, 14, true, nameClr)
		drawLabel(screen, ellipsize(sub, bodyFace(12, false), w-40), x+30, y+26, 12, false, themeMuted)
	}
}

// fleetBarClick : gère un appui sur la barre. Renvoie vrai si l'appui est pour elle.
func (g *Game) fleetBarClick(mx, my float64) bool {
	i := g.fleetBarIndexAt(mx, my)
	if i < 0 {
		return false
	}
	f := g.orderedFleets()[i]
	switch {
	case !g.fleetUsable(f):
		g.showToast(f.Name + " : " + fleetLockHint(fleetNumber(f)) + ".")
	case len(f.Ships) == 0:
		g.showToast(f.Name + " est vide : ajoute-lui des navires depuis le menu Flotte.")
	case shipDocked(f):
		g.showToast(f.Name + " est au port : elle partira toute seule à ta prochaine attaque.")
	default:
		g.selectSeaFleet(f.ID.String())
		g.clearSeaNavMarker()
		g.setOceanView(f.InOcean())
		g.camX, g.camY = f.Ships[0].X, f.Ships[0].Y
	}
	return true
}

// fleetBarVisible : la barre s'affiche dès qu'il y a au moins une flotte.
func (g *Game) fleetBarVisible() bool {
	return g.state == StateWorldMap && len(g.orderedFleets()) > 0
}
