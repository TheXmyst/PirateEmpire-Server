package client

import (
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
)

// ShipCatalogEntry : un navire de server/configs/ships.json (GET /ships/catalog).
type ShipCatalogEntry struct {
	Name                  string                          `json:"name"`
	Role                  string                          `json:"role"`
	MaxHealth             float64                         `json:"max_health"`
	CargoCapacity         float64                         `json:"cargo_capacity"`
	HarvestPower          float64                         `json:"harvest_power"`
	BaseSpeed             float64                         `json:"base_speed"`
	BuildTime             int                             `json:"build_time"`
	Cost                  map[domain.ResourceType]float64 `json:"cost"`
	RequiredShipyardLevel int                             `json:"required_shipyard_level"`
	RequiredTechID        string                          `json:"required_tech"`
	Firepower             float64                         `json:"firepower"`
	Armor                 float64                         `json:"armor"`
	Evasion               float64                         `json:"evasion"`
	RumPerHour            float64                         `json:"rum_per_hour"`
}

// GetShipCatalog : les navires tels que le serveur les fait payer.
func (c *APIClient) GetShipCatalog() (map[string]ShipCatalogEntry, error) {
	var out struct {
		Ships map[string]ShipCatalogEntry `json:"ships"`
	}
	if err := c.getJSON("/ships/catalog", &out); err != nil {
		return nil, err
	}
	return out.Ships, nil
}

// RepairResult : aperçu ou réparation (server/internal/api/handlers_ship_repair.go).
type RepairResult struct {
	Message string                          `json:"message"`
	Done    bool                            `json:"done"`
	Ships   int                             `json:"ships"`
	Cost    map[domain.ResourceType]float64 `json:"cost"`
	Missing map[domain.ResourceType]float64 `json:"missing"`
}

// RepairFleet : confirm=false renvoie le prix, confirm=true répare tout de suite.
func (c *APIClient) RepairFleet(fleetID uuid.UUID, confirm bool) (*RepairResult, error) {
	var out RepairResult
	if err := c.postJSON("/ships/repair", map[string]interface{}{"fleet_id": fleetID.String(), "confirm": confirm}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
