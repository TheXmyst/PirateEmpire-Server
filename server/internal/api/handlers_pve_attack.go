package api

import (
	"fmt"
	"net/http"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/events"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// SendPveAttackRequest payload for sending fleet to attack NPC
type SendPveAttackRequest struct {
	FleetID     string `json:"fleet_id"`
	TargetPveID string `json:"target_pve_id"`      // UUID of the NPC target
	LoadPct     int    `json:"load_pct,omitempty"` // 100, 125 ou 150 (0 = garder le réglage)
}

// SendPveAttackResponse response for send pve attack
type SendPveAttackResponse struct {
	Message string `json:"message"`
}

// SendPveAttack initiates fleet chase on moving NPC
func SendPveAttack(c echo.Context) error {
	// Get authenticated player
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non authentifié"})
	}

	// Parse request
	var req SendPveAttackRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}

	// Validate UUIDs
	fleetID, err := uuid.Parse(req.FleetID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Flotte invalide"})
	}

	targetPveID, err := uuid.Parse(req.TargetPveID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Cible invalide"})
	}

	db := repository.GetDB()

	// Load fleet with ships
	var fleet domain.Fleet
	if err := db.Preload("Ships").Where("id = ?", fleetID).First(&fleet).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Flotte introuvable"})
	}

	// Verify ownership
	var island domain.Island
	if err := db.Where("id = ?", fleet.IslandID).First(&island).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}

	if island.PlayerID != player.ID {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Cette flotte ne vous appartient pas"})
	}

	// Check fleet is idle
	if fleet.State != "Idle" {
		return c.JSON(http.StatusConflict, map[string]string{"error": "La flotte n'est pas disponible"})
	}

	// Check fleet has ships
	if len(fleet.Ships) == 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "La flotte est vide"})
	}
	if msg := injuredCaptainBlock(db, &fleet); msg != "" {
		return c.JSON(http.StatusConflict, map[string]string{"error": msg})
	}

	// Load PvE target from cache
	// IMPORTANT: Use the new UUID lookup
	pveTarget := economy.GetPveTargetByUUID(player.ID, targetPveID)
	if pveTarget == nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Cible PvE introuvable ou expirée"})
	}

	// Boss de l'événement : nombre d'attaques limité (en comptant les
	// flottes déjà en route).
	if pveTarget.Boss {
		if err := events.CanLaunch(db, player.ID, island.ID); err != nil {
			return c.JSON(http.StatusConflict, map[string]string{"error": err.Error()})
		}
	}

	// Initial Position Update
	tx := int(pveTarget.RealX)
	ty := int(pveTarget.RealY)

	// Update fleet state
	fleet.State = "Chasing_PvE"
	fleet.TargetPveID = &targetPveID
	fleet.TargetX = &tx
	fleet.TargetY = &ty

	// Clear other target types
	fleet.TargetIslandID = nil
	if req.LoadPct > 0 {
		fleet.LoadPct = economy.NormalizeLoadPct(req.LoadPct)
	}

	if err := db.Save(&fleet).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur sauvegarde flotte"})
	}

	// Log (Minimal)
	fmt.Printf("[PVE_TRACK] start fleet=%s target=%s (uuid=%s)\n", fleet.ID, pveTarget.Name, targetPveID)

	return c.JSON(http.StatusOK, SendPveAttackResponse{
		Message: fmt.Sprintf("À l'abordage ! Poursuite de %s engagée.", pveTarget.Name),
	})
}

// GetPveOdds : chances de la flotte contre une cible PvE, butin et pertes
// possibles (pastille de « Confirmer l'attaque » et du survol en mer).
// GET /pve/odds?fleet_id=...&target_id=...
func GetPveOdds(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non authentifié"})
	}
	fleetID, err := uuid.Parse(c.QueryParam("fleet_id"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Flotte invalide"})
	}
	targetID, err := uuid.Parse(c.QueryParam("target_id"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Cible invalide"})
	}

	db := repository.GetDB()
	var fleet domain.Fleet
	if err := db.Preload("Ships").Where("id = ?", fleetID).First(&fleet).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Flotte introuvable"})
	}
	var island domain.Island
	if err := db.Select("id", "player_id").Where("id = ?", fleet.IslandID).First(&island).Error; err != nil || island.PlayerID != player.ID {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Cette flotte ne vous appartient pas"})
	}
	target := economy.GetPveTargetByUUID(player.ID, targetID)
	if target == nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Cible PvE introuvable ou expirée"})
	}
	if target.Boss {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Le boss ne rend pas les coups : voir /events/boss/estimate"})
	}

	var captains []domain.Captain
	db.Where("player_id = ?", player.ID).Find(&captains)
	captain := economy.FleetCaptain(&fleet, captains)

	return c.JSON(http.StatusOK, economy.EstimatePveOddsWithTech(&fleet, captain, target, economy.PlayerTechMods(player)))
}
