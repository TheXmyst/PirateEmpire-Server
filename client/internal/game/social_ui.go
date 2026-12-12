package game

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
)

// =============================================================================
//  MENU SOCIAL  (social_ui.go)
// =============================================================================
//
// Trois onglets :
//   - Amis : chercher un joueur et l'inviter, répondre aux invitations reçues,
//     voir ses amis (Écrire, Retirer) et ses invitations envoyées ;
//   - Guilde : sans guilde, fonder (ticket), répondre aux invitations, voir
//     ses demandes et la liste des guildes (Rejoindre / Demander) ; avec une
//     guilde, ses membres et, pour le chef et les officiers, le recrutement
//     (inviter, demandes à traiter) et la gestion (rôles, exclusion) ;
//   - Classement : joueurs et guildes.
//
// Tout vient du serveur (GET /social) : plus rien n'est gardé sur l'appareil.
// Chaque action renvoie le menu à jour. La pastille du bouton Social compte
// ce qui attend une réponse ; elle est rafraîchie toutes les 60 s.
// =============================================================================

const socialPollEvery = 60 * time.Second

const (
	socFocusNone = iota
	socFocusSearch
	socFocusGuildName
)

type socialUI struct {
	playerID uuid.UUID
	ov       *client.SocialOverview
	polled   bool
	polling  bool
	lastPoll time.Time

	tab      string // friends, guild, board
	boardTab string // players, guilds
	players  []client.LeaderboardEntry
	guilds   []client.LeaderboardEntry
	boardAt  time.Time

	guildList   []client.SocialGuildCard
	guildListAt time.Time

	hangar *client.HangarView // hangar de navires de ma guilde

	query      string
	results    []client.SocialPlayer
	resultsFor string // onglet de la recherche affichée
	guildName  string
	guildOpen  bool
	focus      int

	scrollFriends, scrollGuild, scrollBoard float64
	expanded                                uuid.UUID // membre dont les actions sont dépliées
	confirm                                 string    // bouton qui attend une confirmation

	busy bool
	err  string
	info string
}

// scrollPtr : défilement de l'onglet affiché.
func (s *socialUI) scrollPtr() *float64 {
	switch s.tab {
	case "guild":
		return &s.scrollGuild
	case "board":
		return &s.scrollBoard
	}
	return &s.scrollFriends
}

// socialTyping : un champ du menu Social reçoit le clavier.
func (g *Game) socialTyping() bool {
	return g.ui.ShowSocialUI && g.soc.focus != socFocusNone
}

// ---------------------------------------------------------------------------
// Données

// updateSocial : sondage régulier (pastille du bouton Social).
func (g *Game) updateSocial() {
	if g.player == nil || g.state == StateLogin {
		return
	}
	s := &g.soc
	if s.playerID != g.player.ID {
		*s = socialUI{playerID: g.player.ID}
		g.ui.ShowSocialUI = false
	}
	if s.polling || time.Since(s.lastPoll) < socialPollEvery {
		return
	}
	g.refreshSocial()
}

func (g *Game) refreshSocial() {
	s := &g.soc
	if s.polling {
		return
	}
	s.polling = true
	s.lastPoll = time.Now()
	go func() {
		defer func() { s.polling = false }()
		ov, err := g.api.GetSocial()
		if err != nil {
			if g.ui.ShowSocialUI && s.ov == nil {
				s.err = friendlyError(err)
			}
			return
		}
		g.setSocialOverview(ov)
	}()
}

func (g *Game) setSocialOverview(ov *client.SocialOverview) {
	s := &g.soc
	if s.polled && s.ov != nil && ov.Pending > s.ov.Pending && !g.ui.ShowSocialUI {
		g.showToast("Nouvelle invitation dans le menu Social")
	}
	s.ov = ov
	s.polled = true
	if ov.Guild == nil && (s.guildListAt.IsZero() || time.Since(s.guildListAt) > 30*time.Second) && s.tab == "guild" {
		g.fetchGuildList()
	}
	switch {
	case ov.Guild == nil:
		s.hangar = nil
	case g.ui.ShowSocialUI && s.tab == "guild":
		g.fetchHangar() // membres partis, navires rentrés...
	}
}

func (g *Game) socialPending() int {
	if g.soc.ov == nil {
		return 0
	}
	return g.soc.ov.Pending
}

// openSocialUI : ouvre le menu (appelé par le bouton de la barre du bas).
func (g *Game) openSocialUI() {
	s := &g.soc
	if s.tab == "" {
		s.tab = "friends"
		// Une invitation de guilde ou une demande à traiter : on arrive dessus.
		if ov := s.ov; ov != nil && len(ov.Incoming) == 0 &&
			(len(ov.GuildInvites) > 0 || (ov.Guild != nil && len(ov.Guild.Requests) > 0)) {
			s.tab = "guild"
		}
	}
	if s.boardTab == "" {
		s.boardTab = "players"
	}
	s.err, s.info, s.confirm = "", "", ""
	g.ui.ShowSocialUI = true
	g.refreshSocial()
	g.onSocialTab()
}

func (g *Game) setSocialTab(tab string) {
	s := &g.soc
	s.tab = tab
	s.focus = socFocusNone
	s.confirm = ""
	s.err, s.info = "", ""
	g.onSocialTab()
}

func (g *Game) onSocialTab() {
	s := &g.soc
	switch s.tab {
	case "board":
		if time.Since(s.boardAt) > 30*time.Second {
			g.fetchLeaderboards()
		}
	case "guild":
		if s.ov == nil || s.ov.Guild == nil {
			g.fetchGuildList()
		} else {
			g.fetchHangar()
		}
	}
}

// fetchHangar : recharge le hangar de navires de la guilde.
func (g *Game) fetchHangar() {
	s := &g.soc
	go func() {
		if h, err := g.api.GetGuildHangar(); err == nil {
			s.hangar = h
		} else {
			s.hangar = nil
		}
	}()
}

// hangarDo : déposer ou reprendre un navire, puis rafraîchir le hangar et l'île.
func (g *Game) hangarDo(path string, shipID uuid.UUID) {
	s := &g.soc
	if s.busy {
		return
	}
	s.busy = true
	s.err, s.info, s.confirm = "", "", ""
	go func() {
		defer func() { s.busy = false }()
		res, err := g.api.HangarAction(path, shipID)
		if err != nil {
			s.err = friendlyError(err)
			return
		}
		s.info = res.Message
		s.hangar = res.Hangar
		if captains, cerr := g.api.GetCaptains(); cerr == nil {
			g.captains = captains
		}
		g.refreshStatusAfterDevAction()
	}()
}

// socialHangarRows : le hangar de la guilde, puis mes navires libres au port.
func (g *Game) socialHangarRows(b *socRowsBuilder) {
	h := g.soc.hangar
	if h == nil {
		return
	}
	b.header(fmt.Sprintf("Hangar de la guilde (%d / %d)", len(h.Ships), h.Capacity))
	b.text(fmt.Sprintf("Chacun y range jusqu'à %d navires : ils ne comptent plus sur ton île et serviront aux batailles de guilde. Tu peux reprendre les tiens quand tu veux, et ils rentrent tout seuls si tu quittes la guilde.", h.PerMember))
	for _, sh := range h.Ships {
		id := sh.ID
		if sh.Mine {
			b.card(sh.Name, shipTypeLabel(sh.Type), "À toi", false, false,
				socBtn{label: "Reprendre", kind: btnSecondary, act: func() { g.hangarDo("/guild/hangar/withdraw", id) }})
		} else {
			b.card(sh.Name, shipTypeLabel(sh.Type), "À "+sh.OwnerName, false, false)
		}
	}
	if g.player == nil || len(g.player.Islands) == 0 {
		return
	}
	var free []domain.Ship
	for _, s := range g.player.Islands[0].Ships {
		if s.FleetID == nil && s.State != "UnderConstruction" && s.State != "Destroyed" && s.State != domain.ShipStateGuildHangar {
			free = append(free, s)
		}
	}
	if len(free) == 0 {
		return
	}
	b.header(fmt.Sprintf("Tes navires libres au port (%d / %d au hangar)", h.MyCount, h.PerMember))
	full := h.MyCount >= h.PerMember
	for _, sh := range free {
		id := sh.ID
		sub := "Part seul : capitaine et matelots restent sur l'île"
		kind := btnPrimary
		if full {
			kind, sub = btnDisabled, "Ta part du hangar est pleine"
		}
		b.card(sh.Name, shipTypeLabel(sh.Type), sub, false, false,
			socBtn{label: "Au hangar", kind: kind, act: func() { g.hangarDo("/guild/hangar/deposit", id) }})
	}
}

func (g *Game) fetchLeaderboards() {
	s := &g.soc
	s.boardAt = time.Now()
	go func() {
		if p, err := g.api.GetLeaderboardPlayers(); err == nil {
			s.players = p
		}
		if gl, err := g.api.GetLeaderboardGuilds(); err == nil {
			s.guilds = gl
		}
	}()
}

func (g *Game) fetchGuildList() {
	s := &g.soc
	s.guildListAt = time.Now()
	go func() {
		if l, err := g.api.ListGuilds(""); err == nil {
			s.guildList = l
		}
	}()
}

// socialDo lance une action serveur et applique le menu renvoyé.
func (g *Game) socialDo(path string, body map[string]interface{}) {
	s := &g.soc
	if s.busy {
		return
	}
	s.busy = true
	s.err, s.info, s.confirm = "", "", ""
	go func() {
		defer func() { s.busy = false }()
		res, err := g.api.SocialAction(path, body)
		if err != nil {
			s.err = friendlyError(err)
			return
		}
		s.info = res.Message
		if res.Overview != nil {
			g.setSocialOverview(res.Overview)
		}
		// Les boutons des résultats de recherche et de la liste des guildes
		// dépendent de ce qui vient de changer.
		if len(s.results) > 0 {
			g.socialSearch()
		}
		if res.Overview != nil && res.Overview.Guild == nil {
			g.fetchGuildList()
		}
	}()
}

func (g *Game) socialSearch() {
	s := &g.soc
	q := strings.TrimSpace(s.query)
	if len([]rune(q)) < 2 {
		s.err = "Tape au moins 2 lettres du pseudo."
		return
	}
	tab := s.tab
	go func() {
		res, err := g.api.SearchPlayers(q)
		if err != nil {
			s.err = friendlyError(err)
			return
		}
		s.results = res
		s.resultsFor = tab
		if len(res) == 0 {
			s.info = "Aucun joueur trouvé pour « " + q + " »."
		}
	}()
}

// ---------------------------------------------------------------------------
// Géométrie (partagée par l'affichage et les clics)

const (
	socRowHeader = iota
	socRowText
	socRowCard
)

type socBtn struct {
	r     hudRect
	label string
	kind  buttonKind
	key   string // pour la confirmation (vide = pas de confirmation)
	act   func()
}

type socRow struct {
	kind      int
	r         hudRect
	title     string
	tag       string // petit libellé doré après le titre (rôle, statut)
	sub       string
	highlight bool
	btns      []socBtn
	// Joueur : avatar (template_id, vide = initiale) et nom pour l'initiale.
	player   bool
	avatarID string
	initial  string
}

type socLayout struct {
	win, close hudRect
	tabs       []hudRect
	area       hudRect
	top        []socBtn // boutons fixes au-dessus de la liste
	field      hudRect  // champ de saisie (recherche ou nom de guilde)
	fieldID    int
	header     hudRect // carte « ma guilde »
	list       hudRect // zone qui défile
	rows       []socRow
	contentH   float64
	subTabs    []hudRect // Classement : Joueurs / Guildes
}

var socTabs = []struct{ id, label string }{{"friends", "Amis"}, {"guild", "Guilde"}, {"board", "Classement"}}

const (
	socCardH = 56.0
	socGap   = 6.0
	socBtnH  = 34.0
)

func roleLabel(r string) string {
	switch r {
	case "chef":
		return "Chef"
	case "officier":
		return "Officier"
	}
	return "Matelot"
}

// socRowsBuilder empile les lignes de la liste.
type socRowsBuilder struct {
	x, w, y0, y float64
	rows        []socRow
	// Avatar de la prochaine carte (voir avatar()).
	nextPlayer           bool
	nextAvatar, nextName string
}

func (b *socRowsBuilder) header(s string) {
	if len(b.rows) > 0 {
		b.y += 8
	}
	b.rows = append(b.rows, socRow{kind: socRowHeader, r: hudRect{b.x, b.y, b.w, 26}, title: s})
	b.y += 30
}

func (b *socRowsBuilder) text(s string) {
	f := bodyFace(14, false)
	for _, l := range wrapText(s, f, b.w-16) {
		b.rows = append(b.rows, socRow{kind: socRowText, r: hudRect{b.x, b.y, b.w, 22}, title: l})
		b.y += lineH(22)
	}
	b.y += 4
}

// card ajoute une ligne avec ses boutons alignés à droite. Avec below, les
// boutons passent sous le texte (ligne dépliée).
func (b *socRowsBuilder) card(title, tag, sub string, highlight, below bool, btns ...socBtn) {
	h := socCardH
	if below && len(btns) > 0 {
		h += socBtnH + 10
	}
	r := hudRect{b.x, b.y, b.w, h}
	f := bodyFace(13, true)
	if below {
		bx := r.x + 12
		for i := range btns {
			bw := maxF(96, textWidth(btns[i].label, f)+28)
			btns[i].r = hudRect{bx, r.y + socCardH - 4, bw, socBtnH}
			bx += bw + 8
		}
	} else {
		bx := r.x + r.w - 10
		for i := len(btns) - 1; i >= 0; i-- {
			bw := maxF(96, textWidth(btns[i].label, f)+28)
			bx -= bw
			btns[i].r = hudRect{bx, r.y + (socCardH-socBtnH)/2, bw, socBtnH}
			bx -= 8
		}
	}
	row := socRow{kind: socRowCard, r: r, title: title, tag: tag, sub: sub, highlight: highlight, btns: btns}
	if b.nextPlayer {
		row.player, row.avatarID, row.initial = true, b.nextAvatar, b.nextName
		b.nextPlayer = false
	}
	b.rows = append(b.rows, row)
	b.y += h + socGap
}

// avatar : la prochaine carte est celle d'un joueur, avec son avatar à gauche.
func (b *socRowsBuilder) avatar(templateID, name string) {
	b.nextPlayer, b.nextAvatar, b.nextName = true, templateID, name
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func playerSub(p client.SocialPlayer) string {
	s := fmt.Sprintf("Réputation %d", p.Reputation)
	if p.GuildName != "" {
		s = p.GuildName + " · " + s
	}
	return s
}

func (g *Game) socialLayout() socLayout {
	s := &g.soc
	w := minF(840, float64(g.screenWidth)-32)
	h := minF(630, float64(g.screenHeight)-32)
	L := socLayout{win: hudRect{float64(g.screenWidth)/2 - w/2, float64(g.screenHeight)/2 - h/2, w, h}}
	x, y := L.win.x, L.win.y
	L.close = hudRect{x + w - 46, y + 11, 32, 32}
	ty, th := y+64, 36.0
	tabW := minF(170, (w-40-2*6)/3)
	for i := range socTabs {
		L.tabs = append(L.tabs, hudRect{x + 20 + float64(i)*(tabW+6), ty, tabW, th})
	}
	L.area = hudRect{x + 20, ty + th + 12, w - 40, y + h - 40 - (ty + th + 12)}
	a := L.area
	top := a.y + 12
	fieldRow := func(id int, btnLabel string, act func(), extra ...socBtn) {
		// Le bouton principal tout à droite, les autres juste avant lui.
		bw := 130.0
		main := socBtn{r: hudRect{a.x + a.w - 12 - bw, top, bw, 38}, label: btnLabel, kind: btnPrimary, act: act}
		if s.busy {
			main.kind = btnDisabled
		}
		left := main.r.x - 8
		for i := len(extra) - 1; i >= 0; i-- {
			extra[i].r = hudRect{left - extra[i].r.w, top, extra[i].r.w, 38}
			left -= extra[i].r.w + 8
		}
		L.top = append(L.top, extra...)
		L.top = append(L.top, main)
		L.field = hudRect{a.x + 12, top, left + 8 - 10 - (a.x + 12), 38}
		L.fieldID = id
		top += 38 + 12
	}

	ov := s.ov
	b := &socRowsBuilder{x: a.x + 10, w: a.w - 26}
	switch s.tab {
	case "board":
		L.subTabs = []hudRect{{a.x + 12, top, 140, 32}, {a.x + 12 + 148, top, 140, 32}}
		top += 32 + 10
	case "guild":
		if ov != nil && ov.Guild != nil {
			gd := ov.Guild
			L.header = hudRect{a.x + 12, top, a.w - 24, 70}
			bx := L.header.x + L.header.w - 10
			leave := socBtn{r: hudRect{bx - 110, L.header.y + 18, 110, socBtnH}, label: "Quitter", kind: btnDanger, key: "leave",
				act: func() { g.socialDo("/guild/leave", nil) }}
			L.top = append(L.top, leave)
			if gd.MyRole == "chef" {
				lbl := "Ouvrir à tous"
				if gd.Open {
					lbl = "Passer sur demande"
				}
				open := !gd.Open
				L.top = append(L.top, socBtn{r: hudRect{leave.r.x - 8 - 170, leave.r.y, 170, socBtnH}, label: lbl, kind: btnSecondary,
					act: func() { g.socialDo("/guild/settings", map[string]interface{}{"open": open}) }})
			}
			top += 70 + 12
			if gd.MyRole == "chef" || gd.MyRole == "officier" {
				fieldRow(socFocusSearch, "Chercher", g.socialSearch)
			}
		} else {
			openLbl := "Mode : sur demande"
			if s.guildOpen {
				openLbl = "Mode : ouverte"
			}
			toggle := socBtn{r: hudRect{0, 0, 180, 38}, label: openLbl, kind: btnSecondary, act: func() { s.guildOpen = !s.guildOpen }}
			found := func() {
				g.socialDo("/guild/create", map[string]interface{}{"name": strings.TrimSpace(s.guildName), "open": s.guildOpen})
			}
			fieldRow(socFocusGuildName, "Fonder", found, toggle)
			if ov != nil && ov.GuildTicket < 1 {
				L.top[len(L.top)-1].kind = btnDisabled
			}
		}
	default:
		fieldRow(socFocusSearch, "Chercher", g.socialSearch)
	}
	L.list = hudRect{a.x, top, a.w, a.y + a.h - 6 - top}
	b.y0 = L.list.y + 4 - *s.scrollPtr()
	b.y = b.y0

	if ov == nil && s.tab != "board" {
		L.contentH = 0
		return L
	}
	switch s.tab {
	case "friends":
		g.socialFriendRows(b)
	case "guild":
		if ov.Guild != nil {
			g.socialGuildRows(b)
		} else {
			g.socialNoGuildRows(b)
		}
	case "board":
		g.socialBoardRows(b)
	}
	L.rows = b.rows
	L.contentH = b.y - b.y0 + 8
	return L
}

func (g *Game) socialResultsRows(b *socRowsBuilder, guildInvite bool) {
	s := &g.soc
	if len(s.results) == 0 || s.resultsFor != s.tab {
		return
	}
	b.header(fmt.Sprintf("Résultats de la recherche (%d)", len(s.results)))
	for _, p := range s.results {
		id := p.ID
		var btn socBtn
		if guildInvite {
			switch {
			case s.ov.Guild != nil && p.GuildID != nil && *p.GuildID == s.ov.Guild.ID:
				btn = socBtn{label: "Dans la guilde", kind: btnDisabled}
			case p.GuildID != nil:
				btn = socBtn{label: "Déjà en guilde", kind: btnDisabled}
			default:
				btn = socBtn{label: "Inviter", kind: btnPrimary, act: func() { g.socialDo("/guild/invite", map[string]interface{}{"player_id": id}) }}
			}
		} else {
			switch p.Relation {
			case "friend":
				btn = socBtn{label: "Déjà ami", kind: btnDisabled}
			case "sent":
				btn = socBtn{label: "Invitation envoyée", kind: btnDisabled}
			case "received":
				btn = socBtn{label: "Accepter", kind: btnSuccess, act: func() { g.socialDo("/social/friends/accept", map[string]interface{}{"player_id": id}) }}
			default:
				btn = socBtn{label: "Inviter en ami", kind: btnPrimary, act: func() { g.socialDo("/social/friends/add", map[string]interface{}{"player_id": id}) }}
			}
		}
		b.avatar(p.Avatar, p.Username)
		b.card(p.Username, "", playerSub(p), false, false, btn)
	}
}

func (g *Game) socialFriendRows(b *socRowsBuilder) {
	s := &g.soc
	ov := s.ov
	g.socialResultsRows(b, false)

	if len(ov.Incoming) > 0 {
		b.header(fmt.Sprintf("Invitations reçues (%d)", len(ov.Incoming)))
		for _, p := range ov.Incoming {
			id := p.ID
			b.avatar(p.Avatar, p.Username)
			b.card(p.Username, "veut devenir ton ami", playerSub(p), true, false,
				socBtn{label: "Refuser", kind: btnSecondary, act: func() { g.socialDo("/social/friends/decline", map[string]interface{}{"player_id": id}) }},
				socBtn{label: "Accepter", kind: btnSuccess, act: func() { g.socialDo("/social/friends/accept", map[string]interface{}{"player_id": id}) }})
		}
	}

	b.header(fmt.Sprintf("Mes amis (%d / 50)", len(ov.Friends)))
	if len(ov.Friends) == 0 {
		b.text("Pas encore d'amis. Cherche un pseudo ci-dessus et envoie une invitation : quand le joueur accepte, vous devenez amis tous les deux.")
	}
	for _, p := range ov.Friends {
		id, name := p.ID, p.Username
		b.avatar(p.Avatar, p.Username)
		b.card(p.Username, "", playerSub(p), false, false,
			socBtn{label: "Écrire", kind: btnSecondary, act: func() { g.openMailUI("prive"); g.mailCompose(name, "") }},
			socBtn{label: "Retirer", kind: btnDanger, key: "rm-" + id.String(), act: func() { g.socialDo("/social/friends/remove", map[string]interface{}{"player_id": id}) }})
	}

	if len(ov.Outgoing) > 0 {
		b.header(fmt.Sprintf("Invitations envoyées (%d)", len(ov.Outgoing)))
		for _, p := range ov.Outgoing {
			id := p.ID
			b.avatar(p.Avatar, p.Username)
			b.card(p.Username, "en attente", playerSub(p), false, false,
				socBtn{label: "Annuler", kind: btnSecondary, act: func() { g.socialDo("/social/friends/cancel", map[string]interface{}{"player_id": id}) }})
		}
	}
}

func guildCardSub(c client.SocialGuildCard) string {
	mode := "Sur demande"
	if c.Open {
		mode = "Ouverte à tous"
	}
	return fmt.Sprintf("#%d · %d / %d membres · Réputation %d · %s", c.Rank, c.MemberCount, c.MaxMembers, c.Reputation, mode)
}

func (g *Game) socialNoGuildRows(b *socRowsBuilder) {
	s := &g.soc
	ov := s.ov
	if ov.GuildTicket > 0 {
		b.text("Fonder une guilde utilise ton ticket de guilde. Il te sera rendu si ta guilde est dissoute un jour. Mode « sur demande » : tu choisis qui entre. Mode « ouverte » : on rejoint sans attendre.")
	} else {
		b.text("Tu n'as plus de ticket de guilde pour en fonder une, mais tu peux rejoindre une guilde existante.")
	}

	if len(ov.GuildInvites) > 0 {
		b.header(fmt.Sprintf("Invitations reçues (%d)", len(ov.GuildInvites)))
		for _, c := range ov.GuildInvites {
			id := c.ID
			tag := ""
			if c.By != "" {
				tag = "invité par " + c.By
			}
			b.card(c.Name, tag, guildCardSub(c), true, false,
				socBtn{label: "Refuser", kind: btnSecondary, act: func() { g.socialDo("/guild/dismiss", map[string]interface{}{"guild_id": id}) }},
				socBtn{label: "Rejoindre", kind: btnSuccess, act: func() { g.socialDo("/guild/join", map[string]interface{}{"guild_id": id}) }})
		}
	}
	if len(ov.GuildRequests) > 0 {
		b.header(fmt.Sprintf("Mes demandes en attente (%d)", len(ov.GuildRequests)))
		for _, c := range ov.GuildRequests {
			id := c.ID
			b.card(c.Name, "en attente", guildCardSub(c), false, false,
				socBtn{label: "Retirer", kind: btnSecondary, act: func() { g.socialDo("/guild/dismiss", map[string]interface{}{"guild_id": id}) }})
		}
	}

	b.header("Trouver une guilde")
	if len(s.guildList) == 0 {
		b.text("Aucune guilde pour l'instant. Fonde la première !")
	}
	for _, c := range s.guildList {
		id := c.ID
		var btn socBtn
		switch {
		case c.Status == "invited":
			btn = socBtn{label: "Rejoindre", kind: btnSuccess, act: func() { g.socialDo("/guild/join", map[string]interface{}{"guild_id": id}) }}
		case c.Status == "requested":
			btn = socBtn{label: "Demande envoyée", kind: btnDisabled}
		case c.MemberCount >= c.MaxMembers:
			btn = socBtn{label: "Complète", kind: btnDisabled}
		case c.Open:
			btn = socBtn{label: "Rejoindre", kind: btnPrimary, act: func() { g.socialDo("/guild/join", map[string]interface{}{"guild_id": id}) }}
		default:
			btn = socBtn{label: "Demander à entrer", kind: btnPrimary, act: func() { g.socialDo("/guild/join", map[string]interface{}{"guild_id": id}) }}
		}
		b.card(c.Name, "", guildCardSub(c), false, false, btn)
	}
}

func (g *Game) socialGuildRows(b *socRowsBuilder) {
	s := &g.soc
	gd := s.ov.Guild
	manager := gd.MyRole == "chef" || gd.MyRole == "officier"
	if manager {
		g.socialResultsRows(b, true)
		if len(gd.Requests) > 0 {
			b.header(fmt.Sprintf("Demandes à traiter (%d)", len(gd.Requests)))
			for _, p := range gd.Requests {
				id := p.ID
				b.avatar(p.Avatar, p.Username)
				b.card(p.Username, "veut rejoindre la guilde", playerSub(p), true, false,
					socBtn{label: "Refuser", kind: btnSecondary, act: func() { g.socialDo("/guild/requests/decline", map[string]interface{}{"player_id": id}) }},
					socBtn{label: "Accepter", kind: btnSuccess, act: func() { g.socialDo("/guild/requests/accept", map[string]interface{}{"player_id": id}) }})
			}
		}
	}

	b.header(fmt.Sprintf("Équipage (%d / %d)", gd.MemberCount, gd.MaxMembers))
	me := g.player.ID
	for _, p := range gd.Members {
		id, name, role := p.ID, p.Username, p.Role
		sub := fmt.Sprintf("Réputation %d", p.Reputation)
		if !p.Since.IsZero() {
			sub += " · à bord depuis le " + p.Since.Local().Format("02/01")
		}
		if id == me {
			b.avatar(p.Avatar, p.Username)
			b.card(name+" (toi)", roleLabel(role), sub, false, false)
			continue
		}
		var actions []socBtn
		write := socBtn{label: "Écrire", kind: btnSecondary, act: func() { g.openMailUI("prive"); g.mailCompose(name, "") }}
		kick := socBtn{label: "Exclure", kind: btnDanger, key: "kick-" + id.String(), act: func() { g.socialDo("/guild/kick", map[string]interface{}{"player_id": id}) }}
		setRole := func(r string) func() {
			return func() { g.socialDo("/guild/role", map[string]interface{}{"player_id": id, "role": r}) }
		}
		switch {
		case gd.MyRole == "chef" && role == "officier":
			actions = []socBtn{write, {label: "Rendre matelot", kind: btnSecondary, act: setRole("matelot")},
				{label: "Passer la barre", kind: btnPrimary, key: "chef-" + id.String(), act: setRole("chef")}, kick}
		case gd.MyRole == "chef":
			actions = []socBtn{write, {label: "Nommer officier", kind: btnPrimary, act: setRole("officier")},
				{label: "Passer la barre", kind: btnSecondary, key: "chef-" + id.String(), act: setRole("chef")}, kick}
		case gd.MyRole == "officier" && role == "matelot":
			actions = []socBtn{write, kick}
		default:
			actions = []socBtn{write}
		}
		if len(actions) == 1 {
			b.avatar(p.Avatar, p.Username)
			b.card(name, roleLabel(role), sub, false, false, actions...)
			continue
		}
		if s.expanded == id {
			fold := socBtn{label: "Fermer", kind: btnSecondary, act: func() { s.expanded = uuid.Nil }}
			b.avatar(p.Avatar, p.Username)
			b.card(name, roleLabel(role), sub, true, true, append(actions, fold)...)
		} else {
			b.avatar(p.Avatar, p.Username)
			b.card(name, roleLabel(role), sub, false, false,
				socBtn{label: "Gérer", kind: btnSecondary, act: func() { s.expanded = id; s.confirm = "" }})
		}
	}

	g.socialHangarRows(b)

	if manager && len(gd.Invited) > 0 {
		b.header(fmt.Sprintf("Invitations envoyées (%d)", len(gd.Invited)))
		for _, p := range gd.Invited {
			id := p.ID
			b.avatar(p.Avatar, p.Username)
			b.card(p.Username, "en attente", playerSub(p), false, false,
				socBtn{label: "Annuler", kind: btnSecondary, act: func() { g.socialDo("/guild/requests/decline", map[string]interface{}{"player_id": id}) }})
		}
	}
	if !manager {
		b.text("Le chef et les officiers recrutent : demande-leur d'inviter tes amis !")
	}
}

func (g *Game) socialBoardRows(b *socRowsBuilder) {
	s := &g.soc
	myGuild := ""
	if s.ov != nil && s.ov.Guild != nil {
		myGuild = s.ov.Guild.Name
	}
	if s.boardTab == "guilds" {
		if len(s.guilds) == 0 {
			b.text("Aucune guilde classée pour l'instant.")
		}
		for _, e := range s.guilds {
			b.card(fmt.Sprintf("#%d  %s", e.Rank, e.Name), "", fmt.Sprintf("%d membres · Réputation %d", e.Members, e.Reputation), e.Name == myGuild, false)
		}
		return
	}
	if len(s.players) == 0 {
		b.text("Chargement du classement…")
	}
	for _, e := range s.players {
		b.avatar(e.Avatar, e.Name)
		b.card(fmt.Sprintf("#%d  %s", e.Rank, e.Name), "", fmt.Sprintf("Réputation %d", e.Reputation), g.player != nil && e.ID == g.player.ID, false)
	}
}

// ---------------------------------------------------------------------------
// Clics et clavier

func (g *Game) socialField() (*string, int) {
	s := &g.soc
	switch s.focus {
	case socFocusSearch:
		return &s.query, 20
	case socFocusGuildName:
		return &s.guildName, 24
	}
	return nil, 0
}

// UpdateSocialUI : clics dans le menu Social. Renvoie true si l'entrée a été utilisée.
func (g *Game) UpdateSocialUI() bool {
	if !g.ui.ShowSocialUI {
		return false
	}
	s := &g.soc
	if p, n := g.socialField(); p != nil {
		typeInto(p, n)
		if isKeyJustPressed(ebiten.KeyEnter) {
			if s.focus == socFocusSearch {
				g.socialSearch()
			} else {
				L := g.socialLayout()
				if len(L.top) > 0 && L.top[len(L.top)-1].kind != btnDisabled {
					L.top[len(L.top)-1].act()
				}
			}
		}
	}
	if isKeyJustPressed(ebiten.KeyEscape) {
		switch {
		case s.focus != socFocusNone:
			s.focus = socFocusNone
		case len(s.results) > 0:
			s.results = nil
		default:
			g.ui.ShowSocialUI = false
		}
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return true
	}
	L := g.socialLayout()
	mx, my := cursorPositionF()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		g.ui.ShowSocialUI = false
		s.focus = socFocusNone
		return true
	}
	for i, r := range L.tabs {
		if r.has(mx, my) {
			g.setSocialTab(socTabs[i].id)
			return true
		}
	}
	if L.fieldID != socFocusNone && L.field.has(mx, my) {
		s.focus = L.fieldID
		return true
	}
	s.focus = socFocusNone
	for i, r := range L.subTabs {
		if r.has(mx, my) {
			s.boardTab = []string{"players", "guilds"}[i]
			s.scrollBoard = 0
			return true
		}
	}
	if g.socialPress(L.top, mx, my) {
		return true
	}
	if L.list.has(mx, my) {
		for _, row := range L.rows {
			if g.socialPress(row.btns, mx, my) {
				return true
			}
		}
	}
	s.confirm = ""
	return true
}

// socialPress : clic sur un des boutons. Un bouton avec une clé demande une
// confirmation (second clic).
func (g *Game) socialPress(btns []socBtn, mx, my float64) bool {
	s := &g.soc
	for _, b := range btns {
		if !b.r.has(mx, my) {
			continue
		}
		if b.kind == btnDisabled || b.act == nil {
			return true
		}
		if b.key != "" && s.confirm != b.key {
			s.confirm = b.key
			return true
		}
		s.confirm = ""
		b.act()
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Affichage

func (g *Game) DrawSocialUI(screen *ebiten.Image) {
	if !g.ui.ShowSocialUI {
		return
	}
	s := &g.soc
	L := g.socialLayout()
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Social")
	drawCloseButton(screen, L.close.x+16, L.close.y+16, 16)

	ov := s.ov
	for i, t := range socTabs {
		r := L.tabs[i]
		drawTab(screen, r.x, r.y, r.w, r.h, t.label, s.tab == t.id)
		if ov != nil {
			n := 0
			switch t.id {
			case "friends":
				n = len(ov.Incoming)
			case "guild":
				n = len(ov.GuildInvites)
				if ov.Guild != nil {
					n = len(ov.Guild.Requests)
				}
			}
			drawBadge(screen, r.x+r.w-4, r.y+2, n)
		}
	}
	a := L.area
	drawInset(screen, a.x, a.y, a.w, a.h)

	// Champ de saisie.
	if L.fieldID != socFocusNone {
		f := L.field
		val, ph, label := &s.query, "Pseudo d'un joueur", "Chercher un joueur"
		if L.fieldID == socFocusGuildName {
			val, ph, label = &s.guildName, "Nom de ta future guilde", "Nom de la guilde"
		} else if s.tab == "guild" {
			ph = "Pseudo du joueur à inviter"
		}
		focused := s.focus == L.fieldID
		registerTextField(textField{id: "social-field", x: f.x, y: f.y, w: f.w, h: f.h, value: val, focused: focused, label: label})
		drawInputField(screen, f.x, f.y, f.w, f.h, *val, ph, focused)
	}

	// Carte « ma guilde ».
	if ov != nil && ov.Guild != nil && s.tab == "guild" {
		gd := ov.Guild
		h := L.header
		drawCard(screen, h.x, h.y, h.w, h.h, true)
		drawText(screen, gd.Name, titleFace(24), h.x+14, h.y+8, themeGold, alignLeft)
		mode := "sur demande"
		if gd.Open {
			mode = "ouverte à tous"
		}
		rank := "pas encore classée"
		if gd.Rank > 0 {
			rank = fmt.Sprintf("rang #%d", gd.Rank)
		}
		line := fmt.Sprintf("Tu es %s · %d / %d membres · Réputation %d · %s · %s",
			strings.ToLower(roleLabel(gd.MyRole)), gd.MemberCount, gd.MaxMembers, gd.Reputation, rank, mode)
		maxW := h.w - 28
		if len(L.top) > 0 {
			maxW = L.top[len(L.top)-1].r.x - h.x - 24
		}
		f := bodyFace(13, false)
		drawText(screen, ellipsize(line, f, maxW), f, h.x+14, h.y+44, themeText, alignLeft)
	}

	for i, r := range L.subTabs {
		lbl := []string{"Joueurs", "Guildes"}[i]
		drawTab(screen, r.x, r.y, r.w, r.h, lbl, s.boardTab == []string{"players", "guilds"}[i])
	}
	for _, b := range L.top {
		g.drawSocialBtn(screen, b)
	}

	// Liste.
	list := L.list
	if ov == nil && s.tab != "board" {
		msg := "Ouverture du menu Social…"
		if s.err != "" {
			msg = s.err
		}
		drawText(screen, msg, bodyFace(15, false), a.x+a.w/2, list.y+30, themeMuted, alignCenter)
	} else {
		view := clipTo(screen, list.x, list.y, list.w, list.h)
		for _, row := range L.rows {
			if row.r.y+row.r.h < list.y || row.r.y > list.y+list.h {
				continue
			}
			g.drawSocialRow(view, row)
		}
		scrollRegion(screen, s.scrollPtr(), list.x, list.y, list.w, list.h, L.contentH)
	}

	// Pied : erreur, info ou aide.
	foot, clr, bold := "", color.Color(themeMuted), false
	switch {
	case s.err != "":
		foot, clr, bold = s.err, themeOrange, true
	case s.busy:
		foot = "Envoi au serveur…"
	case s.confirm != "":
		foot, clr, bold = "Touche encore le bouton pour confirmer.", themeOrange, true
	case s.info != "":
		foot, clr = s.info, themeGreen
	case s.tab == "friends":
		foot = "Tes amis et ta guilde sont tes alliés."
	case s.tab == "guild" && ov != nil && ov.Guild == nil:
		foot = "Une guilde compte 15 membres au plus."
	case s.tab == "guild":
		foot = "On n'attaque pas un membre de sa guilde."
	}
	f := bodyFace(13, bold)
	drawText(screen, ellipsize(foot, f, L.area.w), f, L.win.x+L.win.w/2, L.win.y+L.win.h-30, clr, alignCenter)
}

func (g *Game) drawSocialBtn(screen *ebiten.Image, b socBtn) {
	label, kind := b.label, b.kind
	if b.key != "" && g.soc.confirm == b.key {
		label, kind = "Confirmer ?", btnDanger
	}
	if g.soc.busy && kind != btnDisabled && b.act != nil {
		kind = btnDisabled
	}
	drawButton(screen, b.r.x, b.r.y, b.r.w, b.r.h, label, kind)
}

func (g *Game) drawSocialRow(screen *ebiten.Image, row socRow) {
	r := row.r
	switch row.kind {
	case socRowHeader:
		drawText(screen, row.title, bodyFace(15, true), r.x+4, r.y+4, themeGold, alignLeft)
		return
	case socRowText:
		drawText(screen, row.title, bodyFace(14, false), r.x+8, r.y+2, themeMuted, alignLeft)
		return
	}
	drawCard(screen, r.x, r.y, r.w, r.h, row.highlight)
	tx := r.x + 12
	if row.player {
		drawAvatar(screen, row.avatarID, row.initial, r.x+12+21, r.y+socCardH/2, 21, themeGold)
		tx += 50
	}
	textW := r.x + r.w - 12 - tx
	if len(row.btns) > 0 && row.btns[0].r.y < r.y+socCardH-6 {
		textW = row.btns[0].r.x - tx - 8
	}
	fT := bodyFace(15, true)
	title := ellipsize(row.title, fT, textW)
	drawText(screen, title, fT, tx, r.y+8, themeText, alignLeft)
	if row.tag != "" {
		tw := textWidth(title, fT)
		fTag := bodyFace(12, true)
		if rest := textW - tw - 14; rest > 40 {
			drawText(screen, ellipsize(row.tag, fTag, rest), fTag, tx+tw+10, r.y+11, themeGold, alignLeft)
		}
	}
	fS := bodyFace(13, false)
	drawText(screen, ellipsize(row.sub, fS, textW), fS, tx, r.y+32, themeMuted, alignLeft)
	for _, b := range row.btns {
		g.drawSocialBtn(screen, b)
	}
}
