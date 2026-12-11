package api

// Composition d'une flotte au port : nommer le navire amiral, retirer un
// navire, remplacer un navire par un autre (demande de Kevin, 04/12/2026).
//
// Règles communes : la flotte appartient au joueur, elle est au port et pas
// verrouillée par un engagement.

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

type fleetShipRequest struct {
	FleetID   uuid.UUID `json:"fleet_id"`
	ShipID    uuid.UUID `json:"ship_id"`
	NewShipID uuid.UUID `json:"new_ship_id"` // replace-ship seulement
}

// fleetShipError : refus lisible par le joueur, avec son code HTTP.
type fleetShipError struct {
	status int
	msg    string
}

func (e *fleetShipError) Error() string { return e.msg }

func refuse(status int, msg string) error { return &fleetShipError{status, msg} }

// loadEditableFleet : flotte du joueur, au port, non verrouillée.
func loadEditableFleet(tx *gorm.DB, playerID, fleetID uuid.UUID) (*domain.Fleet, error) {
	var fleet domain.Fleet
	if err := tx.Preload("Ships").First(&fleet, "id = ?", fleetID).Error; err != nil {
		return nil, refuse(http.StatusNotFound, "Flotte introuvable")
	}
	var island domain.Island
	if err := tx.Select("id", "player_id").First(&island, "id = ?", fleet.IslandID).Error; err != nil || island.PlayerID != playerID {
		return nil, refuse(http.StatusForbidden, "Cette flotte ne t'appartient pas")
	}
	if !fleetDocked(&fleet) {
		return nil, refuse(http.StatusConflict, msgFleetAtSea)
	}
	if economy.IsFleetLocked(&fleet) {
		return nil, refuse(http.StatusConflict, "Flotte verrouillée (engagement en cours).")
	}
	return &fleet, nil
}

func shipIndex(fleet *domain.Fleet, shipID uuid.UUID) int {
	for i := range fleet.Ships {
		if fleet.Ships[i].ID == shipID {
			return i
		}
	}
	return -1
}

// CheckCargoFits : la cargaison tient-elle dans la flotte telle qu'elle sera ?
// Sinon il faut décharger d'abord. Exporté pour les tests.
func CheckCargoFits(fleet *domain.Fleet, captains []domain.Captain) error {
	capacity, used, _ := economy.ComputeFleetPayload(fleet)
	capacity *= 1 + economy.ComputeCaptainEffects(economy.FleetCaptain(fleet, captains)).CargoPct
	if used > capacity+0.001 {
		return refuse(http.StatusConflict, fmt.Sprintf(
			"La cargaison (%.0f) ne tiendrait plus dans la flotte (%.0f de place). Décharge d'abord au port.", used, capacity))
	}
	return nil
}

// saveFlagship enregistre le navire amiral d'une flotte (nil = aucun).
func saveFlagship(tx *gorm.DB, fleetID uuid.UUID, shipID *uuid.UUID) error {
	return tx.Model(&domain.Fleet{}).Where("id = ?", fleetID).UpdateColumn("flagship_ship_id", nullableID(shipID)).Error
}

// runFleetShipAction : authentification, transaction et réponse communes.
func runFleetShipAction(c echo.Context, okMsg string, fn func(tx *gorm.DB, playerID uuid.UUID, req *fleetShipRequest) error) error {
	req := new(fleetShipRequest)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		return fn(tx, player.ID, req)
	})
	if err != nil {
		var fe *fleetShipError
		if errors.As(err, &fe) {
			return c.JSON(fe.status, map[string]string{"error": fe.msg})
		}
		fmt.Printf("[FLEET] %s: %v\n", c.Path(), err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, map[string]string{"message": okMsg})
}

func playerCaptains(tx *gorm.DB, playerID uuid.UUID) []domain.Captain {
	var caps []domain.Captain
	tx.Where("player_id = ?", playerID).Find(&caps)
	return caps
}

// SetFlagship : POST /fleets/set-flagship {fleet_id, ship_id}.
// Le navire doit avoir un capitaine : c'est lui qui commande la flotte.
func SetFlagship(c echo.Context) error {
	return runFleetShipAction(c, "Nouveau navire amiral", func(tx *gorm.DB, playerID uuid.UUID, req *fleetShipRequest) error {
		fleet, err := loadEditableFleet(tx, playerID, req.FleetID)
		if err != nil {
			return err
		}
		i := shipIndex(fleet, req.ShipID)
		if i < 0 {
			return refuse(http.StatusBadRequest, "Ce navire n'est pas dans cette flotte")
		}
		ship := &fleet.Ships[i]
		hasCaptain := ship.CaptainID != nil
		if !hasCaptain {
			var n int64
			tx.Model(&domain.Captain{}).Where("assigned_ship_id = ?", ship.ID).Count(&n)
			hasCaptain = n > 0
		}
		if !hasCaptain {
			return refuse(http.StatusConflict, "Ce navire n'a pas de capitaine : assigne-lui un capitaine avant d'en faire ton navire amiral.")
		}
		fmt.Printf("[FLEET] set-flagship fleet=%s ship=%s\n", fleet.ID, ship.ID)
		return saveFlagship(tx, fleet.ID, &ship.ID)
	})
}

// RemoveShipFromFleet : POST /fleets/remove-ship {fleet_id, ship_id}.
// Le navire reste au port avec son capitaine et ses matelots.
func RemoveShipFromFleet(c echo.Context) error {
	return runFleetShipAction(c, "Navire retiré de la flotte", func(tx *gorm.DB, playerID uuid.UUID, req *fleetShipRequest) error {
		fleet, err := loadEditableFleet(tx, playerID, req.FleetID)
		if err != nil {
			return err
		}
		i := shipIndex(fleet, req.ShipID)
		if i < 0 {
			return refuse(http.StatusBadRequest, "Ce navire n'est pas dans cette flotte")
		}
		after := *fleet
		after.Ships = append(append([]domain.Ship{}, fleet.Ships[:i]...), fleet.Ships[i+1:]...)
		if err := CheckCargoFits(&after, playerCaptains(tx, playerID)); err != nil {
			return err
		}
		if err := tx.Model(&domain.Ship{}).Where("id = ?", req.ShipID).UpdateColumn("fleet_id", nil).Error; err != nil {
			return err
		}
		// Le navire amiral est parti : le suivant avec capitaine prend le relais.
		if fleet.FlagshipShipID != nil && *fleet.FlagshipShipID == req.ShipID {
			after.FlagshipShipID = nil
		}
		if want, fix := economy.FlagshipFix(&after); fix {
			if err := saveFlagship(tx, fleet.ID, want); err != nil {
				return err
			}
		}
		fmt.Printf("[FLEET] remove-ship fleet=%s ship=%s\n", fleet.ID, req.ShipID)
		return nil
	})
}

// ReplaceShipInFleet : POST /fleets/replace-ship {fleet_id, ship_id, new_ship_id}.
// Retire ship_id et met new_ship_id (un navire libre au port) à sa place. Si
// le navire retiré était l'amiral, le nouveau le devient (s'il a un capitaine).
func ReplaceShipInFleet(c echo.Context) error {
	return runFleetShipAction(c, "Navire remplacé", func(tx *gorm.DB, playerID uuid.UUID, req *fleetShipRequest) error {
		fleet, err := loadEditableFleet(tx, playerID, req.FleetID)
		if err != nil {
			return err
		}
		i := shipIndex(fleet, req.ShipID)
		if i < 0 {
			return refuse(http.StatusBadRequest, "Ce navire n'est pas dans cette flotte")
		}
		var newShip domain.Ship
		if err := tx.First(&newShip, "id = ? AND player_id = ?", req.NewShipID, playerID).Error; err != nil {
			return refuse(http.StatusNotFound, "Navire introuvable")
		}
		if newShip.State == "UnderConstruction" {
			return refuse(http.StatusBadRequest, "Le navire est en cours de construction")
		}
		if newShip.State == domain.ShipStateGuildHangar {
			return refuse(http.StatusConflict, "Ce navire est au hangar de guilde : reprends-le d'abord (menu Guilde)")
		}
		if newShip.FleetID != nil {
			return refuse(http.StatusConflict, "Ce navire est déjà dans une flotte : retire-le d'abord")
		}
		if newShip.IslandID != fleet.IslandID {
			return refuse(http.StatusBadRequest, "Ce navire n'est pas à ce port")
		}

		after := *fleet
		after.Ships = append([]domain.Ship{}, fleet.Ships...)
		after.Ships[i] = newShip
		wasFlagship := fleet.FlagshipShipID != nil && *fleet.FlagshipShipID == req.ShipID
		if wasFlagship {
			id := newShip.ID
			after.FlagshipShipID = &id
		}
		if err := CheckCargoFits(&after, playerCaptains(tx, playerID)); err != nil {
			return err
		}
		if err := tx.Model(&domain.Ship{}).Where("id = ?", req.ShipID).UpdateColumn("fleet_id", nil).Error; err != nil {
			return err
		}
		if err := tx.Model(&domain.Ship{}).Where("id = ?", newShip.ID).UpdateColumn("fleet_id", fleet.ID).Error; err != nil {
			return err
		}
		flagship := after.FlagshipShipID
		if want, fix := economy.FlagshipFix(&after); fix {
			flagship = want
		}
		if wasFlagship || flagship != fleet.FlagshipShipID {
			if err := saveFlagship(tx, fleet.ID, flagship); err != nil {
				return err
			}
		}
		fmt.Printf("[FLEET] replace-ship fleet=%s out=%s in=%s\n", fleet.ID, req.ShipID, newShip.ID)
		return nil
	})
}
