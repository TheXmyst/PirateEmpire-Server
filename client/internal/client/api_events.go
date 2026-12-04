package client

import (
	"net/url"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
)

// BossEstimate : dégâts attendus d'une flotte contre le boss de l'événement
// (GET /events/boss/estimate).
func (c *APIClient) BossEstimate(fleetID string) (float64, *domain.BossInfo, error) {
	var out struct {
		Damage float64          `json:"damage"`
		Boss   *domain.BossInfo `json:"boss"`
	}
	q := url.Values{}
	q.Set("fleet_id", fleetID)
	if err := c.getJSON("/events/boss/estimate?"+q.Encode(), &out); err != nil {
		return 0, nil, err
	}
	return out.Damage, out.Boss, nil
}

// AdminBossStatus : état du boss pour le menu F1.
type AdminBossStatus struct {
	Name            string    `json:"name"`
	Active          bool      `json:"active"`
	HP              float64   `json:"hp"`
	HPMax           float64   `json:"hp_max"`
	EndsAt          time.Time `json:"ends_at"`
	Manual          bool      `json:"manual"`
	DurationMinutes int       `json:"duration_minutes"`
	StartAt         string    `json:"start_at"`
}

// GetAdminBoss : GET /admin/event/boss.
func (c *APIClient) GetAdminBoss() (*AdminBossStatus, error) {
	var out AdminBossStatus
	if err := c.getJSON("/admin/event/boss", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AdminBoss : action admin sur le boss ("spawn", "end", "set_hp").
func (c *APIClient) AdminBoss(action string, minutes int, hp float64) (string, error) {
	var out struct {
		Message string `json:"message"`
	}
	body := map[string]interface{}{"action": action, "minutes": minutes, "hp": hp}
	if err := c.postJSON("/admin/event/boss", body, &out); err != nil {
		return "", err
	}
	return out.Message, nil
}
