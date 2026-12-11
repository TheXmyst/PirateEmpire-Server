// Package social : amis et guildes.
//
// Amis : on invite un joueur, il accepte ou refuse. Une amitié acceptée est
// mutuelle (deux lignes dans friends). Un refus bloque une nouvelle
// invitation pendant DeclineCooldown.
//
// Guildes : trois rôles (chef, officier, matelot). On entre dans une guilde
// de deux façons :
//   - le chef ou un officier invite le joueur, qui accepte ou refuse ;
//   - le joueur demande à rejoindre, le chef ou un officier valide.
//
// Une guilde « ouverte » accepte tout le monde directement. Quand le chef
// part, le plus ancien officier (sinon le plus ancien matelot) prend la
// barre. Quand le dernier membre part, la guilde est dissoute, son nom
// redevient libre et le fondateur récupère son ticket.
//
// Chaque événement envoie un message dans l'onglet « Privés » de la
// messagerie.
package social

import (
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/mail"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	// MaxFriends : nombre maximum d'amis par joueur.
	MaxFriends = 50
	// MaxPendingFriendInvites : invitations d'ami envoyées en attente, au plus.
	MaxPendingFriendInvites = 30
	// GuildMaxMembers : taille maximale d'une guilde.
	GuildMaxMembers = 15
	// MaxPendingGuildRequests : demandes d'adhésion qu'un joueur peut avoir en
	// attente en même temps.
	MaxPendingGuildRequests = 5
	// DeclineCooldown : après un refus, impossible de relancer avant ce délai.
	DeclineCooldown = 24 * time.Hour
	// GuildNameMaxRunes / GuildNameMinRunes : longueur du nom de guilde.
	GuildNameMaxRunes = 24
	GuildNameMinRunes = 3

	RoleChef     = "chef"
	RoleOfficier = "officier"
	RoleMatelot  = "matelot"

	KindInvite  = "invite"
	KindRequest = "request"
)

// Error : une erreur à montrer au joueur, avec son code HTTP.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

func fail(status int, msg string) error { return &Error{Status: status, Msg: msg} }

// AsError : l'erreur est-elle une erreur « joueur » ? Sinon c'est une erreur
// de base de données.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

var errNotFound = func(what string) error { return fail(http.StatusNotFound, what+" introuvable") }

func loadPlayer(db *gorm.DB, id uuid.UUID) (*domain.Player, error) {
	var p domain.Player
	if err := db.Select("id, username, guild_id, guild_ticket, reputation").First(&p, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errNotFound("Joueur")
		}
		return nil, err
	}
	return &p, nil
}

// notify : message dans l'onglet Privés. Une erreur de messagerie ne doit pas
// annuler l'action, on l'ignore.
func notify(db *gorm.DB, to uuid.UUID, from *domain.Player, kind, subject, body string) {
	m := &domain.Mail{PlayerID: to, Category: mail.CatPrive, Kind: kind, FromName: "SeaDogs", Subject: subject, Body: body}
	if from != nil {
		id := from.ID
		m.FromID = &id
		m.FromName = from.Username
	}
	_ = mail.Send(db, m)
}

func declinedRecently(t *time.Time, now time.Time) bool {
	return t != nil && now.Sub(*t) < DeclineCooldown
}

// ---------------------------------------------------------------------------
// Amis

// Relations possibles entre deux joueurs (pour la recherche).
const (
	RelNone     = "none"
	RelFriend   = "friend"
	RelSent     = "sent"     // j'ai invité l'autre
	RelReceived = "received" // l'autre m'a invité
)

// AreFriends : A et B sont-ils amis ?
func AreFriends(db *gorm.DB, a, b uuid.UUID) bool {
	var n int64
	db.Model(&domain.Friend{}).Where("player_id = ? AND friend_id = ?", a, b).Count(&n)
	return n > 0
}

// SameGuild : A et B sont-ils dans la même guilde ?
func SameGuild(db *gorm.DB, a, b uuid.UUID) bool {
	var ps []domain.Player
	if err := db.Select("id, guild_id").Where("id IN ?", []uuid.UUID{a, b}).Find(&ps).Error; err != nil || len(ps) != 2 {
		return false
	}
	return ps[0].GuildID != nil && ps[1].GuildID != nil && *ps[0].GuildID == *ps[1].GuildID
}

// AreAllies : amis ou membres de la même guilde. C'est la règle à utiliser
// pour tout ce qui est permis « chez les alliés » (par ex. charger du rhum).
func AreAllies(db *gorm.DB, a, b uuid.UUID) bool {
	if a == b {
		return true
	}
	return AreFriends(db, a, b) || SameGuild(db, a, b)
}

// Relations renvoie la relation entre me et chacun des joueurs donnés.
func Relations(db *gorm.DB, me uuid.UUID, others []uuid.UUID) map[uuid.UUID]string {
	out := make(map[uuid.UUID]string, len(others))
	for _, id := range others {
		out[id] = RelNone
	}
	if len(others) == 0 {
		return out
	}
	var reqs []domain.FriendRequest
	db.Where("declined_at IS NULL AND ((from_id = ? AND to_id IN ?) OR (to_id = ? AND from_id IN ?))", me, others, me, others).Find(&reqs)
	for _, r := range reqs {
		if r.FromID == me {
			out[r.ToID] = RelSent
		} else {
			out[r.FromID] = RelReceived
		}
	}
	var friends []domain.Friend
	db.Where("player_id = ? AND friend_id IN ?", me, others).Find(&friends)
	for _, f := range friends {
		out[f.FriendID] = RelFriend
	}
	return out
}

func countFriends(db *gorm.DB, id uuid.UUID) int64 {
	var n int64
	db.Model(&domain.Friend{}).Where("player_id = ?", id).Count(&n)
	return n
}

// makeFriends crée l'amitié dans les deux sens et supprime les invitations.
func makeFriends(tx *gorm.DB, a, b uuid.UUID) error {
	if err := tx.Where("(from_id = ? AND to_id = ?) OR (from_id = ? AND to_id = ?)", a, b, b, a).Delete(&domain.FriendRequest{}).Error; err != nil {
		return err
	}
	now := time.Now()
	for _, pair := range [][2]uuid.UUID{{a, b}, {b, a}} {
		var n int64
		tx.Model(&domain.Friend{}).Where("player_id = ? AND friend_id = ?", pair[0], pair[1]).Count(&n)
		if n > 0 {
			continue
		}
		if err := tx.Create(&domain.Friend{ID: uuid.New(), PlayerID: pair[0], FriendID: pair[1], CreatedAt: now}).Error; err != nil {
			return err
		}
	}
	return nil
}

// InviteFriend : me invite target. Si target avait déjà invité me, l'amitié
// est créée tout de suite (accepted = true).
func InviteFriend(db *gorm.DB, meID, targetID uuid.UUID) (accepted bool, err error) {
	if meID == targetID {
		return false, fail(http.StatusBadRequest, "Tu ne peux pas t'inviter toi-même")
	}
	me, err := loadPlayer(db, meID)
	if err != nil {
		return false, err
	}
	target, err := loadPlayer(db, targetID)
	if err != nil {
		return false, err
	}
	if AreFriends(db, meID, targetID) {
		return false, fail(http.StatusConflict, target.Username+" est déjà ton ami")
	}
	now := time.Now()

	// L'autre m'avait déjà invité : on accepte directement.
	var reverse domain.FriendRequest
	if db.Where("from_id = ? AND to_id = ? AND declined_at IS NULL", targetID, meID).First(&reverse).Error == nil {
		return true, AcceptFriend(db, meID, targetID)
	}

	var existing domain.FriendRequest
	if db.Where("from_id = ? AND to_id = ?", meID, targetID).First(&existing).Error == nil {
		if existing.DeclinedAt == nil {
			return false, fail(http.StatusConflict, "Invitation déjà envoyée à "+target.Username)
		}
		if declinedRecently(existing.DeclinedAt, now) {
			return false, fail(http.StatusConflict, target.Username+" a refusé ton invitation. Réessaie demain.")
		}
		db.Delete(&existing)
	}

	if countFriends(db, meID) >= MaxFriends {
		return false, fail(http.StatusConflict, "Ta liste d'amis est pleine (50 maximum)")
	}
	if countFriends(db, targetID) >= MaxFriends {
		return false, fail(http.StatusConflict, "La liste d'amis de "+target.Username+" est pleine")
	}
	var pending int64
	db.Model(&domain.FriendRequest{}).Where("from_id = ? AND declined_at IS NULL", meID).Count(&pending)
	if pending >= MaxPendingFriendInvites {
		return false, fail(http.StatusConflict, "Trop d'invitations en attente. Attends quelques réponses.")
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&domain.FriendRequest{ID: uuid.New(), FromID: meID, ToID: targetID, CreatedAt: now}).Error; err != nil {
			return err
		}
		notify(tx, targetID, me, "friend_invite", me.Username+" veut devenir ton ami",
			me.Username+" t'invite à devenir son ami. Ouvre le menu Social (onglet Amis) pour accepter ou refuser.")
		return nil
	})
	return false, err
}

// AcceptFriend : me accepte l'invitation de from.
func AcceptFriend(db *gorm.DB, meID, fromID uuid.UUID) error {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return err
	}
	from, err := loadPlayer(db, fromID)
	if err != nil {
		return err
	}
	var req domain.FriendRequest
	if db.Where("from_id = ? AND to_id = ? AND declined_at IS NULL", fromID, meID).First(&req).Error != nil {
		return fail(http.StatusNotFound, "Cette invitation n'existe plus")
	}
	if countFriends(db, meID) >= MaxFriends {
		return fail(http.StatusConflict, "Ta liste d'amis est pleine (50 maximum)")
	}
	if countFriends(db, fromID) >= MaxFriends {
		return fail(http.StatusConflict, "La liste d'amis de "+from.Username+" est pleine")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := makeFriends(tx, meID, fromID); err != nil {
			return err
		}
		notify(tx, fromID, me, "friend_accept", me.Username+" a accepté ton invitation",
			"Vous êtes maintenant amis, toi et "+me.Username+".")
		return nil
	})
}

// DeclineFriend : me refuse l'invitation de from. Pas de message à from.
func DeclineFriend(db *gorm.DB, meID, fromID uuid.UUID) error {
	now := time.Now()
	res := db.Model(&domain.FriendRequest{}).
		Where("from_id = ? AND to_id = ? AND declined_at IS NULL", fromID, meID).
		Update("declined_at", now)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fail(http.StatusNotFound, "Cette invitation n'existe plus")
	}
	return nil
}

// CancelFriendInvite : me retire l'invitation envoyée à target.
func CancelFriendInvite(db *gorm.DB, meID, targetID uuid.UUID) error {
	res := db.Where("from_id = ? AND to_id = ? AND declined_at IS NULL", meID, targetID).Delete(&domain.FriendRequest{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fail(http.StatusNotFound, "Cette invitation n'existe plus")
	}
	return nil
}

// RemoveFriend : supprime l'amitié dans les deux sens.
func RemoveFriend(db *gorm.DB, meID, otherID uuid.UUID) error {
	return db.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("(player_id = ? AND friend_id = ?) OR (player_id = ? AND friend_id = ?)", meID, otherID, otherID, meID).Delete(&domain.Friend{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fail(http.StatusNotFound, "Ce joueur n'est pas dans tes amis")
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Guildes : lecture

// RoleOf : rôle d'un membre dans sa guilde.
func RoleOf(g *domain.Guild, m *domain.GuildMember) string {
	if g.OwnerID == m.PlayerID {
		return RoleChef
	}
	if m.Role == RoleOfficier {
		return RoleOfficier
	}
	return RoleMatelot
}

func canManage(role string) bool { return role == RoleChef || role == RoleOfficier }

// myGuild : la guilde de me et son rôle. Erreur si me n'a pas de guilde.
func myGuild(db *gorm.DB, me *domain.Player) (*domain.Guild, *domain.GuildMember, error) {
	if me.GuildID == nil {
		return nil, nil, fail(http.StatusBadRequest, "Tu n'es dans aucune guilde")
	}
	var g domain.Guild
	if err := db.First(&g, "id = ?", *me.GuildID).Error; err != nil {
		return nil, nil, errNotFound("Guilde")
	}
	var m domain.GuildMember
	if err := db.First(&m, "guild_id = ? AND player_id = ?", g.ID, me.ID).Error; err != nil {
		return nil, nil, errNotFound("Membre")
	}
	return &g, &m, nil
}

func memberCount(db *gorm.DB, guildID uuid.UUID) int {
	var n int64
	db.Model(&domain.GuildMember{}).Where("guild_id = ?", guildID).Count(&n)
	return int(n)
}

// Standing : une ligne du classement des guildes.
type Standing struct {
	GuildID    uuid.UUID
	Name       string
	Open       bool
	Members    int
	Reputation int
	Rank       int
}

// Standings : toutes les guildes, classées par réputation (somme de celle des
// membres), puis par nombre de membres, puis par nom.
func Standings(db *gorm.DB) ([]Standing, error) {
	var rows []struct {
		GuildID    uuid.UUID
		Name       string
		Open       bool
		Members    int
		Reputation int
	}
	err := db.Table("guilds").
		Select("guilds.id AS guild_id, guilds.name AS name, guilds.open AS open, COUNT(guild_members.player_id) AS members, COALESCE(SUM(players.reputation), 0) AS reputation").
		Joins("LEFT JOIN guild_members ON guild_members.guild_id = guilds.id").
		Joins("LEFT JOIN players ON players.id = guild_members.player_id").
		Group("guilds.id, guilds.name, guilds.open").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Reputation != rows[j].Reputation {
			return rows[i].Reputation > rows[j].Reputation
		}
		if rows[i].Members != rows[j].Members {
			return rows[i].Members > rows[j].Members
		}
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})
	out := make([]Standing, len(rows))
	for i, r := range rows {
		out[i] = Standing{GuildID: r.GuildID, Name: r.Name, Open: r.Open, Members: r.Members, Reputation: r.Reputation, Rank: i + 1}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Guildes : entrer, sortir

// addMember fait entrer p dans g et nettoie ses invitations et demandes.
func addMember(tx *gorm.DB, g *domain.Guild, playerID uuid.UUID, role string) error {
	if err := tx.Create(&domain.GuildMember{GuildID: g.ID, PlayerID: playerID, Role: role, JoinedAt: time.Now()}).Error; err != nil {
		return err
	}
	if err := tx.Model(&domain.Player{}).Where("id = ?", playerID).Update("guild_id", g.ID).Error; err != nil {
		return err
	}
	return tx.Where("player_id = ? AND declined_at IS NULL", playerID).Delete(&domain.GuildInvite{}).Error
}

// notifyManagers prévient le chef et les officiers (sauf except).
func notifyManagers(tx *gorm.DB, g *domain.Guild, except uuid.UUID, from *domain.Player, kind, subject, body string) {
	var members []domain.GuildMember
	tx.Where("guild_id = ?", g.ID).Find(&members)
	for i := range members {
		m := &members[i]
		if m.PlayerID != except && canManage(RoleOf(g, m)) {
			notify(tx, m.PlayerID, from, kind, subject, body)
		}
	}
}

func checkGuildName(db *gorm.DB, name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	n := len([]rune(name))
	if n < GuildNameMinRunes {
		return "", fail(http.StatusBadRequest, "Le nom de la guilde doit faire au moins 3 caractères")
	}
	if n > GuildNameMaxRunes {
		return "", fail(http.StatusBadRequest, "Le nom de la guilde fait au plus 24 caractères")
	}
	var count int64
	db.Model(&domain.Guild{}).Where("LOWER(name) = ?", strings.ToLower(name)).Count(&count)
	if count > 0 {
		return "", fail(http.StatusConflict, "Ce nom de guilde est déjà pris")
	}
	return name, nil
}

// CreateGuild : me fonde une guilde avec son ticket.
func CreateGuild(db *gorm.DB, meID uuid.UUID, name string, open bool) (*domain.Guild, error) {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return nil, err
	}
	if me.GuildID != nil {
		return nil, fail(http.StatusConflict, "Tu es déjà dans une guilde")
	}
	if me.GuildTicket < 1 {
		return nil, fail(http.StatusBadRequest, "Il te faut un ticket de guilde pour fonder une guilde")
	}
	name, err = checkGuildName(db, name)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	g := &domain.Guild{ID: uuid.New(), Name: name, OwnerID: meID, FounderID: &meID, Open: open, CreatedAt: now, UpdatedAt: now}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(g).Error; err != nil {
			return err
		}
		if err := addMember(tx, g, meID, ""); err != nil {
			return err
		}
		return tx.Model(&domain.Player{}).Where("id = ?", meID).Update("guild_ticket", gorm.Expr("guild_ticket - 1")).Error
	})
	if err != nil {
		return nil, err
	}
	return g, nil
}

// Join : me veut rejoindre la guilde. Il entre directement si la guilde est
// ouverte ou s'il y était invité ; sinon une demande part au chef et aux
// officiers (joined = false).
func Join(db *gorm.DB, meID, guildID uuid.UUID) (joined bool, err error) {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return false, err
	}
	if me.GuildID != nil {
		if *me.GuildID == guildID {
			return false, fail(http.StatusConflict, "Tu es déjà dans cette guilde")
		}
		return false, fail(http.StatusConflict, "Quitte d'abord ta guilde actuelle")
	}
	var g domain.Guild
	if err := db.First(&g, "id = ?", guildID).Error; err != nil {
		return false, errNotFound("Guilde")
	}
	now := time.Now()
	var inv domain.GuildInvite
	hasRow := db.Where("guild_id = ? AND player_id = ?", g.ID, meID).First(&inv).Error == nil
	invited := hasRow && inv.Kind == KindInvite && inv.DeclinedAt == nil

	if invited || g.Open {
		if memberCount(db, g.ID) >= GuildMaxMembers {
			return false, fail(http.StatusConflict, "La guilde "+g.Name+" est complète (15 membres)")
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			if err := addMember(tx, &g, meID, ""); err != nil {
				return err
			}
			notifyManagers(tx, &g, meID, me, "guild_join", me.Username+" a rejoint "+g.Name,
				me.Username+" fait maintenant partie de l'équipage de "+g.Name+".")
			return nil
		})
		return err == nil, err
	}

	if hasRow {
		switch {
		case inv.DeclinedAt == nil:
			return false, fail(http.StatusConflict, "Ta demande pour "+g.Name+" est déjà envoyée")
		case declinedRecently(inv.DeclinedAt, now):
			return false, fail(http.StatusConflict, g.Name+" a refusé ta demande. Réessaie demain.")
		}
		db.Delete(&inv)
	}
	var pending int64
	db.Model(&domain.GuildInvite{}).Where("player_id = ? AND kind = ? AND declined_at IS NULL", meID, KindRequest).Count(&pending)
	if pending >= MaxPendingGuildRequests {
		return false, fail(http.StatusConflict, "Tu as déjà 5 demandes en attente. Annule-en une d'abord.")
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&domain.GuildInvite{ID: uuid.New(), GuildID: g.ID, PlayerID: meID, Kind: KindRequest, CreatedAt: now}).Error; err != nil {
			return err
		}
		notifyManagers(tx, &g, meID, me, "guild_request", me.Username+" veut rejoindre "+g.Name,
			me.Username+" demande à rejoindre la guilde. Ouvre le menu Social (onglet Guilde) pour accepter ou refuser.")
		return nil
	})
	return false, err
}

// Dismiss : me refuse l'invitation de la guilde, ou retire sa propre demande.
func Dismiss(db *gorm.DB, meID, guildID uuid.UUID) error {
	var inv domain.GuildInvite
	if db.Where("guild_id = ? AND player_id = ? AND declined_at IS NULL", guildID, meID).First(&inv).Error != nil {
		return fail(http.StatusNotFound, "Cette invitation n'existe plus")
	}
	if inv.Kind == KindRequest {
		return db.Delete(&inv).Error
	}
	now := time.Now()
	return db.Model(&inv).Update("declined_at", now).Error
}

// Invite : le chef ou un officier invite target. Si target avait déjà
// demandé à entrer, il entre tout de suite (joined = true).
func Invite(db *gorm.DB, meID, targetID uuid.UUID) (joined bool, err error) {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return false, err
	}
	g, m, err := myGuild(db, me)
	if err != nil {
		return false, err
	}
	if !canManage(RoleOf(g, m)) {
		return false, fail(http.StatusForbidden, "Seuls le chef et les officiers peuvent inviter")
	}
	if targetID == meID {
		return false, fail(http.StatusBadRequest, "Tu es déjà dans la guilde")
	}
	target, err := loadPlayer(db, targetID)
	if err != nil {
		return false, err
	}
	if target.GuildID != nil {
		if *target.GuildID == g.ID {
			return false, fail(http.StatusConflict, target.Username+" est déjà dans la guilde")
		}
		return false, fail(http.StatusConflict, target.Username+" est déjà dans une autre guilde")
	}
	if memberCount(db, g.ID) >= GuildMaxMembers {
		return false, fail(http.StatusConflict, "La guilde est complète (15 membres)")
	}
	now := time.Now()
	var inv domain.GuildInvite
	if db.Where("guild_id = ? AND player_id = ?", g.ID, targetID).First(&inv).Error == nil {
		switch {
		case inv.Kind == KindRequest && inv.DeclinedAt == nil:
			return true, AcceptRequest(db, meID, targetID)
		case inv.DeclinedAt == nil:
			return false, fail(http.StatusConflict, "Invitation déjà envoyée à "+target.Username)
		case inv.Kind == KindInvite && declinedRecently(inv.DeclinedAt, now):
			return false, fail(http.StatusConflict, target.Username+" a refusé l'invitation. Réessaie demain.")
		}
		db.Delete(&inv)
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		by := meID
		if err := tx.Create(&domain.GuildInvite{ID: uuid.New(), GuildID: g.ID, PlayerID: targetID, Kind: KindInvite, ByID: &by, CreatedAt: now}).Error; err != nil {
			return err
		}
		notify(tx, targetID, me, "guild_invite", "Invitation dans la guilde "+g.Name,
			me.Username+" t'invite à rejoindre la guilde "+g.Name+". Ouvre le menu Social (onglet Guilde) pour accepter ou refuser.")
		return nil
	})
	return false, err
}

// AcceptRequest : le chef ou un officier accepte la demande de playerID.
func AcceptRequest(db *gorm.DB, meID, playerID uuid.UUID) error {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return err
	}
	g, m, err := myGuild(db, me)
	if err != nil {
		return err
	}
	if !canManage(RoleOf(g, m)) {
		return fail(http.StatusForbidden, "Seuls le chef et les officiers peuvent accepter")
	}
	var inv domain.GuildInvite
	if db.Where("guild_id = ? AND player_id = ? AND kind = ? AND declined_at IS NULL", g.ID, playerID, KindRequest).First(&inv).Error != nil {
		return fail(http.StatusNotFound, "Cette demande n'existe plus")
	}
	p, err := loadPlayer(db, playerID)
	if err != nil {
		return err
	}
	if p.GuildID != nil {
		db.Delete(&inv)
		return fail(http.StatusConflict, p.Username+" a déjà rejoint une autre guilde")
	}
	if memberCount(db, g.ID) >= GuildMaxMembers {
		return fail(http.StatusConflict, "La guilde est complète (15 membres)")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := addMember(tx, g, playerID, ""); err != nil {
			return err
		}
		notify(tx, playerID, me, "guild_accept", "Bienvenue dans "+g.Name+" !",
			"Ta demande a été acceptée par "+me.Username+". Tu fais maintenant partie de la guilde "+g.Name+".")
		return nil
	})
}

// DeclineRequest : le chef ou un officier refuse une demande, ou annule une
// invitation envoyée.
func DeclineRequest(db *gorm.DB, meID, playerID uuid.UUID) error {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return err
	}
	g, m, err := myGuild(db, me)
	if err != nil {
		return err
	}
	if !canManage(RoleOf(g, m)) {
		return fail(http.StatusForbidden, "Seuls le chef et les officiers peuvent gérer les demandes")
	}
	var inv domain.GuildInvite
	if db.Where("guild_id = ? AND player_id = ? AND declined_at IS NULL", g.ID, playerID).First(&inv).Error != nil {
		return fail(http.StatusNotFound, "Cette demande n'existe plus")
	}
	if inv.Kind == KindInvite {
		return db.Delete(&inv).Error // invitation annulée
	}
	now := time.Now()
	return db.Model(&inv).Update("declined_at", now).Error
}

// Kick : exclure un membre. Le chef peut exclure tout le monde, un officier
// seulement les matelots.
func Kick(db *gorm.DB, meID, playerID uuid.UUID) error {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return err
	}
	g, m, err := myGuild(db, me)
	if err != nil {
		return err
	}
	myRole := RoleOf(g, m)
	if !canManage(myRole) {
		return fail(http.StatusForbidden, "Seuls le chef et les officiers peuvent exclure")
	}
	if playerID == meID {
		return fail(http.StatusBadRequest, "Pour partir, utilise « Quitter »")
	}
	var target domain.GuildMember
	if db.First(&target, "guild_id = ? AND player_id = ?", g.ID, playerID).Error != nil {
		return fail(http.StatusNotFound, "Ce joueur n'est pas dans la guilde")
	}
	if myRole == RoleOfficier && RoleOf(g, &target) != RoleMatelot {
		return fail(http.StatusForbidden, "Un officier ne peut exclure que des matelots")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := removeMember(tx, g.ID, playerID); err != nil {
			return err
		}
		notify(tx, playerID, me, "guild_kick", "Tu as quitté "+g.Name,
			me.Username+" t'a exclu de la guilde "+g.Name+".")
		return nil
	})
}

func removeMember(tx *gorm.DB, guildID, playerID uuid.UUID) error {
	if err := tx.Where("guild_id = ? AND player_id = ?", guildID, playerID).Delete(&domain.GuildMember{}).Error; err != nil {
		return err
	}
	if err := returnMemberShips(tx, guildID, playerID); err != nil {
		return err
	}
	return tx.Model(&domain.Player{}).Where("id = ?", playerID).Update("guild_id", nil).Error
}

// SetRole : le chef nomme un officier, rétrograde en matelot, ou passe la
// barre (role = chef : l'ancien chef devient officier).
func SetRole(db *gorm.DB, meID, playerID uuid.UUID, role string) error {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return err
	}
	g, m, err := myGuild(db, me)
	if err != nil {
		return err
	}
	if RoleOf(g, m) != RoleChef {
		return fail(http.StatusForbidden, "Seul le chef peut changer les rôles")
	}
	if playerID == meID {
		return fail(http.StatusBadRequest, "Choisis un autre membre")
	}
	var target domain.GuildMember
	if db.First(&target, "guild_id = ? AND player_id = ?", g.ID, playerID).Error != nil {
		return fail(http.StatusNotFound, "Ce joueur n'est pas dans la guilde")
	}
	switch role {
	case RoleOfficier, RoleMatelot:
		stored := ""
		if role == RoleOfficier {
			stored = RoleOfficier
		}
		if err := db.Model(&domain.GuildMember{}).Where("guild_id = ? AND player_id = ?", g.ID, playerID).Update("role", stored).Error; err != nil {
			return err
		}
		if role == RoleOfficier && target.Role != RoleOfficier {
			notify(db, playerID, me, "guild_role", "Tu es officier de "+g.Name,
				me.Username+" t'a nommé officier : tu peux maintenant inviter des joueurs, accepter les demandes et exclure des matelots.")
		}
		return nil
	case RoleChef:
		return db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&domain.Guild{}).Where("id = ?", g.ID).Updates(map[string]interface{}{"owner_id": playerID, "updated_at": time.Now()}).Error; err != nil {
				return err
			}
			if err := tx.Model(&domain.GuildMember{}).Where("guild_id = ? AND player_id = ?", g.ID, meID).Update("role", RoleOfficier).Error; err != nil {
				return err
			}
			if err := tx.Model(&domain.GuildMember{}).Where("guild_id = ? AND player_id = ?", g.ID, playerID).Update("role", "").Error; err != nil {
				return err
			}
			notify(tx, playerID, me, "guild_role", "Tu es le nouveau chef de "+g.Name,
				me.Username+" t'a confié la barre de "+g.Name+". "+me.Username+" reste officier.")
			return nil
		})
	}
	return fail(http.StatusBadRequest, "Rôle inconnu")
}

// SetOpen : le chef choisit guilde ouverte ou sur demande.
func SetOpen(db *gorm.DB, meID uuid.UUID, open bool) error {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return err
	}
	g, m, err := myGuild(db, me)
	if err != nil {
		return err
	}
	if RoleOf(g, m) != RoleChef {
		return fail(http.StatusForbidden, "Seul le chef peut changer ce réglage")
	}
	return db.Model(&domain.Guild{}).Where("id = ?", g.ID).Updates(map[string]interface{}{"open": open, "updated_at": time.Now()}).Error
}

// Leave : me quitte sa guilde. Le chef qui part laisse la barre au plus
// ancien officier, sinon au plus ancien matelot. Le dernier qui part
// dissout la guilde.
func Leave(db *gorm.DB, meID uuid.UUID) (dissolved bool, err error) {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return false, err
	}
	g, m, err := myGuild(db, me)
	if err != nil {
		return false, err
	}
	wasChef := RoleOf(g, m) == RoleChef
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := removeMember(tx, g.ID, meID); err != nil {
			return err
		}
		var rest []domain.GuildMember
		if err := tx.Where("guild_id = ?", g.ID).Order("joined_at ASC").Find(&rest).Error; err != nil {
			return err
		}
		if len(rest) == 0 {
			dissolved = true
			return dissolve(tx, g)
		}
		if !wasChef {
			return nil
		}
		heir := rest[0]
		for _, r := range rest {
			if r.Role == RoleOfficier {
				heir = r
				break
			}
		}
		if err := tx.Model(&domain.Guild{}).Where("id = ?", g.ID).Updates(map[string]interface{}{"owner_id": heir.PlayerID, "updated_at": time.Now()}).Error; err != nil {
			return err
		}
		if err := tx.Model(&domain.GuildMember{}).Where("guild_id = ? AND player_id = ?", g.ID, heir.PlayerID).Update("role", "").Error; err != nil {
			return err
		}
		notify(tx, heir.PlayerID, nil, "guild_role", "Tu es le nouveau chef de "+g.Name,
			me.Username+" a quitté la guilde : c'est toi qui prends la barre de "+g.Name+".")
		return nil
	})
	return dissolved, err
}

// dissolve supprime une guilde vide et rend son ticket au fondateur.
func dissolve(tx *gorm.DB, g *domain.Guild) error {
	if err := returnGuildShips(tx, g.ID); err != nil {
		return err
	}
	if err := tx.Where("guild_id = ?", g.ID).Delete(&domain.GuildInvite{}).Error; err != nil {
		return err
	}
	if err := tx.Model(&domain.Player{}).Where("guild_id = ?", g.ID).Update("guild_id", nil).Error; err != nil {
		return err
	}
	if err := tx.Delete(&domain.Guild{}, "id = ?", g.ID).Error; err != nil {
		return err
	}
	founder := g.OwnerID
	if g.FounderID != nil {
		founder = *g.FounderID
	}
	return tx.Model(&domain.Player{}).Where("id = ? AND guild_ticket < 1", founder).Update("guild_ticket", 1).Error
}

// ---------------------------------------------------------------------------
// Mise à niveau des anciennes données (appelée au démarrage, sans danger si
// elle tourne plusieurs fois).

// MigrateLegacy :
//   - une amitié à sens unique (ancien système) devient une invitation en
//     attente, que l'autre joueur pourra accepter ;
//   - les guildes sans fondateur connu prennent leur chef comme fondateur ;
//   - les guildes vides (le chef est parti avec l'ancien système) sont
//     dissoutes et le ticket rendu ;
//   - players.guild_id est recalé sur guild_members.
func MigrateLegacy(db *gorm.DB) (converted, dissolved int, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		var oneWay []domain.Friend
		if err := tx.Where("NOT EXISTS (SELECT 1 FROM friends r WHERE r.player_id = friends.friend_id AND r.friend_id = friends.player_id)").Find(&oneWay).Error; err != nil {
			return err
		}
		for _, f := range oneWay {
			var n int64
			tx.Model(&domain.FriendRequest{}).Where("from_id = ? AND to_id = ?", f.PlayerID, f.FriendID).Count(&n)
			if n == 0 {
				if err := tx.Create(&domain.FriendRequest{ID: uuid.New(), FromID: f.PlayerID, ToID: f.FriendID, CreatedAt: f.CreatedAt}).Error; err != nil {
					return err
				}
			}
			if err := tx.Delete(&domain.Friend{}, "id = ?", f.ID).Error; err != nil {
				return err
			}
			converted++
		}

		if err := tx.Exec("UPDATE guilds SET founder_id = owner_id WHERE founder_id IS NULL").Error; err != nil {
			return err
		}

		// Membres dont la fiche joueur ne pointe pas vers la guilde (ou
		// l'inverse) : guild_members fait foi.
		if err := tx.Exec("UPDATE players SET guild_id = NULL WHERE guild_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM guild_members m WHERE m.player_id = players.id AND m.guild_id = players.guild_id)").Error; err != nil {
			return err
		}

		var guilds []domain.Guild
		if err := tx.Find(&guilds).Error; err != nil {
			return err
		}
		for i := range guilds {
			g := &guilds[i]
			var members []domain.GuildMember
			tx.Where("guild_id = ?", g.ID).Order("joined_at ASC").Find(&members)
			if len(members) == 0 {
				if err := dissolve(tx, g); err != nil {
					return err
				}
				dissolved++
				continue
			}
			// Chef parti avec l'ancien système : le plus ancien membre prend la barre.
			chefHere := false
			for _, m := range members {
				if m.PlayerID == g.OwnerID {
					chefHere = true
				}
			}
			if !chefHere {
				if err := tx.Model(&domain.Guild{}).Where("id = ?", g.ID).Update("owner_id", members[0].PlayerID).Error; err != nil {
					return err
				}
			}
			for _, m := range members {
				if err := tx.Model(&domain.Player{}).Where("id = ? AND guild_id IS NULL", m.PlayerID).Update("guild_id", g.ID).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	return converted, dissolved, err
}
