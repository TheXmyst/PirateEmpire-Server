package client

import (
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
)

// Composition d'une flotte au port (voir server/internal/api/handlers_fleet_ships.go).

type fleetShipMsg struct {
	Message string `json:"message"`
}

// SetFlagship : le navire (avec capitaine) devient le navire amiral.
func (c *APIClient) SetFlagship(fleetID, shipID uuid.UUID) error {
	var out fleetShipMsg
	return c.postJSON("/fleets/set-flagship", map[string]string{"fleet_id": fleetID.String(), "ship_id": shipID.String()}, &out)
}

// RemoveShipFromFleet : le navire quitte la flotte et reste au port.
func (c *APIClient) RemoveShipFromFleet(fleetID, shipID uuid.UUID) error {
	var out fleetShipMsg
	return c.postJSON("/fleets/remove-ship", map[string]string{"fleet_id": fleetID.String(), "ship_id": shipID.String()}, &out)
}

// ReplaceShipInFleet : newShipID (libre au port) prend la place de shipID.
func (c *APIClient) ReplaceShipInFleet(fleetID, shipID, newShipID uuid.UUID) error {
	var out fleetShipMsg
	return c.postJSON("/fleets/replace-ship", map[string]string{
		"fleet_id": fleetID.String(), "ship_id": shipID.String(), "new_ship_id": newShipID.String(),
	}, &out)
}

// DismantleResult : aperçu ou résultat d'un démontage (voir
// server/internal/api/handlers_ship_dismantle.go).
type DismantleResult struct {
	Message  string                          `json:"message"`
	Done     bool                            `json:"done"`
	ShipName string                          `json:"ship_name"`
	ShipType string                          `json:"ship_type"`
	Refund   map[domain.ResourceType]float64 `json:"refund"`
	Added    map[domain.ResourceType]float64 `json:"added"`
	Lost     map[domain.ResourceType]float64 `json:"lost"`
	Captain  string                          `json:"captain"`
	Militia  int                             `json:"militia"`
}

// DismantleShip : confirm=false renvoie l'aperçu, confirm=true démonte.
func (c *APIClient) DismantleShip(shipID uuid.UUID, confirm bool) (*DismantleResult, error) {
	var out DismantleResult
	if err := c.postJSON("/ships/dismantle", map[string]interface{}{"ship_id": shipID.String(), "confirm": confirm}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
