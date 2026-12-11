package client

import "time"

// ProfileResult : réponse des routes /profile/*.
type ProfileResult struct {
	Username string     `json:"username,omitempty"`
	Name     string     `json:"name,omitempty"`
	Avatar   string     `json:"avatar,omitempty"`
	NextAt   *time.Time `json:"next_at,omitempty"`
}

// ChangeUsername : nouveau pseudo, une seule fois (définitif).
func (c *APIClient) ChangeUsername(name string) (*ProfileResult, error) {
	var out ProfileResult
	if err := c.postJSON("/profile/username", map[string]string{"username": name}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RenameIsland : nouveau nom d'île (1 fois tous les 30 jours).
func (c *APIClient) RenameIsland(name string) (*ProfileResult, error) {
	var out ProfileResult
	if err := c.postJSON("/profile/island-name", map[string]string{"name": name}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetAvatar : avatar = un capitaine débloqué.
func (c *APIClient) SetAvatar(templateID string) (*ProfileResult, error) {
	var out ProfileResult
	if err := c.postJSON("/profile/avatar", map[string]string{"template_id": templateID}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ProfileAvatar : un des 40 capitaines, débloqué ou non.
type ProfileAvatar struct {
	TemplateID string `json:"template_id"`
	Name       string `json:"name"`
	Rarity     string `json:"rarity"`
	Unlocked   bool   `json:"unlocked"`
}

// ProfileInfo : GET /profile.
type ProfileInfo struct {
	Avatars         []ProfileAvatar `json:"avatars"`
	Avatar          string          `json:"avatar"`
	UsernameChanged bool            `json:"username_changed"`
	IslandNextAt    *time.Time      `json:"island_next_at,omitempty"`
}

// GetProfile : avatars possibles et état du profil.
func (c *APIClient) GetProfile() (*ProfileInfo, error) {
	var out ProfileInfo
	if err := c.getJSON("/profile", &out); err != nil {
		return nil, err
	}
	return &out, nil
}
