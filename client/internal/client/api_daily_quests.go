package client

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"
)

// Quêtes du jour et de la semaine (voir server/internal/api/handlers_daily_quests.go).

// ActivityChest : un coffre d'activité du jour.
type ActivityChest struct {
	Points  int         `json:"points"`
	Claimed bool        `json:"claimed"`
	Ready   bool        `json:"ready"`
	Preview []GrantLine `json:"preview"`
}

// DailyQuestsResponse : quêtes du jour, coffres, quêtes de la semaine.
type DailyQuestsResponse struct {
	Day        string          `json:"day"`
	Daily      []Quest         `json:"daily"`
	Points     int             `json:"points"`
	MaxPoints  int             `json:"max_points"`
	Chests     []ActivityChest `json:"chests"`
	Weekly     []Quest         `json:"weekly"`
	WeekPoints int             `json:"week_points"`
	ResetsAt   time.Time       `json:"resets_at"`
	WeekEndsAt time.Time       `json:"week_ends_at"`
	Claimable  int             `json:"claimable"`
	Granted    []GrantLine     `json:"granted"`
	Message    string          `json:"message"`
}

// GetDailyQuests : les quêtes du jour et de la semaine.
func (c *APIClient) GetDailyQuests() (*DailyQuestsResponse, error) {
	resp, err := c.doAuthorizedRequest("GET", "/daily-quests", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, serverError(resp, nil)
	}
	var out DailyQuestsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ClaimDailyQuest prend un coffre d'activité (chest = ses points) ou une
// quête de la semaine (weekly = son id).
func (c *APIClient) ClaimDailyQuest(chest int, weekly string) (*DailyQuestsResponse, error) {
	body := map[string]interface{}{"chest": chest, "weekly": weekly}
	b, _ := json.Marshal(body)
	resp, err := c.doAuthorizedRequest("POST", "/daily-quests/claim", bytes.NewBuffer(b))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, serverError(resp, nil)
	}
	var out DailyQuestsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}
