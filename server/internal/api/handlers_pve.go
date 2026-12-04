package api

import (
	"fmt"
	"net/http"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/events"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/labstack/echo/v4"
)

// GetPveTargetsRequest is the request for GET /pve/targets
// No body needed, player ID comes from auth context

// GetPveTargetsResponse is the response for GET /pve/targets
type GetPveTargetsResponse struct {
	Targets []dto.PveTargetDTO `json:"targets"`
}

// GetPveTargets returns the PVE targets (configs/pve.json : cibles par palier) for the authenticated player's island
func GetPveTargets(c echo.Context) error {
	// Get authenticated player
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non authentifié"})
	}
	playerID := player.ID

	db := repository.GetDB()

	// Load player's island
	var island domain.Island
	if err := db.Where("player_id = ?", playerID).First(&island).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}

	// Get PVE targets (from cache or generate new)
	targets := economy.GetPveTargets(playerID, island.X, island.Y)
	if tutorialWantsWreck(db, playerID) {
		// Tutoriel : un « Navire perdu » attend tout près de l'île.
		economy.EnsureTutorialWreck(playerID)
		targets = economy.GetPveTargets(playerID, island.X, island.Y)
	}

	// Convert to DTOs
	targetDTOs := make([]dto.PveTargetDTO, len(targets))
	for i, target := range targets {
		if targetDTO := target.ToDTO(); targetDTO != nil {
			targetDTOs[i] = *targetDTO
		}
	}

	// Boss de l'événement quotidien : le même pour tout le monde.
	if bt := events.Target(); bt != nil {
		if d := bt.ToDTO(); d != nil {
			d.Boss = events.InfoFor(db, playerID, island.ID)
			if d.Boss != nil {
				targetDTOs = append(targetDTOs, *d)
			}
		}
	}

	// Log Sample (SSOT Validation)
	if len(targetDTOs) > 0 {
		fmt.Printf("[PVE_TARGETS] count=%d sample_id=%s\n", len(targetDTOs), targetDTOs[0].ID)
	}

	return c.JSON(http.StatusOK, GetPveTargetsResponse{
		Targets: targetDTOs,
	})
}
