package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/events"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// =====================================================================
// Événements : le boss quotidien (« Capitaine des brumes »).
// Le boss apparaît dans /pve/targets (is_boss + boss), on l'attaque par
// /pve/attack comme une cible PvE. Ici : estimation des dégâts et commandes
// admin (menu F1).
// =====================================================================

// DeliverGrants : livre des objets du Sac / tickets (utilisé par events).
func DeliverGrants(tx *gorm.DB, playerID uuid.UUID, gs []economy.Grant) error {
	return deliverGrants(tx, playerID, gs)
}

// BossEstimate : dégâts attendus d'une flotte contre le boss en cours.
// GET /events/boss/estimate?fleet_id=...
func BossEstimate(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non authentifié"})
	}
	fleetID, err := uuid.Parse(c.QueryParam("fleet_id"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Flotte invalide"})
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
	var captains []domain.Captain
	db.Where("player_id = ?", player.ID).Find(&captains)
	dmg, err := events.EstimateFor(&fleet, economy.FleetCaptain(&fleet, captains))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, map[string]interface{}{
		"damage": dmg,
		"boss":   events.InfoFor(db, player.ID, island.ID),
	})
}

// AdminBossRequest : POST /admin/event/boss.
type AdminBossRequest struct {
	Action  string  `json:"action"`  // "spawn", "end" ou "set_hp"
	Minutes int     `json:"minutes"` // spawn : durée (0 = celle de la config)
	HP      float64 `json:"hp"`      // set_hp
}

// AdminBoss : faire apparaître le boss à volonté, le terminer, changer ses PV.
func AdminBoss(c echo.Context) error {
	admin := auth.GetAuthenticatedPlayer(c)
	if err := checkDevAdmin(admin); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Accès refusé: admin uniquement"})
	}
	req := new(AdminBossRequest)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	db := repository.GetDB()
	b := events.BossConfig()
	now := time.Now()
	switch req.Action {
	case "spawn":
		mins := req.Minutes
		if mins <= 0 {
			mins = b.DurationMinutes
		}
		if mins > 24*60 {
			mins = 24 * 60
		}
		inst, err := events.Spawn(db, now, now.Add(time.Duration(mins)*time.Minute), true)
		if err != nil {
			return c.JSON(http.StatusConflict, map[string]string{"error": err.Error()})
		}
		fmt.Printf("[ADMIN] %s fait apparaître le boss (%d min)\n", admin.Username, mins)
		return c.JSON(http.StatusOK, map[string]string{"message": fmt.Sprintf("%s apparu pour %d min : %.0f PV", b.Name, mins, inst.HPMax)})
	case "end":
		if events.Current() == nil {
			return c.JSON(http.StatusConflict, map[string]string{"error": events.ErrNoBoss.Error()})
		}
		if err := events.End(db, now); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
		}
		fmt.Printf("[ADMIN] %s termine le boss\n", admin.Username)
		return c.JSON(http.StatusOK, map[string]string{"message": "Événement terminé, récompenses envoyées"})
	case "set_hp":
		if req.HP <= 0 {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "PV invalides"})
		}
		if err := events.SetHP(db, req.HP); err != nil {
			return c.JSON(http.StatusConflict, map[string]string{"error": err.Error()})
		}
		return c.JSON(http.StatusOK, map[string]string{"message": fmt.Sprintf("PV du boss : %.0f", req.HP)})
	}
	return c.JSON(http.StatusBadRequest, map[string]string{"error": "Action inconnue"})
}

// AdminBossStatus : état du boss pour le menu F1. GET /admin/event/boss.
func AdminBossStatus(c echo.Context) error {
	if err := checkDevAdmin(auth.GetAuthenticatedPlayer(c)); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Accès refusé: admin uniquement"})
	}
	b := events.BossConfig()
	out := map[string]interface{}{"name": b.Name, "active": false, "duration_minutes": b.DurationMinutes, "start_at": b.StartAt}
	if cur := events.Current(); cur != nil {
		out["active"] = true
		out["hp"] = cur.HP
		out["hp_max"] = cur.HPMax
		out["ends_at"] = cur.EndsAt
		out["manual"] = cur.Manual
	}
	return c.JSON(http.StatusOK, out)
}
