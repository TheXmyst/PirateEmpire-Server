package client

// api_push.go : notifications de l'appli Android (serveur : handlers_push.go).

// PushConfig : configuration Firebase donnée par le serveur.
type PushConfig struct {
	Enabled  bool `json:"enabled"`
	Firebase struct {
		APIKey    string `json:"api_key"`
		AppID     string `json:"app_id"`
		ProjectID string `json:"project_id"`
		SenderID  string `json:"sender_id"`
	} `json:"firebase"`
}

// PushSettings : familles de notifications activées (Réglages > Notifications).
type PushSettings struct {
	Builds     bool `json:"builds"`
	Fleets     bool `json:"fleets"`
	PvP        bool `json:"pvp"`
	Social     bool `json:"social"`
	Messages   bool `json:"messages"`
	Daily      bool `json:"daily"`
	QuietNight bool `json:"quiet_night"`
}

// GetPushConfig : Firebase est-il prêt sur le serveur ?
func (c *APIClient) GetPushConfig() (*PushConfig, error) {
	var out PushConfig
	if err := c.getJSON("/push/config", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RegisterPushToken : ce téléphone reçoit les notifications du joueur.
func (c *APIClient) RegisterPushToken(token string) error {
	var out map[string]any
	return c.postJSON("/push/register", map[string]string{"token": token}, &out)
}

// GetPushSettings : familles activées.
func (c *APIClient) GetPushSettings() (*PushSettings, error) {
	var out PushSettings
	if err := c.getJSON("/push/settings", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetPushSettings : enregistre les familles activées.
func (c *APIClient) SetPushSettings(s PushSettings) (*PushSettings, error) {
	var out PushSettings
	if err := c.postJSON("/push/settings", s, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
