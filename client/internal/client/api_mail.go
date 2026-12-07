package client

import (
	"encoding/json"
	"net/http"
	neturl "net/url"
	"time"
)

// Messagerie (voir server/internal/api/handlers_mail.go).

// MailUnread : messages non lus par onglet.
type MailUnread struct {
	Combat  int `json:"combat"`
	Prive   int `json:"prive"`
	Annonce int `json:"annonce"`
	Total   int `json:"total"`
}

// MailMessage : un message de la boîte (sans le rapport de combat).
type MailMessage struct {
	ID        string    `json:"id"`
	Category  string    `json:"category"` // combat, prive, annonce
	Kind      string    `json:"kind"`     // pve, pvp_attack, pvp_defense, received, sent, welcome, admin...
	FromName  string    `json:"from_name"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"created_at"`
}

// MailList : réponse de GET /mail.
type MailList struct {
	Messages []MailMessage `json:"messages"`
	Unread   MailUnread    `json:"unread"`
}

// MailDetail : un message ouvert, avec son rapport de combat éventuel.
type MailDetail struct {
	Message MailMessage     `json:"message"`
	Report  json.RawMessage `json:"report,omitempty"`
}

func (c *APIClient) getJSON(path string, out interface{}) error {
	resp, err := c.doAuthorizedRequest("GET", path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return serverError(resp, nil)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// GetMailUnread : nombre de messages non lus (pastille du bouton Messages).
func (c *APIClient) GetMailUnread() (*MailUnread, error) {
	var out MailUnread
	if err := c.getJSON("/mail/unread", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetMail : les messages d'un onglet (category vide = tous), récents d'abord.
func (c *APIClient) GetMail(category string) (*MailList, error) {
	path := "/mail"
	if category != "" {
		path += "?category=" + neturl.QueryEscape(category)
	}
	var out MailList
	if err := c.getJSON(path, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetMailMessage ouvre un message (il devient lu).
func (c *APIClient) GetMailMessage(id string) (*MailDetail, error) {
	var out MailDetail
	if err := c.getJSON("/mail/"+neturl.PathEscape(id), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// MarkMailRead marque comme lus les messages d'un onglet (vide = tous).
func (c *APIClient) MarkMailRead(category string) (*MailUnread, error) {
	var out MailUnread
	if err := c.postJSON("/mail/read-all", map[string]string{"category": category}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteMail supprime des messages.
func (c *APIClient) DeleteMail(ids []string) (*MailUnread, error) {
	var out MailUnread
	if err := c.postJSON("/mail/delete", map[string]interface{}{"ids": ids}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SendMail envoie un message privé. Renvoie le pseudo exact du destinataire.
func (c *APIClient) SendMail(to, subject, body string) (string, error) {
	var out struct {
		To string `json:"to"`
	}
	if err := c.postJSON("/mail/send", map[string]string{"to": to, "subject": subject, "body": body}, &out); err != nil {
		return "", err
	}
	return out.To, nil
}

// AdminAnnounce envoie une annonce (to vide = tous les joueurs). Admins seulement.
func (c *APIClient) AdminAnnounce(to, subject, body string) (int, error) {
	var out struct {
		Sent int `json:"sent"`
	}
	if err := c.postJSON("/admin/mail/announce", map[string]string{"to": to, "subject": subject, "body": body}, &out); err != nil {
		return 0, err
	}
	return out.Sent, nil
}

// AdminListDevs : les joueurs qui ont l'accès dev (admin seulement).
func (c *APIClient) AdminListDevs() ([]string, error) {
	var out struct {
		Devs []struct {
			Username string `json:"username"`
		} `json:"devs"`
	}
	if err := c.getJSON("/admin/devs", &out); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(out.Devs))
	for _, d := range out.Devs {
		names = append(names, d.Username)
	}
	return names, nil
}

// AdminSetDev : donne (grant=true) ou retire l'accès dev à un joueur.
func (c *APIClient) AdminSetDev(username string, grant bool) (string, error) {
	var out struct {
		Message string `json:"message"`
	}
	if err := c.postJSON("/admin/devs", map[string]interface{}{"username": username, "grant": grant}, &out); err != nil {
		return "", err
	}
	return out.Message, nil
}
