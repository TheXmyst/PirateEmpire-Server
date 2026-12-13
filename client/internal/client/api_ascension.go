package client

import "time"

// Montée de rareté des capitaines (10/12/2026) : GET /ascension,
// POST /captains/ascend, POST /dev/ascension.

// AscensionCost : prix d'une montée de rareté.
type AscensionCost struct {
	Shards int     `json:"shards"`
	Tears  int     `json:"tears"`
	Hearts int     `json:"hearts"`
	Gold   float64 `json:"gold"`
}

// AscensionWeekCaptain : un capitaine de la semaine.
type AscensionWeekCaptain struct {
	TemplateID string `json:"template_id"`
	Name       string `json:"name"`
	Rarity     string `json:"rarity"`
	SkillID    string `json:"skill_id"`
	// EffectLines : son talent au niveau 1, en texte.
	EffectLines []string `json:"effect_lines"`
}

// AscensionInfo : capitaine de la semaine, suivant, Larmes et Cœurs du joueur.
type AscensionInfo struct {
	Week   AscensionWeekCaptain     `json:"week"`
	Next   AscensionWeekCaptain     `json:"next"`
	EndsAt time.Time                `json:"ends_at"`
	Forced bool                     `json:"forced,omitempty"`
	Tears  int                      `json:"tears"`
	Hearts int                      `json:"hearts"`
	Steps  map[string]AscensionCost `json:"steps"`
	// Fenêtre « Capitaine de la semaine » (13/12/2026).
	Shards     int    `json:"shards"`
	Owned      bool   `json:"owned"`
	OwnedRar   string `json:"owned_rarity"`
	StarsFull  bool   `json:"stars_full"`
	NextRarity string `json:"next_rarity"`
	// ShowPopup : la bannière n'a pas encore été vue aujourd'hui.
	ShowPopup bool `json:"show_popup"`
}

// SeenWeekPopup : la bannière du capitaine de la semaine a été vue
// aujourd'hui (elle revient le lendemain).
func (c *APIClient) SeenWeekPopup() error {
	var out map[string]interface{}
	return c.postJSON("/ascension/popup-seen", map[string]string{}, &out)
}

// GetAscension : GET /ascension
func (c *APIClient) GetAscension() (*AscensionInfo, error) {
	var out AscensionInfo
	if err := c.getJSON("/ascension", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AscendCaptain : fait monter un capitaine d'une rareté.
func (c *APIClient) AscendCaptain(captainID string) (string, *AscensionInfo, error) {
	var out struct {
		Message   string         `json:"message"`
		Ascension *AscensionInfo `json:"ascension"`
	}
	if err := c.postJSON("/captains/ascend", map[string]string{"captain_id": captainID}, &out); err != nil {
		return "", nil, err
	}
	return out.Message, out.Ascension, nil
}

// DevAscension : triche du menu dev (next_captain, reset_captain, materials,
// shards, max_stars).
func (c *APIClient) DevAscension(action string) (string, *AscensionInfo, error) {
	var out struct {
		Message   string         `json:"message"`
		Ascension *AscensionInfo `json:"ascension"`
	}
	if err := c.postJSON("/dev/ascension", map[string]string{"action": action}, &out); err != nil {
		return "", nil, err
	}
	return out.Message, out.Ascension, nil
}
