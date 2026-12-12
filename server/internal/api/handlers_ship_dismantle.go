package api

// Démontage d'un navire au Chantier naval (demande de Kevin, 11/12/2026).
//
// POST /ships/dismantle {ship_id, confirm}
//   - confirm=false : aperçu, rien ne change (ce qu'on récupère, ce qui
//     déborderait de l'entrepôt, capitaine et matelots rendus).
//   - confirm=true  : le navire est démonté pour de bon.
//
// Règles : le navire est au port, hors flotte, construction terminée. On
// récupère DismantleRefundPct % de son coût, plafonné par l'entrepôt (le
// surplus est perdu, l'aperçu le dit). Le capitaine redevient libre et les
// matelots retournent dans la réserve de l'île.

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

// DismantleRefundPct : part du coût de construction rendue au démontage.
const DismantleRefundPct = 50

type dismantleRequest struct {
	ShipID  uuid.UUID `json:"ship_id"`
	Confirm bool      `json:"confirm"`
}

// DismantleResult : réponse (aperçu ou démontage effectué).
type DismantleResult struct {
	Message   string                          `json:"message"`
	Done      bool                            `json:"done"`
	ShipName  string                          `json:"ship_name"`
	ShipType  string                          `json:"ship_type"`
	Refund    map[domain.ResourceType]float64 `json:"refund"`    // 50 % du coût
	Added     map[domain.ResourceType]float64 `json:"added"`     // ce qui entre dans l'entrepôt
	Lost      map[domain.ResourceType]float64 `json:"lost"`      // surplus perdu (entrepôt plein)
	Captain   string                          `json:"captain"`   // nom du capitaine libéré ("" si aucun)
	Militia   int                             `json:"militia"`   // matelots rendus à l'île
	Resources map[domain.ResourceType]float64 `json:"resources"` // ressources de l'île après coup
}

// DismantleRefund : ressources rendues pour un type de navire (arrondi à l'unité inférieure).
func DismantleRefund(shipType string) (map[domain.ResourceType]float64, error) {
	stats, err := economy.GetShipStats(shipType)
	if err != nil {
		return nil, err
	}
	out := map[domain.ResourceType]float64{}
	for r, v := range stats.Cost {
		if back := math.Floor(v * DismantleRefundPct / 100); back > 0 {
			out[r] = back
		}
	}
	return out, nil
}

// splitByStorage : ce qui tient dans l'entrepôt et ce qui déborde.
func splitByStorage(refund, have, limits map[domain.ResourceType]float64) (added, lost map[domain.ResourceType]float64) {
	added, lost = map[domain.ResourceType]float64{}, map[domain.ResourceType]float64{}
	for r, v := range refund {
		room := v
		if limit, capped := limits[r]; capped {
			room = math.Max(0, math.Min(v, limit-have[r]))
		}
		added[r] = room
		if v-room > 0 {
			lost[r] = v - room
		}
	}
	return
}

func DismantleShip(c echo.Context) error {
	req := new(dismantleRequest)
	if err := c.Bind(req); err != nil || req.ShipID == uuid.Nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}

	var res DismantleResult
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		var ship domain.Ship
		if err := tx.First(&ship, "id = ? AND player_id = ?", req.ShipID, player.ID).Error; err != nil {
			return refuse(http.StatusNotFound, "Navire introuvable")
		}
		switch {
		case ship.State == "UnderConstruction":
			return refuse(http.StatusConflict, "Ce navire est encore en construction")
		case ship.State == "Destroyed" || ship.State == "Sunk":
			return refuse(http.StatusConflict, "Ce navire a déjà coulé")
		case ship.State == domain.ShipStateGuildHangar:
			return refuse(http.StatusConflict, "Ce navire est au hangar de guilde : reprends-le d'abord (menu Guilde)")
		case ship.FleetID != nil:
			return refuse(http.StatusConflict, "Sors d'abord ce navire de sa flotte (menu Flotte), puis démonte-le au port")
		}
		var island domain.Island
		if err := tx.Preload("Buildings").First(&island, "id = ? AND player_id = ?", ship.IslandID, player.ID).Error; err != nil {
			return refuse(http.StatusForbidden, "Ce navire ne t'appartient pas")
		}
		refund, err := DismantleRefund(ship.Type)
		if err != nil {
			return refuse(http.StatusBadRequest, "Type de navire inconnu")
		}
		if island.Resources == nil {
			island.Resources = map[domain.ResourceType]float64{}
		}
		limits := economy.ComputeStorageLimits(island.Buildings, player.UnlockedTechs)
		added, lost := splitByStorage(refund, island.Resources, limits)

		res = DismantleResult{ShipName: ship.Name, ShipType: ship.Type, Refund: refund, Added: added, Lost: lost,
			Militia: ship.MilitiaWarriors + ship.MilitiaArchers + ship.MilitiaGunners}
		var captain domain.Captain
		hasCaptain := false
		if ship.CaptainID != nil && tx.First(&captain, "id = ? AND player_id = ?", *ship.CaptainID, player.ID).Error == nil {
			hasCaptain = true
			res.Captain = captain.Name
		}
		if !req.Confirm {
			res.Resources = island.Resources
			res.Message = "Aperçu"
			return nil
		}

		// Supprimé une seule fois même en cas de double clic.
		del := tx.Where("id = ? AND fleet_id IS NULL", ship.ID).Delete(&domain.Ship{})
		if del.Error != nil {
			return del.Error
		}
		if del.RowsAffected == 0 {
			return refuse(http.StatusConflict, "Ce navire a déjà été démonté")
		}
		if hasCaptain {
			if err := tx.Model(&domain.Captain{}).Where("id = ?", captain.ID).UpdateColumn("assigned_ship_id", nil).Error; err != nil {
				return err
			}
		}
		// Un capitaine qui pointerait encore sur ce navire (données anciennes).
		if err := tx.Model(&domain.Captain{}).Where("assigned_ship_id = ?", ship.ID).UpdateColumn("assigned_ship_id", nil).Error; err != nil {
			return err
		}
		for r, v := range added {
			island.Resources[r] += v
		}
		if island.Crew == nil {
			island.Crew = map[domain.UnitType]int{}
		}
		island.Crew[domain.Warrior] += ship.MilitiaWarriors
		island.Crew[domain.Archer] += ship.MilitiaArchers
		island.Crew[domain.Gunner] += ship.MilitiaGunners
		_ = island.BeforeSave(tx)
		if err := tx.Model(&domain.Island{}).Where("id = ?", island.ID).Updates(map[string]interface{}{
			"resources": island.ResourcesJSON, "crew": island.CrewJSON,
		}).Error; err != nil {
			return err
		}
		res.Done = true
		res.Resources = island.Resources
		res.Message = ship.Name + " a été démonté"
		fmt.Printf("[SHIP_DISMANTLED] player=%s ship=%s type=%s added=%v lost=%v\n", player.ID, ship.ID, ship.Type, added, lost)
		return nil
	})
	if err != nil {
		var fe *fleetShipError
		if errors.As(err, &fe) {
			return c.JSON(fe.status, map[string]string{"error": fe.msg})
		}
		fmt.Printf("[SHIP] dismantle: %v\n", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, res)
}
