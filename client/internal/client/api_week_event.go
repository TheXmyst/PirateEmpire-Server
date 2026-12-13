package client

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
)

// Menu Événements (voir server/internal/api/handlers_week_event.go).

// WeekObjective : un objectif du capitaine de la semaine.
type WeekObjective struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Kind     string  `json:"kind"` // "days" ou "total"
	Progress float64 `json:"progress"`
	Target   float64 `json:"target"`
	Done     bool    `json:"done"`
	Claimed  bool    `json:"claimed"`
	Shards   int     `json:"shards"`
	Days     []bool  `json:"days"`
}

// WeekEventBonus : le gros coffre de la semaine complète.
type WeekEventBonus struct {
	Shards  int         `json:"shards"`
	Items   []GrantLine `json:"items"`
	Ready   bool        `json:"ready"`
	Claimed bool        `json:"claimed"`
}

// BossEventTier : un palier de récompense du boss.
type BossEventTier struct {
	Pct    int         `json:"pct"`
	Grants []GrantLine `json:"grants"`
}

// BossEventStatus : le boss vu depuis le menu Événements.
type BossEventStatus struct {
	Name        string           `json:"name"`
	TimesLabel  string           `json:"times_label"`
	DurationMin int              `json:"duration_minutes"`
	NextStart   time.Time        `json:"next_start"`
	NextLabel   string           `json:"next_label"` // « aujourd'hui à 20 h » (heure de Paris)
	Attempts    int              `json:"attempts_per_spawn"`
	Tiers       []BossEventTier  `json:"tiers"`
	Live        *domain.BossInfo `json:"live"`
}

// WeekEventResponse : objectifs de la semaine + boss.
type WeekEventResponse struct {
	TemplateID string          `json:"template_id"`
	Name       string          `json:"name"`
	ShortName  string          `json:"short_name"`
	Rarity     string          `json:"rarity"`
	Owns       bool            `json:"owns"`
	EndsAt     time.Time       `json:"ends_at"`
	DayIndex   int             `json:"day_index"`
	Objectives []WeekObjective `json:"objectives"`
	DoneCount  int             `json:"done_count"`
	Bonus      WeekEventBonus  `json:"bonus"`
	Claimable  int             `json:"claimable"`
	Boss       BossEventStatus `json:"boss"`
	Granted    []GrantLine     `json:"granted"`
	Message    string          `json:"message"`
}

func decodeWeekEvent(resp *http.Response) (*WeekEventResponse, error) {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, serverError(resp, nil)
	}
	var out WeekEventResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetWeekEvent : l'événement de la semaine (compte aussi la connexion du jour).
func (c *APIClient) GetWeekEvent() (*WeekEventResponse, error) {
	resp, err := c.doAuthorizedRequest("GET", "/week-event", nil)
	if err != nil {
		return nil, err
	}
	return decodeWeekEvent(resp)
}

// ClaimWeekEvent : la récompense d'un objectif, ou le coffre (bonus=true).
func (c *APIClient) ClaimWeekEvent(objective string, bonus bool) (*WeekEventResponse, error) {
	b, _ := json.Marshal(map[string]interface{}{"objective": objective, "bonus": bonus})
	resp, err := c.doAuthorizedRequest("POST", "/week-event/claim", bytes.NewBuffer(b))
	if err != nil {
		return nil, err
	}
	return decodeWeekEvent(resp)
}
