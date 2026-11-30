package client

import (
	"bytes"
	"encoding/json"
	"net/http"
)

// Tutoriel d'introduction (voir server/internal/api/handlers_tutorial.go).

// TutorialReward : récompense d'une étape (Ship : navire offert).
type TutorialReward struct {
	QuestReward
	Ship string `json:"ship"`
}

// TutorialStep : l'étape en cours.
type TutorialStep struct {
	ID      string         `json:"id"`
	Phase   int            `json:"phase"` // 1 = guidée, 2 = accompagnée
	Text    string         `json:"text"`
	Targets []string       `json:"targets"`
	Manual  bool           `json:"manual"`
	Reward  TutorialReward `json:"reward"`
}

// TutorialResponse : où en est le joueur.
type TutorialResponse struct {
	Done      bool            `json:"done"`
	Guide     string          `json:"guide"`
	Index     int             `json:"index"`
	Total     int             `json:"total"`
	Step      *TutorialStep   `json:"step"`
	Completed []string        `json:"completed"`
	Granted   *TutorialReward `json:"granted"`
}

func (c *APIClient) tutorialCall(method, path string, body interface{}) (*TutorialResponse, error) {
	var buf *bytes.Buffer
	if body != nil {
		b, _ := json.Marshal(body)
		buf = bytes.NewBuffer(b)
	}
	var resp *http.Response
	var err error
	if buf != nil {
		resp, err = c.doAuthorizedRequest(method, path, buf)
	} else {
		resp, err = c.doAuthorizedRequest(method, path, nil)
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, serverError(resp, nil)
	}
	var out TutorialResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetTutorial : l'étape en cours (le serveur fait avancer le tuto au besoin).
func (c *APIClient) GetTutorial() (*TutorialResponse, error) {
	return c.tutorialCall("GET", "/tutorial", nil)
}

// AdvanceTutorial valide une étape « manuelle » (bouton Terminer).
func (c *APIClient) AdvanceTutorial(id string) (*TutorialResponse, error) {
	return c.tutorialCall("POST", "/tutorial/advance", map[string]string{"id": id})
}

// SkipTutorial passe le tuto (les récompenses restantes sont données).
func (c *APIClient) SkipTutorial() (*TutorialResponse, error) {
	return c.tutorialCall("POST", "/tutorial/skip", map[string]bool{"skip": true})
}
