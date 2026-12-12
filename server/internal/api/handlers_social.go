package api

// Menu Social : amis et guildes. La logique est dans internal/social, ces
// handlers ne font que lire la requête et renvoyer la réponse.
//
//   GET  /social                      tout le menu Social en un appel
//   POST /social/friends/search       chercher un joueur (avec la relation)
//   GET  /social/friends              mes amis
//   POST /social/friends/add          inviter (accepte si l'autre m'avait invité)
//   POST /social/friends/accept       accepter une invitation reçue
//   POST /social/friends/decline      refuser une invitation reçue
//   POST /social/friends/cancel       retirer une invitation envoyée
//   POST /social/friends/remove       retirer un ami (des deux côtés)
//   POST /guild/create                fonder une guilde (ticket)
//   GET  /guild/me                    ma guilde
//   GET  /guild/list?q=               liste des guildes
//   POST /guild/join                  rejoindre / demander / accepter une invitation
//   POST /guild/dismiss               refuser une invitation / retirer ma demande
//   POST /guild/invite                inviter un joueur (chef, officier)
//   POST /guild/requests/accept       accepter une demande (chef, officier)
//   POST /guild/requests/decline      refuser une demande / annuler une invitation
//   POST /guild/kick                  exclure un membre
//   POST /guild/role                  nommer officier / matelot / passer la barre (chef)
//   POST /guild/settings              guilde ouverte ou sur demande (chef)
//   POST /guild/leave                 quitter
//   GET  /guild/hangar                hangar de navires de ma guilde
//   POST /guild/hangar/deposit        déposer un de mes navires {ship_id}
//   POST /guild/hangar/withdraw       reprendre un de mes navires {ship_id}
//   GET  /leaderboard/guilds          classement des guildes
//   POST /admin/guild-ticket          admin : se rendre un ticket de guilde

import (
	"net/http"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/TheXmyst/Sea-Dogs/server/internal/social"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

type socialPlayerRequest struct {
	FriendID uuid.UUID `json:"friend_id"`
	PlayerID uuid.UUID `json:"player_id"`
}

// target : friend_id ou player_id (les deux noms sont acceptés).
func (r *socialPlayerRequest) target() uuid.UUID {
	if r.PlayerID != uuid.Nil {
		return r.PlayerID
	}
	return r.FriendID
}

type socialGuildRequest struct {
	GuildID uuid.UUID `json:"guild_id"`
	Name    string    `json:"name"`
	Open    bool      `json:"open"`
	Role    string    `json:"role"`
}

func socialFail(c echo.Context, err error) error {
	if e, ok := social.AsError(err); ok {
		return c.JSON(e.Status, map[string]string{"error": e.Msg})
	}
	return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
}

func socialMe(c echo.Context) (uuid.UUID, bool) {
	p := auth.GetAuthenticatedPlayer(c)
	if p == nil {
		_ = c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
		return uuid.Nil, false
	}
	return p.ID, true
}

// socialAction : lit la requête (joueur ciblé), lance l'action et renvoie
// le menu Social à jour, pour que le client n'ait qu'un appel à faire.
func socialPlayerAction(c echo.Context, act func(me, target uuid.UUID) (string, error)) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	req := new(socialPlayerRequest)
	if err := c.Bind(req); err != nil || req.target() == uuid.Nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	msg, err := act(me, req.target())
	if err != nil {
		return socialFail(c, err)
	}
	return socialReply(c, me, msg)
}

func socialGuildAction(c echo.Context, act func(me uuid.UUID, req *socialGuildRequest) (string, error)) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	req := new(socialGuildRequest)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	msg, err := act(me, req)
	if err != nil {
		return socialFail(c, err)
	}
	return socialReply(c, me, msg)
}

// SocialActionResponse : message à afficher + menu Social à jour.
type SocialActionResponse struct {
	Message  string           `json:"message"`
	Overview *social.Overview `json:"overview"`
}

func socialReply(c echo.Context, me uuid.UUID, msg string) error {
	ov, err := social.GetOverview(repository.GetDB(), me)
	if err != nil {
		return socialFail(c, err)
	}
	return c.JSON(http.StatusOK, SocialActionResponse{Message: msg, Overview: ov})
}

// GetSocial : GET /social
func GetSocial(c echo.Context) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	ov, err := social.GetOverview(repository.GetDB(), me)
	if err != nil {
		return socialFail(c, err)
	}
	return c.JSON(http.StatusOK, ov)
}

// SearchFriends : POST /social/friends/search {query}
func SearchFriends(c echo.Context) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	var req struct {
		Query string `json:"query"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	if len([]rune(req.Query)) < 2 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Tape au moins 2 lettres du pseudo"})
	}
	cards, err := social.Search(repository.GetDB(), me, req.Query)
	if err != nil {
		return socialFail(c, err)
	}
	return c.JSON(http.StatusOK, cards)
}

// ListFriends : GET /social/friends
func ListFriends(c echo.Context) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	ov, err := social.GetOverview(repository.GetDB(), me)
	if err != nil {
		return socialFail(c, err)
	}
	return c.JSON(http.StatusOK, ov.Friends)
}

func AddFriend(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		accepted, err := social.InviteFriend(repository.GetDB(), me, target)
		if accepted {
			return "Vous êtes maintenant amis !", err
		}
		return "Invitation envoyée", err
	})
}

func AcceptFriend(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		return "Vous êtes maintenant amis !", social.AcceptFriend(repository.GetDB(), me, target)
	})
}

func DeclineFriend(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		return "Invitation refusée", social.DeclineFriend(repository.GetDB(), me, target)
	})
}

func CancelFriendInvite(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		return "Invitation retirée", social.CancelFriendInvite(repository.GetDB(), me, target)
	})
}

func RemoveFriend(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		return "Ami retiré", social.RemoveFriend(repository.GetDB(), me, target)
	})
}

func CreateGuild(c echo.Context) error {
	return socialGuildAction(c, func(me uuid.UUID, req *socialGuildRequest) (string, error) {
		g, err := social.CreateGuild(repository.GetDB(), me, req.Name, req.Open)
		if err != nil {
			return "", err
		}
		return "Guilde " + g.Name + " fondée !", nil
	})
}

// GetGuild : GET /guild/me
func GetGuild(c echo.Context) error {
	p := auth.GetAuthenticatedPlayer(c)
	if p == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	db := repository.GetDB()
	var fresh = *p
	if err := db.Select("id, username, guild_id").First(&fresh, "id = ?", p.ID).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Joueur introuvable"})
	}
	gv, err := social.GetGuildView(db, &fresh)
	if err != nil {
		return socialFail(c, err)
	}
	return c.JSON(http.StatusOK, gv)
}

// ListGuilds : GET /guild/list?q=
func ListGuilds(c echo.Context) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	list, err := social.ListGuilds(repository.GetDB(), me, c.QueryParam("q"))
	if err != nil {
		return socialFail(c, err)
	}
	return c.JSON(http.StatusOK, list)
}

func JoinGuild(c echo.Context) error {
	return socialGuildAction(c, func(me uuid.UUID, req *socialGuildRequest) (string, error) {
		joined, err := social.Join(repository.GetDB(), me, req.GuildID)
		if joined {
			return "Bienvenue dans la guilde !", err
		}
		return "Demande envoyée", err
	})
}

func DismissGuild(c echo.Context) error {
	return socialGuildAction(c, func(me uuid.UUID, req *socialGuildRequest) (string, error) {
		return "C'est noté", social.Dismiss(repository.GetDB(), me, req.GuildID)
	})
}

func InviteToGuild(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		joined, err := social.Invite(repository.GetDB(), me, target)
		if joined {
			return "Il avait demandé à entrer : il fait maintenant partie de la guilde !", err
		}
		return "Invitation envoyée", err
	})
}

func AcceptGuildRequest(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		return "Nouveau membre accepté !", social.AcceptRequest(repository.GetDB(), me, target)
	})
}

func DeclineGuildRequest(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		return "C'est noté", social.DeclineRequest(repository.GetDB(), me, target)
	})
}

func KickFromGuild(c echo.Context) error {
	return socialPlayerAction(c, func(me, target uuid.UUID) (string, error) {
		return "Membre exclu", social.Kick(repository.GetDB(), me, target)
	})
}

func SetGuildRole(c echo.Context) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	var req struct {
		PlayerID uuid.UUID `json:"player_id"`
		Role     string    `json:"role"`
	}
	if err := c.Bind(&req); err != nil || req.PlayerID == uuid.Nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	if err := social.SetRole(repository.GetDB(), me, req.PlayerID, req.Role); err != nil {
		return socialFail(c, err)
	}
	msg := map[string]string{social.RoleChef: "Tu as passé la barre", social.RoleOfficier: "Nouvel officier nommé", social.RoleMatelot: "Rôle changé"}[req.Role]
	return socialReply(c, me, msg)
}

func SetGuildSettings(c echo.Context) error {
	return socialGuildAction(c, func(me uuid.UUID, req *socialGuildRequest) (string, error) {
		msg := "La guilde est maintenant sur demande"
		if req.Open {
			msg = "La guilde est maintenant ouverte"
		}
		return msg, social.SetOpen(repository.GetDB(), me, req.Open)
	})
}

func LeaveGuild(c echo.Context) error {
	return socialGuildAction(c, func(me uuid.UUID, _ *socialGuildRequest) (string, error) {
		dissolved, err := social.Leave(repository.GetDB(), me)
		if dissolved {
			return "Tu étais le dernier membre : la guilde est dissoute", err
		}
		return "Tu as quitté la guilde", err
	})
}

// GetLeaderboardGuilds : GET /leaderboard/guilds (top 50).
func GetLeaderboardGuilds(c echo.Context) error {
	st, err := social.Standings(repository.GetDB())
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Impossible de charger le classement"})
	}
	out := make([]LeaderboardEntry, 0, 50)
	for _, s := range st {
		if len(out) >= 50 {
			break
		}
		out = append(out, LeaderboardEntry{Rank: s.Rank, ID: s.GuildID, Name: s.Name, Reputation: s.Reputation, Members: s.Members})
	}
	return c.JSON(http.StatusOK, out)
}

// AdminGuildTicket : POST /admin/guild-ticket — l'admin (ou un dev) se rend un ticket de
// guilde (pour tester la fondation). Remplace l'ancien bouton local du F1.
func AdminGuildTicket(c echo.Context) error {
	p := auth.GetAuthenticatedPlayer(c)
	if err := checkDevAccess(p); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": msgDevOnly})
	}
	db := repository.GetDB()
	if err := db.Table("players").Where("id = ? AND guild_ticket < 1", p.ID).Update("guild_ticket", 1).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, map[string]string{"message": "Ticket de guilde ajouté"})
}

// --- Hangar de guilde ---

type hangarShipRequest struct {
	ShipID uuid.UUID `json:"ship_id"`
}

// HangarResponse : message + hangar à jour.
type HangarResponse struct {
	Message string             `json:"message,omitempty"`
	Hangar  *social.HangarView `json:"hangar"`
}

// GetGuildHangar : GET /guild/hangar
func GetGuildHangar(c echo.Context) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	v, err := social.Hangar(repository.GetDB(), me)
	if err != nil {
		return socialFail(c, err)
	}
	return c.JSON(http.StatusOK, HangarResponse{Hangar: v})
}

func hangarAction(c echo.Context, act func(me, ship uuid.UUID) (string, error)) error {
	me, ok := socialMe(c)
	if !ok {
		return nil
	}
	req := new(hangarShipRequest)
	if err := c.Bind(req); err != nil || req.ShipID == uuid.Nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	msg, err := act(me, req.ShipID)
	if err != nil {
		return socialFail(c, err)
	}
	v, err := social.Hangar(repository.GetDB(), me)
	if err != nil {
		v = nil // le joueur a pu quitter la guilde entre-temps : le message suffit
	}
	return c.JSON(http.StatusOK, HangarResponse{Message: msg, Hangar: v})
}

// DepositHangarShip : POST /guild/hangar/deposit {ship_id}
func DepositHangarShip(c echo.Context) error {
	return hangarAction(c, func(me, ship uuid.UUID) (string, error) {
		return social.HangarDeposit(repository.GetDB(), me, ship)
	})
}

// WithdrawHangarShip : POST /guild/hangar/withdraw {ship_id}
func WithdrawHangarShip(c echo.Context) error {
	return hangarAction(c, func(me, ship uuid.UUID) (string, error) {
		return social.HangarWithdraw(repository.GetDB(), me, ship)
	})
}
