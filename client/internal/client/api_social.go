package client

import (
	"encoding/json"
	"net/http"
	neturl "net/url"
	"time"

	"github.com/google/uuid"
)

// =============================================================================
//  Menu Social : amis et guildes (voir server/internal/api/handlers_social.go)
// =============================================================================

// SocialPlayer : un joueur dans le menu Social.
type SocialPlayer struct {
	ID         uuid.UUID  `json:"id"`
	Username   string     `json:"username"`
	Avatar     string     `json:"avatar,omitempty"` // template_id du capitaine choisi
	Reputation int        `json:"reputation"`
	GuildID    *uuid.UUID `json:"guild_id,omitempty"`
	GuildName  string     `json:"guild_name,omitempty"`
	Role       string     `json:"role,omitempty"`     // chef, officier, matelot
	Relation   string     `json:"relation,omitempty"` // friend, sent, received, none
	Since      time.Time  `json:"since,omitempty"`
}

// SocialGuildCard : une guilde dans une liste.
type SocialGuildCard struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Open        bool      `json:"open"`
	MemberCount int       `json:"member_count"`
	MaxMembers  int       `json:"max_members"`
	Reputation  int       `json:"reputation"`
	Rank        int       `json:"rank"`
	Status      string    `json:"status,omitempty"` // invited, requested
	By          string    `json:"by,omitempty"`
}

// SocialGuild : ma guilde.
type SocialGuild struct {
	ID          uuid.UUID      `json:"id"`
	Name        string         `json:"name"`
	OwnerID     uuid.UUID      `json:"owner_id"`
	Open        bool           `json:"open"`
	MyRole      string         `json:"my_role"`
	Reputation  int            `json:"reputation"`
	Rank        int            `json:"rank"`
	MemberCount int            `json:"member_count"`
	MaxMembers  int            `json:"max_members"`
	Members     []SocialPlayer `json:"members"`
	Requests    []SocialPlayer `json:"requests"`
	Invited     []SocialPlayer `json:"invited"`
}

// SocialOverview : tout le menu Social.
type SocialOverview struct {
	Friends       []SocialPlayer    `json:"friends"`
	Incoming      []SocialPlayer    `json:"incoming"`
	Outgoing      []SocialPlayer    `json:"outgoing"`
	Guild         *SocialGuild      `json:"guild,omitempty"`
	GuildInvites  []SocialGuildCard `json:"guild_invites"`
	GuildRequests []SocialGuildCard `json:"guild_requests"`
	GuildTicket   int               `json:"guild_ticket"`
	Pending       int               `json:"pending"`
}

// SocialActionResult : réponse d'une action (message + menu à jour).
type SocialActionResult struct {
	Message  string          `json:"message"`
	Overview *SocialOverview `json:"overview"`
}

// GetSocial : l'état complet du menu Social.
func (c *APIClient) GetSocial() (*SocialOverview, error) {
	var out SocialOverview
	if err := c.getJSON("/social", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SearchPlayers : joueurs dont le pseudo contient query.
func (c *APIClient) SearchPlayers(query string) ([]SocialPlayer, error) {
	var out []SocialPlayer
	if err := c.postJSON("/social/friends/search", map[string]string{"query": query}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListGuilds : les guildes (filtrées par nom).
func (c *APIClient) ListGuilds(query string) ([]SocialGuildCard, error) {
	var out []SocialGuildCard
	if err := c.getJSON("/guild/list?q="+neturl.QueryEscape(query), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SocialAction : POST d'une action du menu Social (path = "/social/friends/add",
// "/guild/invite"...). Renvoie le message et le menu à jour.
func (c *APIClient) SocialAction(path string, body map[string]interface{}) (*SocialActionResult, error) {
	if body == nil {
		body = map[string]interface{}{}
	}
	var out SocialActionResult
	if err := c.postJSON(path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AdminGuildTicket : l'admin se rend un ticket de guilde (panneau F1).
func (c *APIClient) AdminGuildTicket() error {
	var out map[string]string
	return c.postJSON("/admin/guild-ticket", map[string]string{}, &out)
}

// --- Hangar de guilde (server/internal/social/hangar.go) ---

type HangarShip struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	OwnerID   uuid.UUID `json:"owner_id"`
	OwnerName string    `json:"owner_name"`
	Mine      bool      `json:"mine"`
}

type HangarView struct {
	GuildName string       `json:"guild_name"`
	Ships     []HangarShip `json:"ships"`
	MyCount   int          `json:"my_count"`
	PerMember int          `json:"per_member"`
	Capacity  int          `json:"capacity"`
}

type HangarResponse struct {
	Message string      `json:"message"`
	Hangar  *HangarView `json:"hangar"`
}

// GetGuildHangar : le hangar de navires de ma guilde.
func (c *APIClient) GetGuildHangar() (*HangarView, error) {
	resp, err := c.doAuthorizedRequest("GET", "/guild/hangar", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, serverError(resp, nil)
	}
	var out HangarResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Hangar, nil
}

// HangarAction : /guild/hangar/deposit ou /guild/hangar/withdraw.
func (c *APIClient) HangarAction(path string, shipID uuid.UUID) (*HangarResponse, error) {
	var out HangarResponse
	if err := c.postJSON(path, map[string]string{"ship_id": shipID.String()}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
