package social

import (
	"sort"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/profile"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// PlayerCard : un joueur tel qu'affiché dans le menu Social.
type PlayerCard struct {
	ID         uuid.UUID  `json:"id"`
	Username   string     `json:"username"`
	Avatar     string     `json:"avatar,omitempty"` // template_id du capitaine choisi
	Reputation int        `json:"reputation"`
	GuildID    *uuid.UUID `json:"guild_id,omitempty"`
	GuildName  string     `json:"guild_name,omitempty"`
	// Role : rôle dans la guilde (liste des membres seulement).
	Role string `json:"role,omitempty"`
	// Relation : friend, sent, received ou none (recherche seulement).
	Relation string `json:"relation,omitempty"`
	// Since : date d'amitié, d'entrée dans la guilde ou de l'invitation.
	Since time.Time `json:"since,omitempty"`
}

// GuildCard : une guilde dans la liste des guildes ou dans une invitation.
type GuildCard struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Open        bool      `json:"open"`
	MemberCount int       `json:"member_count"`
	MaxMembers  int       `json:"max_members"`
	Reputation  int       `json:"reputation"`
	Rank        int       `json:"rank"`
	// Status : invited (la guilde m'a invité), requested (j'ai demandé) ou vide.
	Status string `json:"status,omitempty"`
	// By : qui a envoyé l'invitation.
	By string `json:"by,omitempty"`
}

// GuildView : ma guilde, en détail.
type GuildView struct {
	ID          uuid.UUID    `json:"id"`
	Name        string       `json:"name"`
	OwnerID     uuid.UUID    `json:"owner_id"`
	Open        bool         `json:"open"`
	MyRole      string       `json:"my_role"`
	Reputation  int          `json:"reputation"`
	Rank        int          `json:"rank"`
	MemberCount int          `json:"member_count"`
	MaxMembers  int          `json:"max_members"`
	Members     []PlayerCard `json:"members"`
	// Requests / Invited : visibles du chef et des officiers seulement.
	Requests  []PlayerCard `json:"requests"`
	Invited   []PlayerCard `json:"invited"`
	CreatedAt time.Time    `json:"created_at"`
}

// Overview : tout le menu Social en un appel.
type Overview struct {
	Friends  []PlayerCard `json:"friends"`
	Incoming []PlayerCard `json:"incoming"` // invitations d'ami reçues
	Outgoing []PlayerCard `json:"outgoing"` // invitations d'ami envoyées
	Guild    *GuildView   `json:"guild,omitempty"`
	// GuildInvites : invitations de guilde reçues ; GuildRequests : mes
	// demandes en attente.
	GuildInvites  []GuildCard `json:"guild_invites"`
	GuildRequests []GuildCard `json:"guild_requests"`
	GuildTicket   int         `json:"guild_ticket"`
	// Pending : ce qui attend une réponse de ma part (pastille du bouton
	// Social) : invitations reçues + demandes à traiter si je gère la guilde.
	Pending int `json:"pending"`
}

func guildNames(db *gorm.DB, ids []uuid.UUID) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return out
	}
	var gs []domain.Guild
	db.Select("id, name").Where("id IN ?", ids).Find(&gs)
	for _, g := range gs {
		out[g.ID] = g.Name
	}
	return out
}

// Cards construit les fiches des joueurs donnés, dans l'ordre donné.
func Cards(db *gorm.DB, ids []uuid.UUID) []PlayerCard {
	out := make([]PlayerCard, 0, len(ids))
	if len(ids) == 0 {
		return out
	}
	var ps []domain.Player
	db.Select("id, username, guild_id, reputation").Where("id IN ?", ids).Find(&ps)
	byID := make(map[uuid.UUID]*domain.Player, len(ps))
	var gids []uuid.UUID
	for i := range ps {
		byID[ps[i].ID] = &ps[i]
		if ps[i].GuildID != nil {
			gids = append(gids, *ps[i].GuildID)
		}
	}
	names := guildNames(db, gids)
	avatars := profile.AvatarsFor(db, ids)
	for _, id := range ids {
		p := byID[id]
		if p == nil {
			continue
		}
		c := PlayerCard{ID: p.ID, Username: p.Username, Avatar: avatars[p.ID], Reputation: p.Reputation, GuildID: p.GuildID}
		if p.GuildID != nil {
			c.GuildName = names[*p.GuildID]
		}
		out = append(out, c)
	}
	return out
}

func standingsByID(db *gorm.DB) map[uuid.UUID]Standing {
	st, _ := Standings(db)
	out := make(map[uuid.UUID]Standing, len(st))
	for _, s := range st {
		out[s.GuildID] = s
	}
	return out
}

// GetOverview : l'état complet du menu Social de me.
func GetOverview(db *gorm.DB, meID uuid.UUID) (*Overview, error) {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return nil, err
	}
	ov := &Overview{GuildTicket: me.GuildTicket, GuildInvites: []GuildCard{}, GuildRequests: []GuildCard{}}

	// Amis, triés par pseudo.
	var friends []domain.Friend
	db.Where("player_id = ?", meID).Find(&friends)
	ids := make([]uuid.UUID, 0, len(friends))
	since := map[uuid.UUID]time.Time{}
	for _, f := range friends {
		ids = append(ids, f.FriendID)
		since[f.FriendID] = f.CreatedAt
	}
	ov.Friends = Cards(db, ids)
	for i := range ov.Friends {
		ov.Friends[i].Since = since[ov.Friends[i].ID]
	}
	sort.SliceStable(ov.Friends, func(i, j int) bool {
		return strings.ToLower(ov.Friends[i].Username) < strings.ToLower(ov.Friends[j].Username)
	})

	// Invitations d'ami, plus récentes d'abord.
	var reqs []domain.FriendRequest
	db.Where("(from_id = ? OR to_id = ?) AND declined_at IS NULL", meID, meID).Order("created_at DESC").Find(&reqs)
	var in, out []uuid.UUID
	reqSince := map[uuid.UUID]time.Time{}
	for _, r := range reqs {
		if r.ToID == meID {
			in = append(in, r.FromID)
			reqSince[r.FromID] = r.CreatedAt
		} else {
			out = append(out, r.ToID)
			reqSince[r.ToID] = r.CreatedAt
		}
	}
	ov.Incoming = Cards(db, in)
	ov.Outgoing = Cards(db, out)
	for _, l := range [][]PlayerCard{ov.Incoming, ov.Outgoing} {
		for i := range l {
			l[i].Since = reqSince[l[i].ID]
		}
	}
	ov.Pending = len(ov.Incoming)

	if me.GuildID != nil {
		gv, err := GetGuildView(db, me)
		if err == nil {
			ov.Guild = gv
			ov.Pending += len(gv.Requests)
		}
	} else {
		var invs []domain.GuildInvite
		db.Where("player_id = ? AND declined_at IS NULL", meID).Order("created_at DESC").Find(&invs)
		if len(invs) > 0 {
			st := standingsByID(db)
			byIDs := make([]uuid.UUID, 0)
			for _, inv := range invs {
				if inv.ByID != nil {
					byIDs = append(byIDs, *inv.ByID)
				}
			}
			byNames := map[uuid.UUID]string{}
			for _, c := range Cards(db, byIDs) {
				byNames[c.ID] = c.Username
			}
			for _, inv := range invs {
				s, ok := st[inv.GuildID]
				if !ok {
					continue
				}
				card := GuildCard{ID: inv.GuildID, Name: s.Name, Open: s.Open, MemberCount: s.Members,
					MaxMembers: GuildMaxMembers, Reputation: s.Reputation, Rank: s.Rank}
				if inv.Kind == KindInvite {
					card.Status = "invited"
					if inv.ByID != nil {
						card.By = byNames[*inv.ByID]
					}
					ov.GuildInvites = append(ov.GuildInvites, card)
				} else {
					card.Status = "requested"
					ov.GuildRequests = append(ov.GuildRequests, card)
				}
			}
			ov.Pending += len(ov.GuildInvites)
		}
	}
	return ov, nil
}

// GetGuildView : la guilde de me en détail.
func GetGuildView(db *gorm.DB, me *domain.Player) (*GuildView, error) {
	g, m, err := myGuild(db, me)
	if err != nil {
		return nil, err
	}
	myRole := RoleOf(g, m)
	gv := &GuildView{ID: g.ID, Name: g.Name, OwnerID: g.OwnerID, Open: g.Open, MyRole: myRole,
		MaxMembers: GuildMaxMembers, CreatedAt: g.CreatedAt, Requests: []PlayerCard{}, Invited: []PlayerCard{}}
	if s, ok := standingsByID(db)[g.ID]; ok {
		gv.Reputation, gv.Rank = s.Reputation, s.Rank
	}

	var members []domain.GuildMember
	db.Where("guild_id = ?", g.ID).Order("joined_at ASC").Find(&members)
	ids := make([]uuid.UUID, len(members))
	mByID := map[uuid.UUID]*domain.GuildMember{}
	for i := range members {
		ids[i] = members[i].PlayerID
		mByID[members[i].PlayerID] = &members[i]
	}
	gv.Members = Cards(db, ids)
	rank := map[string]int{RoleChef: 0, RoleOfficier: 1, RoleMatelot: 2}
	for i := range gv.Members {
		mm := mByID[gv.Members[i].ID]
		gv.Members[i].Role = RoleOf(g, mm)
		gv.Members[i].Since = mm.JoinedAt
		gv.Members[i].GuildName = "" // évident ici
	}
	sort.SliceStable(gv.Members, func(i, j int) bool {
		return rank[gv.Members[i].Role] < rank[gv.Members[j].Role]
	})
	gv.MemberCount = len(gv.Members)

	if canManage(myRole) {
		var invs []domain.GuildInvite
		db.Where("guild_id = ? AND declined_at IS NULL", g.ID).Order("created_at DESC").Find(&invs)
		var reqIDs, invIDs []uuid.UUID
		when := map[uuid.UUID]time.Time{}
		for _, inv := range invs {
			when[inv.PlayerID] = inv.CreatedAt
			if inv.Kind == KindRequest {
				reqIDs = append(reqIDs, inv.PlayerID)
			} else {
				invIDs = append(invIDs, inv.PlayerID)
			}
		}
		gv.Requests = Cards(db, reqIDs)
		gv.Invited = Cards(db, invIDs)
		for _, l := range [][]PlayerCard{gv.Requests, gv.Invited} {
			for i := range l {
				l[i].Since = when[l[i].ID]
			}
		}
	}
	return gv, nil
}

// ListGuilds : les guildes (filtrées par nom si query n'est pas vide), avec
// mon statut pour chacune. Les mieux classées d'abord, 50 au plus.
func ListGuilds(db *gorm.DB, meID uuid.UUID, query string) ([]GuildCard, error) {
	st, err := Standings(db)
	if err != nil {
		return nil, err
	}
	status := map[uuid.UUID]string{}
	var invs []domain.GuildInvite
	db.Where("player_id = ? AND declined_at IS NULL", meID).Find(&invs)
	for _, inv := range invs {
		if inv.Kind == KindInvite {
			status[inv.GuildID] = "invited"
		} else {
			status[inv.GuildID] = "requested"
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]GuildCard, 0)
	for _, s := range st {
		if q != "" && !strings.Contains(strings.ToLower(s.Name), q) {
			continue
		}
		out = append(out, GuildCard{ID: s.GuildID, Name: s.Name, Open: s.Open, MemberCount: s.Members,
			MaxMembers: GuildMaxMembers, Reputation: s.Reputation, Rank: s.Rank, Status: status[s.GuildID]})
		if len(out) >= 50 {
			break
		}
	}
	return out, nil
}

// Search : joueurs dont le pseudo contient query (me exclu), avec la relation.
func Search(db *gorm.DB, meID uuid.UUID, query string) ([]PlayerCard, error) {
	query = strings.TrimSpace(query)
	var ps []domain.Player
	if err := db.Select("id, username").Where("LOWER(username) LIKE ? AND id <> ?", "%"+strings.ToLower(query)+"%", meID).
		Order("username").Limit(30).Find(&ps).Error; err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(ps))
	for i := range ps {
		ids[i] = ps[i].ID
	}
	cards := Cards(db, ids)
	rel := Relations(db, meID, ids)
	for i := range cards {
		cards[i].Relation = rel[cards[i].ID]
	}
	return cards, nil
}
