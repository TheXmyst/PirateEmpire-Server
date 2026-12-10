package game

import (
	"fmt"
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
	w, h := 900.0, math.Min(600, sh-20)
	x, y := cx-w/2, cy-h/2

	scrollBlocker(x, y, w, h)
	drawThemePanel(screen, x, y, w, h, 18)

	// Closing button (X)
	padding := 20.0
	closeBtnSize := 30.0
	closeX := x + w - closeBtnSize - padding
	closeY := y + padding
	drawCloseButton(screen, closeX+closeBtnSize/2, closeY+closeBtnSize/2, 16)

	// Tabs
	tabW := 150.0
	tabH := 30.0
	tabY := y + 10 // Top aligned

	// Titre et onglets
	drawText(screen, "Capitaines", titleFace(28), x+w/2, y+10, themeGold, alignCenter)
	drawTab(screen, x+padding, tabY, tabW, tabH, "Liste", g.ui.CaptainUITab == "list" || g.ui.CaptainUITab == "")
	drawTab(screen, x+padding+tabW+10, tabY, tabW, tabH, "Améliorer", g.ui.CaptainUITab == "upgrade")
	drawTab(screen, x+w-padding-closeBtnSize-14-tabW, tabY, tabW, tabH, "Équipement", g.ui.CaptainUITab == "equip")

	// Content bounds
	contentY := tabY + tabH + 10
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
	w, h := 900.0, math.Min(600, sh-20)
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

		// Tabs
		tabW := 150.0
		tabH := 30.0
		tabY := y + 10

		// Tab List Click
		if fmx >= x+padding && fmx <= x+padding+tabW && fmy >= tabY && fmy <= tabY+tabH {
			g.ui.CaptainUITab = "list"
			g.ui.CaptainUIScroll = 0
			return true // Consume click
		}

		// Tab Upgrade Click
		if fmx >= x+padding+tabW+10 && fmx <= x+padding+tabW+10+tabW && fmy >= tabY && fmy <= tabY+tabH {
			g.ui.CaptainUITab = "upgrade"
			g.ui.CaptainUIScroll = 0
			return true // Consume click
		}

		// Onglet Équipement (à droite, avant la croix)
		eqX := x + w - padding - closeBtnSize - 14 - tabW
		if fmx >= eqX && fmx <= eqX+tabW && fmy >= tabY && fmy <= tabY+tabH {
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
	contentY := y + 10 + 30 + 10 // tabY + tabH + 10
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
	// Left column (35%) - List
	leftW := w * 0.35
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
		lineHeight := 50.0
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

			// Background for selected item
			drawCard(screen, leftX+6, itemY, leftW-12, lineHeight-5, isSelected)
			textX := leftX + 36
			if drawPortrait(screen, captain.TemplateID, leftX+11, itemY+4, lineHeight-13, rarityColor(captain.Rarity), 1) {
				textX = leftX + 11 + lineHeight - 13 + 10
			} else {
				vector.DrawFilledCircle(screen, float32(leftX+22), float32(itemY+lineHeight/2-2), 6, rarityColor(captain.Rarity), false)
			}

			// Nom, rareté, étoiles
			nameY := int(itemY + 5)
			drawLabel(screen, ellipsize(captain.Name, bodyFace(14, true), leftX+leftW-112-textX), textX, float64(nameY), 14, true, themeText)
			drawLabel(screen, rarityLabel(captain.Rarity), textX, float64(nameY)+20, 12, false, rarityColor(captain.Rarity))

			// Stars
			maxStars := captainMaxStars(captain.Rarity)
			drawStars(screen, leftX+leftW-20, float64(nameY)+12, captain.Stars, maxStars, 7, true)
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
			detailY := y + padding
			lineSpacing := 20.0

			// Portrait à gauche, nom / rareté / étoiles / niveau à sa droite
			portraitSize := math.Min(170, rightW*0.32)
			headX := rightX + padding
			portraitBottom := detailY
			if drawPortrait(screen, selectedCaptain.TemplateID, rightX+padding, detailY, portraitSize, rarityColor(selectedCaptain.Rarity), 1) {
				headX = rightX + padding + portraitSize + 18
				portraitBottom = detailY + portraitSize + 14
			}
			headW := rightX + rightW - padding - headX

			// Nom et rareté
			drawText(screen, ellipsize(selectedCaptain.Name, titleFace(30), headW), titleFace(30), headX, detailY-4, themeGold, alignLeft)
			drawLabel(screen, rarityLabel(selectedCaptain.Rarity), headX, detailY+34, 14, true, rarityColor(selectedCaptain.Rarity))
			detailY += lineSpacing * 3

			// Stars
			maxStars := captainMaxStars(selectedCaptain.Rarity)
			drawStars(screen, headX, detailY+8, selectedCaptain.Stars, maxStars, 9, false)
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
			detailY += lineSpacing * 2
			detailY = math.Max(detailY, portraitBottom)

			// Talent (texte calculé par le serveur pour le niveau actuel)
			drawLabel(screen, "Talent", rightX+padding, detailY, 14, true, themeGold)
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

			// Bonus des étoiles (pour toute la flotte)
			if selectedCaptain.Stars > 0 {
				drawLabel(screen, "Bonus des étoiles (toute la flotte)", rightX+padding, detailY, 14, true, themeGold)
				detailY += lineSpacing + 2
				bonus := fmt.Sprintf("PV +%.1f %%  ·  Vitesse +%.1f %%  ·  Dégâts subis −%.1f %%  ·  Rhum −%.1f %%",
					selectedCaptain.NavalHPBonusPct*100, selectedCaptain.NavalSpeedBonusPct*100,
					selectedCaptain.NavalDamageReductionPct*100, selectedCaptain.RumConsumptionReductionPct*100)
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
			drawLabel(screen, "Talent à 100 % sur le navire amiral, à 50 % sur un autre navire de la flotte.", rightX+padding, detailY, 11.5, false, themeMuted)
			detailY += lineSpacing + 6

			// Status
			statusText := "Statut: Disponible"
			if selectedCaptain.InjuredUntil != nil && selectedCaptain.InjuredUntil.After(time.Now()) {
				remaining := time.Until(*selectedCaptain.InjuredUntil)
				statusText = fmt.Sprintf("Statut: Blessé (%dm)", int(remaining.Minutes()))
			} else if selectedCaptain.AssignedShipID != nil {
				statusText = "Statut: Assigné à un navire"
			}
			uiPrint(screen, statusText, int(rightX+padding), int(detailY))
		}
	} else {
		uiPrint(screen, "Sélectionnez un capitaine", int(rightX+padding), int(y+padding))
	}
}

// drawCaptainUpgradeContent draws the upgrade view
func (g *Game) drawCaptainUpgradeContent(screen *ebiten.Image, x, y, w, h float64) {
	padding := 20.0
	// Full width list
	listX := x + padding
	listW := w - padding*2
	listH := h

	drawInset(screen, listX, y, listW, listH)

	if len(g.captains) == 0 {
		uiPrint(screen, "Aucun capitaine", int(listX+padding), int(y+padding))
		return
	}

	lineHeight := 80.0
	scrollRegion(screen, &g.ui.CaptainUIScroll, listX, y, listW, listH, float64(len(g.captains))*lineHeight+padding*2)
	screen = clipTo(screen, listX, y+2, listW, listH-4)

	currentY := y + padding

	for i := 0; i < len(g.captains); i++ {
		captain := g.captains[i]

		itemY := currentY - g.ui.CaptainUIScroll + float64(i)*lineHeight
		if itemY+lineHeight < y || itemY > y+listH {
			continue
		}

		drawCard(screen, listX+6, itemY+4, listW-12, lineHeight-8, false)
		// Médaillon de rareté
		vector.DrawFilledCircle(screen, float32(listX+44), float32(itemY+40), 28, color.RGBA{60, 38, 20, 255}, false)
		if !drawPortrait(screen, captain.TemplateID, listX+16, itemY+12, 56, rarityColor(captain.Rarity), 1) {
			vector.StrokeCircle(screen, float32(listX+44), float32(itemY+40), 28, 3, rarityColor(captain.Rarity), false)
			if r := []rune(captain.Name); len(r) > 0 {
				drawText(screen, strings.ToUpper(string(r[0])), titleFace(28), listX+44, itemY+22, rarityColor(captain.Rarity), alignCenter)
			}
		}

		// Nom et rareté
		drawLabel(screen, captain.Name, listX+86, itemY+18, 15, true, themeText)
		drawLabel(screen, rarityLabel(captain.Rarity), listX+86, itemY+40, 12.5, false, rarityColor(captain.Rarity))

		// Stars
		maxStars := captainMaxStars(captain.Rarity)
		drawStars(screen, listX+230, itemY+38, captain.Stars, maxStars, 9, false)

		// Progress / Cost
		// Need logic to show "MAX" if max stars
		if captain.Stars >= maxStars {
			drawLabel(screen, "Étoiles au maximum", listX+380, itemY+30, 13, true, themeGold)
		} else {
			// Shards Progress
			progressText := fmt.Sprintf("%d / %d éclats", captain.Shards, captain.NextStarCost)
			drawLabel(screen, progressText, listX+380, itemY+20, 13, true, themeText)
			p := 0.0
			if captain.NextStarCost > 0 {
				p = float64(captain.Shards) / float64(captain.NextStarCost)
			}
			drawProgressBar(screen, listX+380, itemY+44, 200, 8, p, themeGold)

			// Upgrade Button
			btnX := listX + listW - 120
			btnY := itemY + 20
			btnW := 100.0
			btnH := 40.0

			kind := btnDisabled
			if captain.CanUpgrade {
				kind = btnPrimary
			}
			drawButton(screen, btnX, btnY, btnW, btnH, "Améliorer", kind)
		}
	}
}

// updateCaptainListTab handles input for the list tab
func (g *Game) updateCaptainListTab(x, y, w, h float64) bool {
	padding := 20.0
	leftW := w * 0.35
	leftX := x + padding

	mx, my := cursorPosition()
	fmx, fmy := float64(mx), float64(my)

	// Le défilement est géré par ui_scroll.go.

	// Click Logic
	if isMouseJustPressed(ebiten.MouseButtonLeft) {
		// Click on captain in list (left column)
		if fmx >= leftX && fmx <= leftX+leftW && fmy >= y && fmy <= y+h {
			lineHeight := 50.0
			// Calculate which captain was clicked based on scroll position
			relativeY := fmy - y
			clickedIndex := int((relativeY + g.ui.CaptainUIScroll - padding) / lineHeight)

			if clickedIndex >= 0 && clickedIndex < len(g.captains) {
				captainID := g.captains[clickedIndex].ID
				g.ui.CaptainUISelectedID = &captainID
				return true
			}
		}
	}
	return false
}

// updateCaptainUpgradeTab handles input for the upgrade tab
func (g *Game) updateCaptainUpgradeTab(x, y, w, h float64) bool {
	padding := 20.0
	listX := x + padding
	listW := w - padding*2

	mx, my := cursorPosition()
	fmx, fmy := float64(mx), float64(my)

	// Le défilement est géré par ui_scroll.go.
	if fmy < y || fmy > y+h {
		return false
	}

	if isMouseJustPressed(ebiten.MouseButtonLeft) {
		// Upgrade Button Clicks
		lineHeight := 80.0
		currentY := y + padding

		for i := 0; i < len(g.captains); i++ {
			captain := g.captains[i]
			itemY := currentY - g.ui.CaptainUIScroll + float64(i)*lineHeight
			if itemY+lineHeight < y || itemY > y+h {
				continue
			}

			btnX := listX + listW - 120
			btnY := itemY + 20
			btnW := 100.0
			btnH := 40.0

			if fmx >= btnX && fmx <= btnX+btnW && fmy >= btnY && fmy <= btnY+btnH {
				if captain.CanUpgrade {
					// Trigger Upgrade
					g.Log("Upgrading captain %s", captain.Name)
					// Disable button to prevent double click
					g.ui.CaptainUIBusy = true
					go func(id uuid.UUID) {
						err := g.api.UpgradeCaptainStars(id)
						g.ui.CaptainUIBusy = false
						if err != nil {
							g.Log("Upgrade failed: %v", err)
						} else {
							// Reload captains to reflect change
							g.loadCaptainsForUI()
						}
					}(captain.ID)
				}
				return true
			}
		}
	}
	return false
}
