package client

import "github.com/google/uuid"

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
