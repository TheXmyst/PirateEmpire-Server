package client

import "github.com/google/uuid"

// StatBlock : stats de duel d'un capitaine (Crit en %).
type StatBlock struct {
	HP   int     `json:"hp"`
	Atk  int     `json:"atk"`
	Def  int     `json:"def"`
	Spd  int     `json:"spd"`
	Crit float64 `json:"crit"`
}

// CaptainStats : stats d'un capitaine, sans et avec équipement.
type CaptainStats struct {
	Profile    string    `json:"profile"`
	Base       StatBlock `json:"base"`
	Gear       StatBlock `json:"gear"`
	Total      StatBlock `json:"total"`
	Power      int       `json:"power"`
	EquipSlots []string  `json:"equip_slots"`
}

// EquippedItem : une pièce portée par un capitaine.
type EquippedItem struct {
	Slot   string   `json:"slot"`
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Rarity string   `json:"rarity"`
	Lines  []string `json:"lines"`
}

// EquipResponse : équipement et stats à jour, et le Sac.
type EquipResponse struct {
	Message   string         `json:"message"`
	Equipment []EquippedItem `json:"equipment"`
	Stats     CaptainStats   `json:"stats"`
	Inventory Inventory      `json:"inventory"`
}

// EquipCaptain équipe une pièce du Sac (l'ancienne de l'emplacement revient dans le Sac).
func (c *APIClient) EquipCaptain(captainID uuid.UUID, itemID string) (*EquipResponse, error) {
	var out EquipResponse
	body := map[string]interface{}{"captain_id": captainID.String(), "item_id": itemID}
	if err := c.postJSON("/captains/equip", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UnequipCaptain retire la pièce d'un emplacement (elle revient dans le Sac).
func (c *APIClient) UnequipCaptain(captainID uuid.UUID, slot string) (*EquipResponse, error) {
	var out EquipResponse
	body := map[string]interface{}{"captain_id": captainID.String(), "slot": slot}
	if err := c.postJSON("/captains/unequip", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
