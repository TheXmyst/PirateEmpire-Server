package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// SendPvpAttack sends a fleet to attack an enemy island
func (c *APIClient) SendPvpAttack(fleetID, targetIslandID string, loadPct int) (travelTimeMinutes float64, distance float64, err error) {
	payload := map[string]interface{}{
		"fleet_id":         fleetID,
		"target_island_id": targetIslandID,
		"load_pct":         loadPct,
	}

	payloadBytes, _ := json.Marshal(payload)
	resp, err := c.doAuthorizedRequest("POST", "/pvp/send-attack", bytes.NewBuffer(payloadBytes))
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errRes struct {
			Error string `json:"error"`
		}
		bodyBytes, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(bodyBytes, &errRes); err == nil && errRes.Error != "" {
			return 0, 0, fmt.Errorf("%s", errRes.Error)
		}
		return 0, 0, serverError(resp, nil)
	}

	var response struct {
		TravelTimeMinutes float64 `json:"travel_time_minutes"`
		Distance          float64 `json:"distance"`
		Message           string  `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return 0, 0, fmt.Errorf("erreur parsing résultat: %v", err)
	}

	return response.TravelTimeMinutes, response.Distance, nil
}

// SendPveAttack sends a fleet to chase a PvE target
func (c *APIClient) SendPveAttack(fleetID, targetPveID string, loadPct int) error {
	payload := map[string]interface{}{
		"fleet_id":      fleetID,
		"target_pve_id": targetPveID,
		"load_pct":      loadPct,
	}

	payloadBytes, _ := json.Marshal(payload)
	resp, err := c.doAuthorizedRequest("POST", "/pve/attack", bytes.NewBuffer(payloadBytes))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errRes struct {
			Error string `json:"error"`
		}
		bodyBytes, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(bodyBytes, &errRes); err == nil && errRes.Error != "" {
			return fmt.Errorf("%s", errRes.Error)
		}
		return serverError(resp, nil)
	}

	return nil
}

// PveOdds : chances d'une flotte contre une cible PvE (GET /pve/odds).
type PveOdds struct {
	WinPct        int                `json:"win_pct"`
	Rating        string             `json:"rating"` // safe, close, suicide
	TierLabel     string             `json:"tier_label"`
	Ships         []string           `json:"ships"`
	Loot          map[string]float64 `json:"loot"`
	TicketPct     int                `json:"ticket_pct"`
	RewardPct     int                `json:"reward_pct"`
	SinkMinPct    int                `json:"sink_min_pct"`
	SinkMaxPct    int                `json:"sink_max_pct"`
	MilitiaAtRisk int                `json:"militia_at_risk"`
	EliteLoot     string             `json:"elite_loot,omitempty"` // élite : son butin en une phrase
	Crates        string             `json:"crates,omitempty"`     // caisses du palier, dans le Sac
}

// GetPveOdds : le serveur rejoue le combat avec la vraie flotte.
func (c *APIClient) GetPveOdds(fleetID, targetPveID string) (*PveOdds, error) {
	q := url.Values{}
	q.Set("fleet_id", fleetID)
	q.Set("target_id", targetPveID)
	resp, err := c.doAuthorizedRequest("GET", "/pve/odds?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var errRes struct {
			Error string `json:"error"`
		}
		bodyBytes, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(bodyBytes, &errRes); err == nil && errRes.Error != "" {
			return nil, fmt.Errorf("%s", errRes.Error)
		}
		return nil, serverError(resp, nil)
	}
	var o PveOdds
	if err := json.NewDecoder(resp.Body).Decode(&o); err != nil {
		return nil, fmt.Errorf("réponse /pve/odds illisible : %v", err)
	}
	return &o, nil
}
