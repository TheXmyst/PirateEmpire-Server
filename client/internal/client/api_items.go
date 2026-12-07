package client

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// Sac (inventaire) et accélérateurs (voir server/internal/api/handlers_items.go).

// ItemGrant : une ligne de récompense (objet ou ressource).
type ItemGrant struct {
	Item     string  `json:"item,omitempty"`
	Resource string  `json:"res,omitempty"`
	Qty      float64 `json:"qty"`
}

// InventoryItem : un objet du Sac.
type InventoryItem struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"` // speedup, resource, chest, shield
	Qty         int      `json:"qty"`
	Usable      bool     `json:"usable"`
	Seconds     int      `json:"seconds,omitempty"`
	Scope       string   `json:"scope,omitempty"` // any, building, research
	Resource    string   `json:"resource,omitempty"`
	Amount      float64  `json:"amount,omitempty"`
	Rarity      string   `json:"rarity,omitempty"`  // tickets garantis (legendary, ultra)
	Percent     float64  `json:"percent,omitempty"` // boosts de production
	Slot        string   `json:"slot,omitempty"`    // équipement de capitaine
	Lines       []string `json:"lines,omitempty"`   // équipement : ce que donne la pièce
}

// Inventory : contenu du Sac.
type Inventory struct {
	Items             []InventoryItem `json:"items"`
	Tickets           int             `json:"tickets"`
	FreeFinishSeconds int             `json:"free_finish_seconds"`
	CoralPearls       int             `json:"coral_pearls"`
}

// UseItemResponse : résultat d'un objet utilisé.
type UseItemResponse struct {
	Message   string      `json:"message"`
	Granted   []ItemGrant `json:"granted"`
	Inventory Inventory   `json:"inventory"`
}

// SpeedupResponse : nouvel état d'un chrono accéléré.
type SpeedupResponse struct {
	Finished         bool           `json:"finished"`
	RemainingSeconds int            `json:"remaining_seconds"`
	Used             map[string]int `json:"used"`
	Inventory        Inventory      `json:"inventory"`
}

func (c *APIClient) postJSON(path string, body interface{}, out interface{}) error {
	b, _ := json.Marshal(body)
	resp, err := c.doAuthorizedRequest("POST", path, bytes.NewBuffer(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return serverError(resp, nil)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// GetInventory : le Sac du joueur.
func (c *APIClient) GetInventory() (*Inventory, error) {
	resp, err := c.doAuthorizedRequest("GET", "/inventory", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, serverError(resp, nil)
	}
	var out Inventory
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UseItem utilise qty exemplaires d'un objet du Sac (caisse, coffre, bouclier).
func (c *APIClient) UseItem(itemID string, qty int) (*UseItemResponse, error) {
	var out UseItemResponse
	if err := c.postJSON("/items/use", map[string]interface{}{"item_id": itemID, "qty": qty}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UseItemOn utilise un objet sur un bâtiment (boost de production).
func (c *APIClient) UseItemOn(itemID, buildingID string) (*UseItemResponse, error) {
	var out UseItemResponse
	body := map[string]interface{}{"item_id": itemID, "qty": 1, "building_id": buildingID}
	if err := c.postJSON("/items/use", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SpeedupTimer accélère un chrono (kind : building, research, ship, militia).
// free : fin gratuite (moins de 5 min) ; sinon le serveur choisit les
// accélérateurs qui gâchent le moins.
func (c *APIClient) SpeedupTimer(kind, id string, free bool) (*SpeedupResponse, error) {
	body := map[string]interface{}{"kind": kind, "id": id, "free": free, "auto": !free}
	var out SpeedupResponse
	if err := c.postJSON("/timers/speedup", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AdminItem : un objet que l'admin peut donner (menu F1).
type AdminItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// AdminItems : catalogue des objets (admin seulement).
func (c *APIClient) AdminItems() ([]AdminItem, int, error) {
	var out struct {
		Items  []AdminItem `json:"items"`
		MaxQty int         `json:"max_qty"`
	}
	if err := c.getJSON("/admin/items", &out); err != nil {
		return nil, 0, err
	}
	return out.Items, out.MaxQty, nil
}

// AdminGiveItems donne qty exemplaires d'un objet à un joueur (vide = soi).
func (c *APIClient) AdminGiveItems(username, itemID string, qty int) (string, error) {
	var out struct {
		Message string `json:"message"`
	}
	body := map[string]interface{}{"username": username, "item_id": itemID, "qty": qty}
	if err := c.postJSON("/admin/give-items", body, &out); err != nil {
		return "", err
	}
	return out.Message, nil
}
