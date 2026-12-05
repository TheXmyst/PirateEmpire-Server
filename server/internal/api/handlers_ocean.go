package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/ocean"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// OceanResponse : ce qu'il faut au client pour dessiner l'océan primordial.
type OceanResponse struct {
	// Passage de la mer du joueur (coordonnées de sa mer).
	SeaGateX float64 `json:"sea_gate_x"`
	SeaGateY float64 `json:"sea_gate_y"`
	// Porte de sa mer dans l'océan.
	MyGate ocean.Gate `json:"my_gate"`
	// Toutes les portes de l'océan (une par mer).
	Gates []ocean.Gate `json:"gates"`
	// Raison pour laquelle le joueur ne peut pas encore entrer ("" = il peut).
	Blocked string `json:"blocked,omitempty"`
}

// GetOcean : GET /ocean
func GetOcean(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non autorisé"})
	}
	db := repository.GetDB()
	var island domain.Island
	if err := db.Preload("Player").Preload("Buildings").Where("player_id = ?", player.ID).First(&island).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}
	my, _ := ocean.GateOf(island.SeaID)
	return c.JSON(http.StatusOK, OceanResponse{
		SeaGateX: ocean.SeaGateX,
		SeaGateY: ocean.SeaGateY,
		MyGate:   my,
		Gates:    ocean.Gates(),
		Blocked:  oceanEntryBlock(&island, time.Now()),
	})
}

// oceanEntryBlock : un joueur sous protection débutant n'entre pas dans
// l'océan (il ne pourrait pas y être attaqué, ce serait injuste).
func oceanEntryBlock(island *domain.Island, now time.Time) string {
	if island.Player.IsAdmin {
		return ""
	}
	if economy.IsBeginnerProtected(&island.Player, economy.TownHallLevel(island), now) {
		return fmt.Sprintf("L'océan primordial est réservé aux pirates aguerris : reviens après ta protection débutant (le %s, ou Hôtel de Ville niveau %d).",
			economy.BeginnerProtectionEndsAt(&island.Player).Format("02/01 à 15h04"), economy.BeginnerProtectionMaxTownHall)
	}
	return ""
}

type PassGateRequest struct {
	FleetID string `json:"fleet_id"`
}

// PassGate : POST /fleets/gate. La flotte file vers le passage de la zone où
// elle se trouve (mer -> océan, ou océan -> sa mer) et le franchit en
// arrivant (voir engine.passGate).
func PassGate(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non autorisé"})
	}
	var req PassGateRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	fleetID, err := uuid.Parse(req.FleetID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Flotte invalide"})
	}

	db := repository.GetDB()
	var fleet domain.Fleet
	if err := db.Preload("Ships").First(&fleet, "id = ?", fleetID).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Flotte introuvable"})
	}
	var island domain.Island
	if err := db.Preload("Player").Preload("Buildings").First(&island, "id = ?", fleet.IslandID).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Île introuvable"})
	}
	if island.PlayerID != player.ID {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Cette flotte ne t'appartient pas"})
	}
	if len(fleet.Ships) == 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "La flotte est vide"})
	}
	if fleet.BlocksOrders() {
		return c.JSON(http.StatusConflict, map[string]string{"error": "La flotte est occupée par un combat"})
	}
	if fleet.State == domain.FleetStateIdle {
		if msg := injuredCaptainBlock(db, &fleet); msg != "" {
			return c.JSON(http.StatusConflict, map[string]string{"error": msg})
		}
	}

	var gx, gy float64
	if fleet.InOcean() {
		g, ok := ocean.GateOf(island.SeaID)
		if !ok {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Porte de ta mer introuvable, réessaie"})
		}
		gx, gy = g.X, g.Y
	} else {
		if msg := oceanEntryBlock(&island, time.Now()); msg != "" {
			return c.JSON(http.StatusForbidden, map[string]string{"error": msg})
		}
		if _, ok := ocean.GateOf(island.SeaID); !ok {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Porte de ta mer introuvable, réessaie"})
		}
		gx, gy = ocean.SeaGateX, ocean.SeaGateY
	}

	// Une flotte au port part de son île.
	if fleet.State == domain.FleetStateIdle {
		for i := range fleet.Ships {
			fleet.Ships[i].X = float64(island.X)
			fleet.Ships[i].Y = float64(island.Y)
		}
	}

	tx, ty := int(gx), int(gy)
	fleet.State = domain.FleetStateMoving
	fleet.FreeNav = true
	fleet.GateTransit = true
	fleet.TargetX, fleet.TargetY = &tx, &ty
	fleet.StationedNodeID = nil
	fleet.StationedAt = nil

	err = db.Transaction(func(t *gorm.DB) error {
		for i := range fleet.Ships {
			if err := t.Save(&fleet.Ships[i]).Error; err != nil {
				return err
			}
		}
		return t.Save(&fleet).Error
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	dest := "l'océan primordial"
	if fleet.InOcean() {
		dest = "ta mer"
	}
	fmt.Printf("[OCEAN] fleet=%s heading to gate (%d,%d) zone=%q\n", fleet.ID, tx, ty, fleet.Zone)
	return c.JSON(http.StatusOK, map[string]interface{}{
		"message":  "Cap sur le passage vers " + dest + " !",
		"target_x": tx,
		"target_y": ty,
	})
}

// crossSeaBlock : pour l'instant, on n'attaque que les îles de sa propre mer,
// et pas depuis l'océan (les raids entre mers arriveront à l'étape 3).
func crossSeaBlock(from *domain.Island, fleet *domain.Fleet, target *domain.Island) string {
	if fleet != nil && fleet.InOcean() {
		return "Ta flotte est dans l'océan primordial : rentre dans ta mer pour attaquer une île."
	}
	if from.SeaID != target.SeaID {
		return "Cette île est dans une autre mer : les raids entre mers arrivent bientôt !"
	}
	return ""
}
