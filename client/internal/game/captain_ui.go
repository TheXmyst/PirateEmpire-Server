package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// DrawCaptainUI draws the Captain roster/encyclopedia UI
func (g *Game) DrawCaptainUI(screen *ebiten.Image) {
	if !g.ui.ShowCaptainUI {
		return
	}

	sw, sh := float64(g.screenWidth), float64(g.screenHeight)

	drawDimBackground(screen, 150)

	// Window dimensions
	cx, cy := sw/2, sh/2
	w, h := captainWindowSize(sw, sh)
	x, y := cx-w/2, cy-h/2

	scrollBlocker(x, y, w, h)
	drawWindowPanel(screen, x, y, w, h)

	// Closing button (X)
	padding := 20.0
	closeBtnSize := 30.0
	closeX := x + w - closeBtnSize - padding
	closeY := y + padding
	drawCloseButton(screen, closeX+closeBtnSize/2, closeY+closeBtnSize/2, 16)

	// Titre à gauche, onglets à sa droite, croix au bout : rien ne se chevauche.
	drawText(screen, "Capitaines", titleFace(28), x+padding+4, y+12, themeGold, alignLeft)
	tabs := captainTabRects(x, y, w)
	drawTab(screen, tabs[0].x, tabs[0].y, tabs[0].w, tabs[0].h, "Liste", g.ui.CaptainUITab == "list" || g.ui.CaptainUITab == "")
	drawTab(screen, tabs[1].x, tabs[1].y, tabs[1].w, tabs[1].h, "Améliorer", g.ui.CaptainUITab == "upgrade")
	drawTab(screen, tabs[2].x, tabs[2].y, tabs[2].w, tabs[2].h, "Équipement", g.ui.CaptainUITab == "equip")

	// Content bounds
	contentY := y + captainContentTop
	contentH := h - (contentY - y) - 20

	// Busy state
	if g.ui.CaptainUIBusy {
		uiPrint(screen, "Chargement...", int(x+padding), int(contentY+padding))
		return
	}
	// Error display
	if g.ui.CaptainUIError != "" {
		uiPrint(screen, fmt.Sprintf("Erreur: %s", g.ui.CaptainUIError), int(x+padding), int(contentY+padding))
		return
	}

	switch g.ui.CaptainUITab {
	case "upgrade":
		g.drawCaptainUpgradeContent(screen, x, contentY, w, contentH)
	case "equip":
		g.drawCaptainEquipContent(screen, x, contentY, w, contentH)
	default:
		g.drawCaptainListContent(screen, x, contentY, w, contentH)
	}
}

// captainWindowSize : la fenêtre Capitaines (assez large pour le capitaine en pied).
func captainWindowSize(sw, sh float64) (w, h float64) {
	return math.Min(1180, sw-40), math.Min(680, sh-20)
}

// captainListW : largeur de la liste de l'onglet Liste.
func captainListW(w float64) float64 { return math.Min(330, w*0.28) }

// captainListRowH : hauteur d'une ligne de la liste des capitaines.
const captainListRowH = 72.0

// captainContentTop : hauteur de l'en-tête (titre + onglets).
const captainContentTop = 66.0

// captainTabRects : les 3 onglets, entre le titre et la croix.
func captainTabRects(x, y, w float64) [3]hudRect {
	x0 := x + 20 + 4 + textWidth("Capitaines", titleFace(28)) + 24
	x1 := x + w - 20 - 30 - 16
	gap := 8.0
	tw := math.Min(190, (x1-x0-2*gap)/3)
	var out [3]hudRect
	for i := range out {
		out[i] = hudRect{x0 + float64(i)*(tw+gap), y + 12, tw, 42}
	}
	return out
}

// formatStars formats stars as "★★★☆☆" based on current and max stars
func formatStars(current, max int) string {
	if current < 0 {
		current = 0
	}
	if current > max {
		current = max
	}
	filled := strings.Repeat("★", current)
	empty := strings.Repeat("☆", max-current)
	return filled + empty
}

// UpdateCaptainUI handles input for the Captain UI
func (g *Game) UpdateCaptainUI() bool {
	if !g.ui.ShowCaptainUI {
		return false
	}

	// Recalculate dims (must match Draw)
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	cx, cy := sw/2, sh/2
	w, h := captainWindowSize(sw, sh)
	x, y := cx-w/2, cy-h/2
	padding := 20.0

	// Close on ESC
	if isKeyJustPressed(ebiten.KeyEscape) {
		g.ui.ShowCaptainUI = false
		return true
	}

	// Don't process clicks if busy
	if g.ui.CaptainUIBusy {
		return true
	}

	mx, my := cursorPosition()
	fmx, fmy := float64(mx), float64(my)

	if isMouseJustPressed(ebiten.MouseButtonLeft) {
		// Close button (X)
		closeBtnSize := 30.0
		closeX := x + w - closeBtnSize - padding
		closeY := y + padding
		if fmx >= closeX && fmx <= closeX+closeBtnSize && fmy >= closeY && fmy <= closeY+closeBtnSize {
			g.ui.ShowCaptainUI = false
			return true
		}

		tabs := captainTabRects(x, y, w)
		switch {
		case tabs[0].has(fmx, fmy):
			g.ui.CaptainUITab = "list"
			g.ui.CaptainUIScroll = 0
			return true
		case tabs[1].has(fmx, fmy):
			g.ui.CaptainUITab = "upgrade"
			g.ui.CaptainUIScroll = 0
			return true
		case tabs[2].has(fmx, fmy):
			g.ui.CaptainUITab = "equip"
			g.ui.CaptainUIScroll = 0
			g.ui.CaptainEquipSlot = ""
			if !g.inv.busy {
				g.fetchInventory()
			}
			return true
		}
	}

	// Content Logic Delegation
	contentY := y + captainContentTop
	contentH := h - (contentY - y) - 20

	switch g.ui.CaptainUITab {
	case "upgrade":
		return g.updateCaptainUpgradeTab(x, contentY, w, contentH)
	case "equip":
		return g.updateCaptainEquipTab(x, contentY, w, contentH)
	default:
		return g.updateCaptainListTab(x, contentY, w, contentH)
	}
}

// loadCaptainsForUI loads captains when UI is opened
func (g *Game) loadCaptainsForUI() {
	if g.ui.CaptainUIBusy {
		return // Already loading
	}

	g.ui.CaptainUIBusy = true
	g.ui.CaptainUIError = ""

	go func() {
		defer func() {
			g.ui.CaptainUIBusy = false
		}()

		// Sur mobile, une requête isolée peut échouer (réseau qui change,
		// écran mis en veille) : on réessaie avant d'afficher une erreur.
		var captains []client.Captain
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				time.Sleep(time.Duration(attempt) * time.Second)
			}
			captains, err = g.api.GetCaptains()
			if err == nil || !isNetworkError(err) {
				break
			}
		}
		if err != nil {
			g.ui.CaptainUIError = friendlyError(err)
			if strings.Contains(err.Error(), "session expirée") {
				g.ui.CaptainUIError = "Session expirée, veuillez vous reconnecter"
			}
			g.Log("Captain UI load error: %v", err)
			return
		}

		g.captains = captains
		g.fetchAscension()

		// Select first captain if none selected and we have captains
		if g.ui.CaptainUISelectedID == nil && len(captains) > 0 {
			captainID := captains[0].ID
			g.ui.CaptainUISelectedID = &captainID
		}

		g.Log("Captain UI: loaded %d captains", len(captains))
	}()
}

// drawCaptainListContent draws the standard list/details view
func (g *Game) drawCaptainListContent(screen *ebiten.Image, x, y, w, h float64) {
	padding := 20.0
	// Colonne de gauche : la liste
	leftW := captainListW(w)
	leftX := x + padding
	leftH := h

	// Colonne de droite : le détail (reste de la largeur)
	rightX := leftX + leftW + padding
	rightW := x + w - padding - rightX
	rightH := h

	drawInset(screen, leftX, y, leftW, leftH)
	drawInset(screen, rightX, y, rightW, rightH)

	// Draw captain list (left column)
	if len(g.captains) == 0 {
		uiPrint(screen, "Aucun capitaine", int(leftX+padding), int(y+padding))
	} else {
		lineHeight := captainListRowH
		scrollRegion(screen, &g.ui.CaptainUIScroll, leftX, y, leftW, leftH, float64(len(g.captains))*lineHeight+padding*2)
		screen := clipTo(screen, leftX, y+2, leftW, leftH-4)

		currentY := y + padding
		for i := 0; i < len(g.captains); i++ {
			captain := g.captains[i]

			// Highlight selected captain
			isSelected := g.ui.CaptainUISelectedID != nil && captain.ID == *g.ui.CaptainUISelectedID
			itemY := currentY - g.ui.CaptainUIScroll + float64(i)*lineHeight

			if itemY+lineHeight < y || itemY > y+leftH {
				continue // hors de la zone visible
			}

			// Ligne : portrait, nom en entier sur la 1re ligne, rareté et
			// étoiles sur la 2e (les étoiles ne mangent plus le nom).
			rowH := lineHeight - 6
			drawCard(screen, leftX+6, itemY, leftW-12, rowH, isSelected)
			ps := rowH - 12
			textX := leftX + 36
			if drawPortrait(screen, captain.TemplateID, leftX+12, itemY+6, ps, rarityColor(captain.Rarity), 1) {
				textX = leftX + 12 + ps + 12
			} else {
				vector.DrawFilledCircle(screen, float32(leftX+22), float32(itemY+rowH/2), 6, rarityColor(captain.Rarity), false)
			}
			right := leftX + leftW - 16
			drawLabel(screen, ellipsize(captain.Name, bodyFace(15, true), right-textX), textX, itemY+9, 15, true, themeText)
			drawLabel(screen, rarityLabel(captain.Rarity), textX, itemY+35, 13, false, rarityColor(captain.Rarity))
			drawCaptainStars(screen, right, itemY+43, captain, 7, true)
		}
	}

	// Draw captain details (right column)
	if g.ui.CaptainUISelectedID != nil {
		var selectedCaptain *client.Captain
		for i := range g.captains {
			if g.captains[i].ID == *g.ui.CaptainUISelectedID {
				selectedCaptain = &g.captains[i]
				break
			}
		}

		if selectedCaptain != nil {
			// Colonne du milieu : le capitaine en pied (portrait en secours).
			figW := math.Min(320, rightW*0.38)
			drawCaptainFigure(screen, selectedCaptain.TemplateID, selectedCaptain.Rarity, rightX+8, y+8, figW, rightH-16)
			rightX, rightW := rightX+figW+12, rightW-figW-12
			// La fiche défile si elle est plus haute que la colonne.
			full := screen
			screen := clipTo(full, rightX, y+2, rightW, rightH-4)
			detailY := y + padding - g.ui.CaptainDetailScroll
			lineSpacing := 20.0

			// Nom / rareté / étoiles / niveau (le portrait est dans la colonne du milieu)
			headX := rightX + padding
			portraitBottom := detailY
			headW := rightX + rightW - padding - headX

			// Nom et rareté
			drawText(screen, ellipsize(selectedCaptain.Name, titleFace(30), headW), titleFace(30), headX, detailY-4, themeGold, alignLeft)
			drawLabel(screen, rarityLabel(selectedCaptain.Rarity), headX, detailY+34, 14, true, rarityColor(selectedCaptain.Rarity))
			detailY += lineSpacing * 3

			// Stars
			drawCaptainStars(screen, headX, detailY+8, *selectedCaptain, 9, false)
			detailY += lineSpacing * 2

			// Niveau et XP
			lvlText := fmt.Sprintf("Niveau %d", selectedCaptain.Level)
			if selectedCaptain.NextLevelXP > 0 {
				lvlText += fmt.Sprintf("  ·  %d / %d XP", selectedCaptain.XP, selectedCaptain.NextLevelXP)
			} else {
				lvlText += "  ·  niveau maximum"
			}
			drawLabel(screen, lvlText, headX, detailY, 13, true, themeText)
			if selectedCaptain.NextLevelXP > 0 {
				drawProgressBar(screen, headX, detailY+22, headW, 7,
					float64(selectedCaptain.XP)/float64(selectedCaptain.NextLevelXP), themeGold)
			}
			// Statut, sous la barre d'XP.
			statusText, statusClr := "Disponible", color.Color(themeGreen)
			if selectedCaptain.InjuredUntil != nil && selectedCaptain.InjuredUntil.After(time.Now()) {
				remaining := time.Until(*selectedCaptain.InjuredUntil)
				statusText, statusClr = fmt.Sprintf("Blessé (encore %d min)", int(remaining.Minutes())+1), themeOrange
			} else if selectedCaptain.AssignedShipID != nil {
				statusText, statusClr = "Assigné à un navire", themeMuted
			}
			drawText(screen, statusText, bodyFace(13, true), headX, detailY+38, statusClr, alignLeft)
			detailY += lineSpacing*2 + 26
			detailY = math.Max(detailY, portraitBottom)

			// Talent (texte calculé par le serveur pour le niveau actuel)
			drawLabel(screen, "Talent", rightX+padding, detailY, 14, true, themeGold)
			if selectedCaptain.TalentBonusPct > 0 {
				drawText(screen, "+"+trimFloat(selectedCaptain.TalentBonusPct)+" % grâce à la montée de rareté",
					bodyFace(12, true), rightX+padding+70, detailY+2, rarityColor(selectedCaptain.Rarity), alignLeft)
			}
			detailY += lineSpacing + 2
			lineF := bodyFace(13, false)
			for _, eff := range selectedCaptain.EffectLines {
				for k, line := range wrapText(eff, lineF, rightW-padding*2-16) {
					prefix := "• "
					if k > 0 {
						prefix = "  "
					}
					drawText(screen, prefix+line, lineF, rightX+padding+6, detailY, themeText, alignLeft)
					detailY += lineH(18)
				}
			}
			detailY += 8

			// Éveil : 2e talent des capitaines montés, de la couleur de leur rareté.
			if len(selectedCaptain.AwakeningLines) > 0 {
				drawLabel(screen, "Éveil", rightX+padding, detailY, 14, true, rarityColor(selectedCaptain.Rarity))
				drawText(screen, "2e talent, grandit à chaque rareté gagnée",
					bodyFace(12, false), rightX+padding+70, detailY+2, themeMuted, alignLeft)
				detailY += lineSpacing + 2
				for _, eff := range selectedCaptain.AwakeningLines {
					for k, line := range wrapText(eff, lineF, rightW-padding*2-16) {
						prefix := "• "
						if k > 0 {
							prefix = "  "
						}
						drawText(screen, prefix+line, lineF, rightX+padding+6, detailY, themeText, alignLeft)
						detailY += lineH(18)
					}
				}
				detailY += 8
			}

			// Bonus des étoiles (pour toute la flotte)
			if selectedCaptain.Stars > 0 {
				drawLabel(screen, "Bonus des étoiles (toute la flotte)", rightX+padding, detailY, 14, true, themeGold)
				detailY += lineSpacing + 2
				bonus := fmt.Sprintf("PV +%s %%  ·  Vitesse +%s %%  ·  Dégâts subis −%s %%  ·  Rhum −%s %%",
					trimFloat(selectedCaptain.NavalHPBonusPct*100), trimFloat(selectedCaptain.NavalSpeedBonusPct*100),
					trimFloat(selectedCaptain.NavalDamageReductionPct*100), trimFloat(selectedCaptain.RumConsumptionReductionPct*100))
				for _, line := range wrapText(bonus, lineF, rightW-padding*2-16) {
					drawText(screen, line, lineF, rightX+padding+6, detailY, themeText, alignLeft)
					detailY += lineH(18)
				}
				detailY += 8
			}
			// Stats de duel (avec l'équipement)
			if st := selectedCaptain.Stats; st.Total.HP > 0 {
				head := "Stats"
				if st.Profile != "" {
					head += " · " + st.Profile
				}
				drawLabel(screen, head, rightX+padding, detailY, 14, true, themeGold)
				drawText(screen, fmt.Sprintf("Puissance %d", st.Power), bodyFace(13, true), rightX+rightW-padding, detailY, themeGold, alignRight)
				detailY += lineSpacing + 2
				t := st.Total
				line := fmt.Sprintf("PV %d  ·  Attaque %d  ·  Défense %d  ·  Vitesse %d  ·  Critique %s %%", t.HP, t.Atk, t.Def, t.Spd, trimFloat(t.Crit))
				for _, l := range wrapText(line, lineF, rightW-padding*2-16) {
					drawText(screen, l, lineF, rightX+padding+6, detailY, themeText, alignLeft)
					detailY += lineH(18)
				}
				detailY += 8
			}
			noteF := bodyFace(12, false)
			for _, l := range wrapText("Talent à 100 % sur le navire amiral, à 50 % sur un autre navire de la flotte.", noteF, rightW-padding*2) {
				drawText(screen, l, noteF, rightX+padding, detailY, themeMuted, alignLeft)
				detailY += lineH(16)
			}
			detailY += padding
			scrollRegion(full, &g.ui.CaptainDetailScroll, rightX, y, rightW, rightH, detailY+g.ui.CaptainDetailScroll-y)
		}
	} else {
		uiPrint(screen, "Sélectionnez un capitaine", int(rightX+padding), int(y+padding))
	}
}

// upgradeRowH : hauteur d'une ligne de l'onglet Améliorer.
const upgradeRowH = 84.0

// upgradeLayout : bandeau du capitaine de la semaine puis liste.
func upgradeLayout(x, y, w, h float64) (banner, list hudRect) {
	padding := 20.0
	banner = hudRect{x + padding, y, w - padding*2, ascensionBannerH}
	list = hudRect{x + padding, y + ascensionBannerH, w - padding*2, h - ascensionBannerH}
	return
}

// upgradeButton : bouton d'une ligne (Améliorer ou Élever).
func upgradeButton(list hudRect, itemY float64) hudRect {
	return hudRect{list.x + list.w - 132, itemY + 20, 112, 42}
}

// drawCaptainUpgradeContent draws the upgrade view
func (g *Game) drawCaptainUpgradeContent(screen *ebiten.Image, x, y, w, h float64) {
	padding := 20.0
	banner, list := upgradeLayout(x, y, w, h)
	g.drawAscensionBanner(screen, banner.x, banner.y, banner.w)
	listX, listW, listH := list.x, list.w, list.h
	y = list.y

	drawInset(screen, listX, y, listW, listH)

	if len(g.captains) == 0 {
		uiPrint(screen, "Aucun capitaine", int(listX+padding), int(y+padding))
		return
	}

	lineHeight := upgradeRowH
	scrollRegion(screen, &g.ui.CaptainUIScroll, listX, y, listW, listH, float64(len(g.captains))*lineHeight+padding*2)
	screen = clipTo(screen, listX, y+2, listW, listH-4)

	currentY := y + padding

	for i := 0; i < len(g.captains); i++ {
		captain := g.captains[i]

		itemY := currentY - g.ui.CaptainUIScroll + float64(i)*lineHeight
		if itemY+lineHeight < y || itemY > y+listH {
			continue
		}

		// Le capitaine de la semaine ressort (cadre doré).
		drawCard(screen, listX+6, itemY+4, listW-12, lineHeight-8, captain.IsWeekCaptain)
		// Médaillon de rareté
		vector.DrawFilledCircle(screen, float32(listX+44), float32(itemY+42), 28, color.RGBA{60, 38, 20, 255}, false)
		if !drawPortrait(screen, captain.TemplateID, listX+16, itemY+14, 56, rarityColor(captain.Rarity), 1) {
			vector.StrokeCircle(screen, float32(listX+44), float32(itemY+42), 28, 3, rarityColor(captain.Rarity), false)
			if r := []rune(captain.Name); len(r) > 0 {
				drawText(screen, strings.ToUpper(string(r[0])), titleFace(28), listX+44, itemY+24, rarityColor(captain.Rarity), alignCenter)
			}
		}

		// Nom et rareté
		drawLabel(screen, ellipsize(captain.Name, bodyFace(15, true), 150), listX+86, itemY+16, 15, true, themeText)
		drawLabel(screen, rarityLabel(captain.Rarity), listX+86, itemY+40, 12.5, false, rarityColor(captain.Rarity))
		if captain.IsWeekCaptain {
			drawText(screen, "Capitaine de la semaine", bodyFace(11, true), listX+86, itemY+58, themeGold, alignLeft)
		}

		// Étoiles (jaunes, puis demi-étoiles de couleur après une montée)
		drawCaptainStars(screen, listX+250, itemY+42, captain, 9, false)

		btn := upgradeButton(list, itemY)
		tx := listX + 390
		textW := btn.x - tx - 12
		if captainStarsFull(captain) {
			g.drawAscendRow(screen, captain, tx, itemY+6, textW, btn)
			continue
		}
		// Fragments pour la prochaine étoile (ou demi-étoile de couleur)
		what := "Prochaine étoile"
		if captainAscended(captain) {
			what = "Prochaine demi-étoile"
		}
		drawLabel(screen, what, tx, itemY+14, 12, false, themeMuted)
		progressText := fmt.Sprintf("%d / %d fragments", captain.Shards, captain.NextStarCost)
		drawLabel(screen, progressText, tx, itemY+32, 13, true, themeText)
		p := 0.0
		if captain.NextStarCost > 0 {
			p = math.Min(1, float64(captain.Shards)/float64(captain.NextStarCost))
		}
		drawProgressBar(screen, tx, itemY+56, math.Min(200, textW), 8, p, themeGold)

		kind := btnDisabled
		if captain.CanUpgrade {
			kind = btnPrimary
		}
		drawButton(screen, btn.x, btn.y, btn.w, btn.h, "Améliorer", kind)
	}
}

// updateCaptainListTab handles input for the list tab
func (g *Game) updateCaptainListTab(x, y, w, h float64) bool {
	padding := 20.0
	leftW := captainListW(w)
	leftX := x + padding

	mx, my := cursorPosition()
	fmx, fmy := float64(mx), float64(my)

	// Glisser sur le capitaine en 3D le fait tourner (captain_3d.go).
	if updateCaptain3DDrag() {
		return true
	}

	// Le défilement est géré par ui_scroll.go.

	// Click Logic
	if isMouseJustPressed(ebiten.MouseButtonLeft) {
		// Click on captain in list (left column)
		if fmx >= leftX && fmx <= leftX+leftW && fmy >= y && fmy <= y+h {
			lineHeight := captainListRowH
			// Calculate which captain was clicked based on scroll position
			relativeY := fmy - y
			clickedIndex := int((relativeY + g.ui.CaptainUIScroll - padding) / lineHeight)

			if clickedIndex >= 0 && clickedIndex < len(g.captains) {
				captainID := g.captains[clickedIndex].ID
				g.ui.CaptainUISelectedID = &captainID
				g.ui.CaptainDetailScroll = 0
				return true
			}
		}
	}
	return false
}

// updateCaptainUpgradeTab handles input for the upgrade tab
func (g *Game) updateCaptainUpgradeTab(x, y, w, h float64) bool {
	padding := 20.0
	_, list := upgradeLayout(x, y, w, h)

	mx, my := cursorPosition()
	fmx, fmy := float64(mx), float64(my)

	// Le défilement est géré par ui_scroll.go.
	if fmy < list.y || fmy > list.y+list.h {
		return false
	}

	if isMouseJustPressed(ebiten.MouseButtonLeft) {
		currentY := list.y + padding
		for i := 0; i < len(g.captains); i++ {
			captain := g.captains[i]
			itemY := currentY - g.ui.CaptainUIScroll + float64(i)*upgradeRowH
			if itemY+upgradeRowH < list.y || itemY > list.y+list.h {
				continue
			}
			if !upgradeButton(list, itemY).has(fmx, fmy) {
				continue
			}
			if captainStarsFull(captain) {
				g.clickAscend(captain)
				return true
			}
			if captain.CanUpgrade {
				g.Log("Upgrading captain %s", captain.Name)
				// Disable button to prevent double click
				g.ui.CaptainUIBusy = true
				go func(id uuid.UUID) {
					err := g.api.UpgradeCaptainStars(id)
					g.ui.CaptainUIBusy = false
					if err != nil {
						g.Log("Upgrade failed: %v", err)
						g.showToast(friendlyError(err))
					} else {
						// Reload captains to reflect change
						g.loadCaptainsForUI()
					}
				}(captain.ID)
			}
			return true
		}
	}
	return false
}

// drawCaptainFigure : le capitaine de la tête aux pieds, posé en bas d'un
// fond coucher de soleil (comme la bannière du capitaine de la semaine), avec
// un halo de la couleur de sa rareté. Sans image en pied
// (resources/assets/captains/full/<template_id>.png), son portrait en grand.
func drawCaptainFigure(screen *ebiten.Image, templateID, rarity string, x, y, w, h float64) {
	if w < 40 || h < 40 {
		return
	}
	clip := clipTo(screen, x, y, w, h)
	sky, shade := weekGradients()
	drawStretched(clip, sky, x, y, w, h)
	rc := rarityColor(rarity)
	// Soleil bas sur l'horizon, derrière le capitaine.
	sunX, sunY := x+w*0.5, y+h*0.62
	for i := 6; i >= 1; i-- {
		r := float32(w * 0.07 * float64(i))
		vector.DrawFilledCircle(clip, float32(sunX), float32(sunY), r, color.NRGBA{255, 200, 120, uint8(12 + 6*(6-i))}, vecAA)
	}
	vector.DrawFilledCircle(clip, float32(sunX), float32(sunY), float32(w*0.1), color.NRGBA{255, 240, 200, 220}, vecAA)
	drawStretched(clip, sky.SubImage(image.Rect(0, 160, 1, 256)).(*ebiten.Image), x, y+h*0.64, w, h*0.36)
	drawStretched(clip, shade, x, y, w, h)
	// Halo de rareté au pied du capitaine.
	for i := 5; i >= 1; i-- {
		vector.DrawFilledCircle(clip, float32(x+w/2), float32(y+h*0.55), float32(w*0.09*float64(i)), withAlpha(rc, 0.05), vecAA)
	}

	if drawCaptain3D(clip, templateID, x, y, w, h) {
		// Capitaine en 3D : déjà dessiné (captain_3d.go).
	} else if full := captainFullBody(templateID); full != nil {
		b := full.Bounds()
		iw, ih := float64(b.Dx()), float64(b.Dy())
		fh := h - 6
		fw := fh * iw / ih
		if fw > w*1.15 { // très large : on réduit (un peu de débord coupé net)
			fw = w * 1.15
			fh = fw * ih / iw
		}
		fx, fy := x+(w-fw)/2, y+h-fh
		op := &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		op.GeoM.Scale(fw/iw, fh/ih)
		op.GeoM.Translate(fx+4, fy+6)
		op.ColorScale.Scale(0, 0, 0, 0.4) // ombre
		clip.DrawImage(full, op)
		op = &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		op.GeoM.Scale(fw/iw, fh/ih)
		op.GeoM.Translate(fx, fy)
		clip.DrawImage(full, op)
	} else {
		ps := math.Min(w-36, h-60)
		if !drawPortrait(clip, templateID, x+(w-ps)/2, y+(h-ps)/2-10, ps, rc, 1) {
			drawIcon(clip, "hat", x+w/2, y+h/2, w*0.4, themeGoldDim)
		}
	}
	// Sol sombre en bas pour poser les pieds.
	for i := 0; i < 8; i++ {
		a := uint8(10 * (i + 1))
		vector.DrawFilledRect(clip, float32(x), float32(y+h-float64(8-i)*4), float32(w), 4, color.NRGBA{20, 12, 6, a}, false)
	}
	strokeRoundRect(screen, x, y, w, h, 10, 2, rc)
}
