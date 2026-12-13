package game

import (
	"fmt"
	"math"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/hajimehoshi/ebiten/v2"
)

func (g *Game) DevLog(lType, format string, a ...interface{}) {
	msg := fmt.Sprintf(format, a...)
	entry := LogEntry{
		Timestamp: time.Now(),
		Type:      lType,
		Message:   msg,
	}
	select {
	case g.logChan <- entry:
	default:
	}
	// Dans le navigateur, les messages INFO restent dans le panneau dev (F1)
	// mais ne vont pas dans la console, qui ralentit les téléphones.
	if isMobileBuild && lType == "INFO" {
		return
	}
	fmt.Printf("[%s] [%s] %s\n", entry.Timestamp.Format("15:04:05"), lType, msg)
}

func (g *Game) Log(format string, a ...interface{}) {
	g.DevLog("INFO", format, a...)
}

func (g *Game) updateGame() error {
	select {
	case entry := <-g.logChan:
		g.consoleLog = append(g.consoleLog, entry)
		if len(g.consoleLog) > 500 {
			g.consoleLog = g.consoleLog[1:]
		}
	default:
	}

	// Calculate Delta Time at start of frame
	now := time.Now()
	if g.lastFrameTime.IsZero() {
		g.lastFrameTime = now
	}
	g.dt = now.Sub(g.lastFrameTime).Seconds()
	if g.dt > 0.1 {
		g.dt = 0.1
	} // Cap spike
	g.lastFrameTime = now

	// Update Resources with fresh DT
	g.updateVisualResources(g.dt)

	// Poll chat feed periodically (shared island/world views)
	g.applyChatResults()
	g.chatPollTimer += g.dt
	if g.state != StateLogin && g.chatPollTimer >= 2.0 {
		g.chatPollTimer = 0
		g.pollChatFeed()
	}

	if isKeyJustPressed(ebiten.KeyF11) {
		ebiten.SetFullscreen(!ebiten.IsFullscreen())
	}

	g.updateRumGate()

	// Route to state-specific update logic
	if err := g.updateByState(); err != nil {
		return err
	}
	if g.state == StateLogin {
		return nil
	}

	// Notifications de l'appli Android (push_ui.go)
	g.updatePush()

	// Reload chat history when player changes (new session)
	if g.player != nil && g.chatHistoryPlayerID != g.player.ID {
		g.resetChatForPlayer(g.player.ID)
	}
	if g.player != nil && !g.chatHistoryLoaded {
		g.loadChatHistory()
	}

	// Ensure chat is primed with latest messages when in-game
	g.ensureChatLoaded()
	// Menu Social : pastille (invitations en attente)
	g.updateSocial()

	// Chat input is global across island and sea views
	g.updateChatInput()

	// Handle Async Updates (apply on main thread to avoid races)
	select {
	case p := <-g.updateChan:
		if p != nil {
			g.player = p
			g.lastUpdate = time.Now()
			g.consecutiveFailures = 0
			g.checkCombatReports(p)
			if len(p.Islands) > 0 {
				island := p.Islands[0]
				for k, v := range island.Resources {
					g.visualResources[k] = v
				}

				// Close ship assign modal if flag is set
				if shipyardUI.CloseShipAssignModalAfterNextStatus && shipyardUI.AssignSuccessTimer <= 0 {
					shipAssigned := false
					if shipyardUI.AssignSuccessShipID != nil && len(island.Fleets) > 0 {
						for _, ship := range island.Ships {
							if ship.ID == *shipyardUI.AssignSuccessShipID {
								if ship.FleetID != nil {
									shipAssigned = true
								}
								break
							}
						}
					}

					if shipAssigned {
						shipyardUI.ShowAddShipModal = false
						shipyardUI.SelectedShipID = nil
						shipyardUI.ModalMessage = ""
						shipyardUI.AssignSuccessShipID = nil
						shipyardUI.CloseShipAssignModalAfterNextStatus = false
					}
				}
			}
		} else {
			g.consecutiveFailures++
			if g.consecutiveFailures >= 3 {
				g.Log("Connection Lost!")
				g.state = StateLogin
				g.player = nil
				g.ui.LoginError = "Connection to server lost."
			}
		}
	default:
	}

	// Échap sert seulement à fermer les fenêtres (géré par chaque fenêtre).
	// Avant, il mettait aussi le jeu en pause sans rien afficher : les menus
	// ne répondaient plus jusqu'au prochain Échap. Dans un jeu en ligne la
	// pause n'a pas de sens (le serveur continue), donc on l'a retirée.

	g.hammerTimer++
	if g.hammerTimer%10 == 0 {
		g.hammerFrame = (g.hammerFrame + 1) % 2
	}
	g.ui.CaretTimer++

	g.UpdateShipyardMenu()
	_ = g.UpdateTavernUI()
	if g.techUI != nil {
		g.techUI.Update(g)
	}
	g.UpdateConstructionMenu()
	g.UpdateFleetUI()
	g.updateQuests()
	_ = g.UpdateQuestUI()
	g.updateInventory()
	_ = g.UpdateBoostUI()
	_ = g.UpdateInventoryUI()
	g.updateWeekCaptain() // avant la Boutique : la bannière passe avant le calendrier
	g.updateEvents()
	g.updateShop()
	_ = g.UpdateShopUI()
	g.updateMail()
	_ = g.UpdateMailUI()
	_ = g.UpdateSocialUI()
	g.UpdateDashboard()
	g.UpdateHUDInput()

	// DMS Debug Keys (F9/F10)
	if g.seaDMS != nil && g.isDev {
		g.seaDMS.HandleDebugKeys(isKeyJustPressed, ebiten.KeyF9, ebiten.KeyF10)
	}

	return nil
}

func (g *Game) drawGame(screen *ebiten.Image) {
	// Route to state-specific draw logic
	g.drawByState(screen)

	// If state was Login or WorldMap, drawByState already returned
	if g.state == StateLogin || g.state == StateWorldMap {
		return
	}

	screenW, screenH := float64(g.screenWidth), float64(g.screenHeight)

	// BG
	if g.bgImage != nil {
		op := &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		bounds := g.bgImage.Bounds()
		w, h := float64(bounds.Dx())*g.bgScale, float64(bounds.Dy())*g.bgScale
		op.GeoM.Scale(g.bgScale, g.bgScale)
		op.GeoM.Translate(-w/2, -h/2)
		op.GeoM.Translate(-g.camX, -g.camY)
		op.GeoM.Scale(g.camZoom, g.camZoom)
		op.GeoM.Translate(screenW/2, screenH/2)
		screen.DrawImage(g.bgImage, op)
	}

	// Buildings (ombres, ordre d'affichage : voir island_buildings.go)
	g.drawIslandBuildings(screen)

	g.DrawDashboard(screen)
	g.DrawHUD(screen)
	g.drawQuestTracker(screen)

	if g.ui.LocalizationMode {
		g.DrawLocalizationOverlay(screen)
	}

	g.DrawShipyardMenu(screen)
	g.DrawTavernUI(screen)
	// Other UI draws
	g.DrawMilitiaUI(screen)
	g.DrawCaptainUI(screen)
	g.DrawInfirmaryUI(screen)
	g.DrawForgeUI(screen)
	g.DrawBuildingTooltips(screen)
	g.DrawBuildingModal(screen)
	g.DrawBuildButton(screen)
	// Menu dev au-dessus de la barre du bas (sur téléphone, il la recouvre).
	if g.showDevMenu && !g.ui.LocalizationMode {
		g.DrawDevTool(screen)
	}
	g.DrawConstructionMenu(screen)
	g.DrawFleetUI(screen)
	g.DrawSocialUI(screen)
	g.drawInventoryUI(screen)
	g.drawMailUI(screen)
	g.drawQuestUI(screen)
	g.drawShopUI(screen)
	g.drawBoostUI(screen)

	if g.techUI != nil {
		g.techUI.Draw(screen, g)
	}

	// Chat overlay shared between island and sea views
	g.DrawChat(screen)

	g.DrawPveResultUI(screen)
	g.DrawPveEngageErrorModal(screen)
	g.DrawPrereqModal(screen)

	g.DrawError(screen)
}

// Layout : l'interface est agrandie ou réduite selon l'écran (voir
// scaledLayout) ; la caméra est compensée pour que la carte ne soit pas zoomée.
func (g *Game) Layout(outsideWidth, outsideHeight int) (int, int) {
	oldBase := worldZoomBase
	w, h := scaledLayout(outsideWidth, outsideHeight)
	if worldZoomBase != oldBase && oldBase > 0 && g.camZoom > 0 {
		// Taille de l'interface changée : même vue de la carte qu'avant.
		g.camZoom *= worldZoomBase / oldBase
	}
	g.screenWidth = w
	g.screenHeight = h
	return w, h
}

func (g *Game) calculateProduction(res domain.ResourceType) (float64, float64, float64, []string) {
	if g.player == nil || len(g.player.Islands) == 0 {
		return 0, 0, 0, nil
	}
	island := g.player.Islands[0]
	total := island.ResourceGeneration[res]
	base := island.ResourceGenerationBase[res]
	bonus := island.ResourceGenerationBonus[res]

	var details []string
	if total > 0 {
		details = append(details, fmt.Sprintf("Production: %.0f/h", total))
		details = append(details, fmt.Sprintf("Base: %.0f/h", base))
		if bonus > 0 {
			details = append(details, fmt.Sprintf("Bonus Tech: +%.0f/h", bonus))
		}
	}
	return total, base, bonus, details
}

func (g *Game) updateVisualResources(dt float64) {
	if g.player == nil || len(g.player.Islands) == 0 {
		return
	}
	island := g.player.Islands[0]
	for res, rate := range island.ResourceGeneration {
		storage := g.visualResources[res]
		limit := island.StorageLimits[res]
		if storage < limit {
			added := (rate / 3600.0) * dt
			g.visualResources[res] = math.Min(storage+added, limit)
		}
	}
}

func (g *Game) handleBuildingClick() {
	mx, my := cursorPosition()
	if g.hudHit(float64(mx), float64(my)) {
		return // clic sur l'interface, pas sur l'île
	}
	b, ok := g.buildingAt(float64(mx), float64(my))
	if !ok {
		return
	}
	if b.Type == "Chantier Naval" {
		g.ui.ShowShipyard = true
		return
	}
	if b.Type == "Académie" {
		g.ui.ShowTechUI = true
		if g.techUI != nil {
			g.techUI.Visible = true
		}
		return
	}
	if b.Type == "Tavern" {
		if b.Level >= 1 { // en amélioration, la fenêtre reste ouverte
			g.ui.ShowTavernUI = true
			return
		}
	}
	if b.Type == "Milice" {
		if b.Level >= 1 {
			g.ui.ShowMilitiaUI = true
			return
		}
	}
	if b.Type == "Infirmary" {
		if b.Level >= 1 {
			g.openInfirmaryUI()
			return
		}
	}
	if b.Type == "Forge" && b.Level >= 1 {
		g.openForgeUI()
		return
	}
	g.selectedBuilding = &b
	return
}

func (g *Game) refreshStatusAfterDevAction() {
	p, err := g.api.GetStatus()
	if err == nil {
		g.updateChan <- p
	}
	g.ui.DevActionBusy = false
}
