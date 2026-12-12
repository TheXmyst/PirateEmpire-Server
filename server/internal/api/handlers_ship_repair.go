package api

// Réparation payante des navires (audit du 11/12/2026).
//
// POST /ships/repair {fleet_id | ship_id, confirm}
//   - fleet_id : tous les navires abîmés de la flotte (au port) ;
//   - ship_id  : un seul navire (au port) ;
//   - confirm=false : aperçu du prix, rien ne change.
//
// Les dégâts restent sur la coque après un combat. Au port, la coque se
// répare seule de 1 % par minute ; cette route répare tout de suite contre
// des ressources (economy.ShipRepairCost).

import (
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

type repairRequest struct {
	FleetID uuid.UUID `json:"fleet_id"`
	ShipID  uuid.UUID `json:"ship_id"`
	Confirm bool      `json:"confirm"`
}

// RepairResult : réponse (aperçu ou réparation faite).
type RepairResult struct {
	Message   string                          `json:"message"`
	Done      bool                            `json:"done"`
	Ships     int                             `json:"ships"`   // navires à réparer
	Cost      map[domain.ResourceType]float64 `json:"cost"`    // prix total
	Missing   map[domain.ResourceType]float64 `json:"missing"` // ce qui manque
	Resources map[domain.ResourceType]float64 `json:"resources"`
}

func RepairShips(c echo.Context) error {
	req := new(repairRequest)
	if err := c.Bind(req); err != nil || (req.FleetID == uuid.Nil && req.ShipID == uuid.Nil) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	tech := economy.PlayerTechMods(player)

	var res RepairResult
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		var ships []domain.Ship
		if req.FleetID != uuid.Nil {
			var fleet domain.Fleet
			if err := tx.Preload("Ships").First(&fleet, "id = ?", req.FleetID).Error; err != nil {
				return refuse(http.StatusNotFound, "Flotte introuvable")
			}
			if fleet.State != domain.FleetStateIdle {
				return refuse(http.StatusConflict, "La flotte doit être au port pour être réparée")
			}
			ships = fleet.Ships
		} else {
			var ship domain.Ship
			if err := tx.First(&ship, "id = ? AND player_id = ?", req.ShipID, player.ID).Error; err != nil {
				return refuse(http.StatusNotFound, "Navire introuvable")
			}
			if ship.FleetID != nil {
				var fleet domain.Fleet
				if tx.First(&fleet, "id = ?", *ship.FleetID).Error == nil && fleet.State != domain.FleetStateIdle {
					return refuse(http.StatusConflict, "Le navire doit être au port pour être réparé")
				}
			}
			ships = []domain.Ship{ship}
		}
		var island domain.Island
		islandID := uuid.Nil
		if len(ships) > 0 {
			islandID = ships[0].IslandID
		}
		if err := tx.First(&island, "id = ? AND player_id = ?", islandID, player.ID).Error; err != nil {
			return refuse(http.StatusForbidden, "Ces navires ne t'appartiennent pas")
		}
		if island.Resources == nil {
			island.Resources = map[domain.ResourceType]float64{}
		}

		res.Cost, res.Missing = map[domain.ResourceType]float64{}, map[domain.ResourceType]float64{}
		var todo []domain.Ship
		for _, s := range ships {
			if s.IslandID != island.ID || s.State == "UnderConstruction" || economy.HullDamageShare(&s) <= 0 {
				continue
			}
			todo = append(todo, s)
			for r, v := range economy.ShipRepairCost(&s, tech) {
				res.Cost[r] += v
			}
		}
		res.Ships = len(todo)
		for r, v := range res.Cost {
			if miss := v - island.Resources[r]; miss > 0 {
				res.Missing[r] = math.Ceil(miss)
			}
		}
		res.Resources = island.Resources
		if len(todo) == 0 {
			res.Message = "Rien à réparer"
			return nil
		}
		if !req.Confirm {
			res.Message = "Aperçu"
			return nil
		}
		if len(res.Missing) > 0 {
			return refuse(http.StatusBadRequest, "Pas assez de ressources pour réparer")
		}
		for r, v := range res.Cost {
			island.Resources[r] -= v
		}
		_ = island.BeforeSave(tx)
		if err := tx.Model(&domain.Island{}).Where("id = ?", island.ID).Update("resources", island.ResourcesJSON).Error; err != nil {
			return err
		}
		for _, s := range todo {
			if err := tx.Model(&domain.Ship{}).Where("id = ?", s.ID).Update("health", s.MaxHealth).Error; err != nil {
				return err
			}
		}
		res.Done = true
		res.Resources = island.Resources
		res.Message = fmt.Sprintf("%d navire(s) réparé(s)", len(todo))
		fmt.Printf("[SHIP_REPAIR] player=%s ships=%d cost=%v\n", player.ID, len(todo), res.Cost)
		return nil
	})
	if err != nil {
		var fe *fleetShipError
		if errors.As(err, &fe) {
			return c.JSON(fe.status, map[string]string{"error": fe.msg})
		}
		fmt.Printf("[SHIP] repair: %v\n", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, res)
}
