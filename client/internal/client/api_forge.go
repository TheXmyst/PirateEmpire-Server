package client

import (
	"encoding/json"
	"net/http"
)

// Forge : fusion de 2 pièces d'équipement identiques (voir server/internal/api/handlers_forge.go).

// ForgeFusionRule : une fusion possible (rareté de départ -> rareté suivante).
type ForgeFusionRule struct {
	From   string  `json:"from"`
	To     string  `json:"to"`
	Chance float64 `json:"chance"`
	Pearls int     `json:"pearls"`
}

// ForgeInfo : état de la forge du joueur.
type ForgeInfo struct {
	Level   int               `json:"level"`
	Pearls  int               `json:"pearls"`
	Fusions []ForgeFusionRule `json:"fusions"`
}

// ForgeFuseResponse : résultat d'une fusion.
type ForgeFuseResponse struct {
	Success   bool           `json:"success"`
	Message   string         `json:"message"`
	Result    *InventoryItem `json:"result,omitempty"`
	Chance    float64        `json:"chance"`
	Spent     int            `json:"pearls_spent"`
	Forge     ForgeInfo      `json:"forge"`
	Inventory Inventory      `json:"inventory"`
}

// GetForge : niveau de la forge, perles et règles de fusion.
func (c *APIClient) GetForge() (*ForgeInfo, error) {
	resp, err := c.doAuthorizedRequest("GET", "/forge", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, serverError(resp, nil)
	}
	var out ForgeInfo
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// FuseEquipment : fusionne 2 exemplaires de la pièce itemID.
func (c *APIClient) FuseEquipment(itemID string) (*ForgeFuseResponse, error) {
	var out ForgeFuseResponse
	if err := c.postJSON("/forge/fuse", map[string]string{"item_id": itemID}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DevGrantPearls : (dev) ajoute des perles de corail.
func (c *APIClient) DevGrantPearls(amount int) (*ForgeInfo, error) {
	var out ForgeInfo
	if err := c.postJSON("/dev/grant-pearls", map[string]int{"amount": amount}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
