package game

// Menu flotte : navire amiral, remplacer un navire, sortir un navire de la
// flotte, ajouter un navire du port (demande de Kevin, 04/12/2026).
// Le serveur vérifie tout (port, verrou, cargaison) : ici on affiche et on
// envoie la demande.

import (
	"fmt"
	"image/color"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
)

// fleetShipCardH : hauteur d'une carte navire (infos + bande d'actions).
const fleetShipCardH = 140.0

// isFlagship : ce navire est le navire amiral de la flotte.
func isFlagship(f *domain.Fleet, shipID uuid.UUID) bool {
	return f != nil && f.FlagshipShipID != nil && *f.FlagshipShipID == shipID
}

// Rectangles de la bande du bas d'une carte navire.
func fleetStripRects(x, y, w float64) (amiral, replace, leave hudRect) {
	by, bh := y+100, 32.0
	amiral = hudRect{x + 10, by, 200, bh}
	leave = hudRect{x + w - 10 - 180, by, 180, bh}
	replace = hudRect{leave.x - 10 - 140, by, 140, bh}
	return
}

func fleetAddShipRect(x, y float64) hudRect { return hudRect{x, y + 4, 300, 36} }

// freeShips : navires du port hors flotte, prêts.
func (g *Game) freeShips(f *domain.Fleet) []domain.Ship {
	var out []domain.Ship
	if g.player == nil || f == nil {
		return out
	}
	for _, isl := range g.player.Islands {
		if isl.ID != f.IslandID {
			continue
		}
		for _, s := range isl.Ships {
			if s.FleetID == nil && s.State != "UnderConstruction" && s.State != "Destroyed" && s.State != domain.ShipStateGuildHangar {
				out = append(out, s)
			}
		}
	}
	return out
}

func (g *Game) freeShipsAtPort(f *domain.Fleet) int { return len(g.freeShips(f)) }

func (g *Game) drawFleetShipStrip(screen *ebiten.Image, f *domain.Fleet, ship domain.Ship, hasCaptain bool, x, y, w float64, docked bool) {
	uiFillRect(screen, float32(x+10), float32(y+94), float32(w-20), 1, color.RGBA{120, 90, 50, 160}, vecAA)
	amiral, replace, leave := fleetStripRects(x, y, w)
	if isFlagship(f, ship.ID) {
		fillRoundRect(screen, amiral.x, amiral.y, amiral.w, amiral.h, 8, color.RGBA{120, 86, 24, 255})
		strokeRoundRect(screen, amiral.x, amiral.y, amiral.w, amiral.h, 8, 2, themeGold)
		drawText(screen, "NAVIRE AMIRAL", titleFace(15), amiral.x+amiral.w/2, amiral.y+7, themeGold, alignCenter)
	} else {
		kind := btnSecondary
		if !hasCaptain {
			kind = btnDisabled
		}
		drawButton(screen, amiral.x, amiral.y, amiral.w, amiral.h, "Nommer amiral", dockedKind(docked, kind))
	}
	drawButton(screen, replace.x, replace.y, replace.w, replace.h, "Remplacer", dockedKind(docked, btnSecondary))
	drawButton(screen, leave.x, leave.y, leave.w, leave.h, "Sortir de la flotte", dockedKind(docked, btnDanger))
}

// handleFleetShipStrip : clic sur la bande d'une carte navire. Vrai si le clic
// a été pris.
func (g *Game) handleFleetShipStrip(f *domain.Fleet, ship domain.Ship, x, y, w float64, docked bool, mx, my float64) bool {
	amiral, replace, leave := fleetStripRects(x, y, w)
	fid, sid := f.ID, ship.ID
	switch {
	case amiral.has(mx, my):
		if isFlagship(f, sid) {
			return true
		}
		if !docked {
			g.fleetAtSeaMessage()
			return true
		}
		if g.GetCaptainForShip(sid.String()) == nil {
			g.ui.FleetMessage = "Assigne d'abord un capitaine à ce navire pour en faire ton navire amiral"
			g.ui.FleetMessageErr = true
			return true
		}
		g.fleetAction(ship.Name+" est ton nouveau navire amiral", func() error { return g.api.SetFlagship(fid, sid) })
		return true
	case replace.has(mx, my):
		if !docked {
			g.fleetAtSeaMessage()
			return true
		}
		if g.freeShipsAtPort(f) == 0 {
			g.ui.FleetMessage = "Aucun navire libre au port : construis-en un au Chantier naval"
			g.ui.FleetMessageErr = true
			return true
		}
		g.openShipPicker(fid, &sid)
		return true
	case leave.has(mx, my):
		if !docked {
			g.fleetAtSeaMessage()
			return true
		}
		g.fleetAction(ship.Name+" est sorti de la flotte (il reste au port)", func() error { return g.api.RemoveShipFromFleet(fid, sid) })
		return true
	}
	return false
}

func (g *Game) openShipPicker(fleetID uuid.UUID, replace *uuid.UUID) {
	g.ui.ShowShipPicker = true
	g.ui.ShipPickerFleetID = fleetID
	g.ui.ShipPickerReplaceID = replace
	g.ui.ShipPickerScroll = 0
	g.ui.FleetMessage = ""
	// Le clic qui ouvre la fenêtre ne doit pas choisir un navire tout de suite.
	pointer.clickForDraw = false
}

func (g *Game) closeShipPicker() {
	g.ui.ShowShipPicker = false
	g.ui.ShipPickerReplaceID = nil
}

func (g *Game) pickerFleet() *domain.Fleet {
	if g.player == nil {
		return nil
	}
	for i := range g.player.Islands {
		for j := range g.player.Islands[i].Fleets {
			if g.player.Islands[i].Fleets[j].ID == g.ui.ShipPickerFleetID {
				return &g.player.Islands[i].Fleets[j]
			}
		}
	}
	return nil
}

// DrawShipPicker : liste des navires libres du port ; un clic sur « Choisir »
// ajoute le navire à la flotte ou remplace le navire choisi.
func (g *Game) DrawShipPicker(screen *ebiten.Image) {
	fleet := g.pickerFleet()
	if fleet == nil {
		g.closeShipPicker()
		return
	}
	w, h := float64(g.screenWidth), float64(g.screenHeight)
	mw, mh := 560.0, 440.0
	mx, my := w/2-mw/2, h/2-mh/2
	scrollBlocker(mx, my, mw, mh)
	uiFillRect(screen, 0, 0, float32(w), float32(h), color.RGBA{0, 0, 0, 170}, vecAA)
	fillRoundRect(screen, mx+4, my+4, mw-8, mh-8, 14, color.RGBA{38, 27, 18, 255})
	draw9Slice(screen, g, mx, my, mw, mh, 16)

	title := "Ajouter un navire à " + fleet.Name
	sub := "Choisis un navire libre du port."
	var replaced *domain.Ship
	if g.ui.ShipPickerReplaceID != nil {
		for i := range fleet.Ships {
			if fleet.Ships[i].ID == *g.ui.ShipPickerReplaceID {
				replaced = &fleet.Ships[i]
			}
		}
		if replaced != nil {
			title = "Remplacer " + replaced.Name
			sub = "Il retournera au port avec son capitaine et son équipage."
			if isFlagship(fleet, replaced.ID) {
				sub = "Le remplaçant deviendra ton navire amiral s'il a un capitaine."
			}
		}
	}
	drawText(screen, ellipsize(title, titleFace(22), mw-90), titleFace(22), mx+24, my+20, themeGold, alignLeft)
	drawText(screen, sub, bodyFace(13, false), mx+24, my+54, themeMuted, alignLeft)
	closeCX, closeCY, closeR := mx+mw-34, my+32, 18.0
	drawCloseButton(screen, closeCX, closeCY, closeR)

	clicked := isMouseJustPressed(ebiten.MouseButtonLeft) && pointer.clickForDraw
	cx, cy := cursorPosition()
	fcx, fcy := float64(cx), float64(cy)
	if clicked && ((fcx-closeCX)*(fcx-closeCX)+(fcy-closeCY)*(fcy-closeCY) <= (closeR+6)*(closeR+6) ||
		fcx < mx || fcx > mx+mw || fcy < my || fcy > my+mh) {
		g.closeShipPicker()
		return
	}

	ships := g.freeShips(fleet)
	listY, listH := my+84, mh-84-20
	rowH, gap := 62.0, 8.0
	if len(ships) == 0 {
		drawText(screen, "Aucun navire libre au port.", bodyFace(15, true), mx+24, listY+10, themeOrange, alignLeft)
		return
	}
	total := float64(len(ships)) * (rowH + gap)
	scrollRegion(screen, &g.ui.ShipPickerScroll, mx+14, listY, mw-28, listH, total)
	view := clipTo(screen, mx+14, listY, mw-28, listH)
	inList := fcy >= listY && fcy <= listY+listH
	for i, s := range ships {
		ry := listY + float64(i)*(rowH+gap) - g.ui.ShipPickerScroll
		if ry+rowH < listY || ry > listY+listH {
			continue
		}
		rx, rw := mx+24, mw-48
		drawCard(view, rx, ry, rw, rowH, false)
		drawText(view, ellipsize(s.Name, titleFace(18), rw-200), titleFace(18), rx+12, ry+8, themeGold, alignLeft)
		info := shipTypeLabel(s.Type)
		if c := g.GetCaptainForShip(s.ID.String()); c != nil {
			info += " · Capitaine " + c.Name
		} else {
			info += " · sans capitaine"
		}
		if n := s.MilitiaWarriors + s.MilitiaArchers + s.MilitiaGunners; n > 0 {
			info += fmt.Sprintf(" · %d matelots", n)
		}
		drawText(view, ellipsize(info, bodyFace(12.5, false), rw-160), bodyFace(12.5, false), rx+12, ry+36, themeMuted, alignLeft)
		bw, bh := 120.0, 36.0
		bx, by := rx+rw-bw-12, ry+(rowH-bh)/2
		drawButton(view, bx, by, bw, bh, "Choisir", btnPrimary)
		if clicked && inList && fcx >= bx && fcx <= bx+bw && fcy >= by && fcy <= by+bh {
			fid, nid := fleet.ID, s.ID
			name := s.Name
			if replaced != nil {
				oid := replaced.ID
				oldName := replaced.Name
				g.fleetAction(fmt.Sprintf("%s remplace %s", name, oldName), func() error { return g.api.ReplaceShipInFleet(fid, oid, nid) })
			} else {
				g.fleetAction(name+" a rejoint la flotte", func() error { return g.api.AddShipToFleet(fid, nid) })
			}
			g.closeShipPicker()
			return
		}
	}
}
