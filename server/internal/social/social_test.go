package social

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setup(t *testing.T, names ...string) (*gorm.DB, []uuid.UUID) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.Player{}, &domain.Friend{}, &domain.FriendRequest{}, &domain.Guild{},
		&domain.GuildMember{}, &domain.GuildInvite{}, &domain.Mail{}, &domain.Ship{}); err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, len(names))
	for i, n := range names {
		ids[i] = uuid.New()
		if err := db.Create(&domain.Player{ID: ids[i], Username: n, GuildTicket: 1, Reputation: 10 * (i + 1)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db, ids
}

func status(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 200
	}
	e, ok := AsError(err)
	if !ok {
		t.Fatalf("erreur base : %v", err)
	}
	return e.Status
}

func mails(db *gorm.DB, id uuid.UUID, kind string) int64 {
	var n int64
	db.Model(&domain.Mail{}).Where("player_id = ? AND kind = ?", id, kind).Count(&n)
	return n
}

func TestFriendInviteFlow(t *testing.T) {
	db, ids := setup(t, "kevin", "barbe", "anne")
	k, b, a := ids[0], ids[1], ids[2]

	if s := status(t, func() error { _, err := InviteFriend(db, k, k); return err }()); s != 400 {
		t.Fatalf("s'inviter soi-même : %d", s)
	}
	if acc, err := InviteFriend(db, k, b); err != nil || acc {
		t.Fatalf("invitation : %v %v", acc, err)
	}
	if AreFriends(db, k, b) || AreFriends(db, b, k) {
		t.Fatal("amis avant acceptation")
	}
	if mails(db, b, "friend_invite") != 1 {
		t.Fatal("pas de message d'invitation")
	}
	if s := status(t, func() error { _, err := InviteFriend(db, k, b); return err }()); s != 409 {
		t.Fatalf("double invitation : %d", s)
	}
	rel := Relations(db, k, []uuid.UUID{b, a})
	if rel[b] != RelSent || rel[a] != RelNone {
		t.Fatalf("relations : %v", rel)
	}
	if Relations(db, b, []uuid.UUID{k})[k] != RelReceived {
		t.Fatal("relation reçue")
	}
	ov, _ := GetOverview(db, b)
	if len(ov.Incoming) != 1 || ov.Pending != 1 {
		t.Fatalf("aperçu de barbe : %+v", ov)
	}

	if err := AcceptFriend(db, b, k); err != nil {
		t.Fatal(err)
	}
	if !AreFriends(db, k, b) || !AreFriends(db, b, k) {
		t.Fatal("amitié pas mutuelle")
	}
	if mails(db, k, "friend_accept") != 1 {
		t.Fatal("pas de message d'acceptation")
	}
	ov, _ = GetOverview(db, k)
	if len(ov.Friends) != 1 || len(ov.Outgoing) != 0 {
		t.Fatalf("aperçu de kevin : %+v", ov)
	}

	// Retirer : des deux côtés.
	if err := RemoveFriend(db, b, k); err != nil {
		t.Fatal(err)
	}
	if AreFriends(db, k, b) || AreFriends(db, b, k) {
		t.Fatal("amitié encore là")
	}

	// Invitations croisées : la seconde accepte directement.
	if _, err := InviteFriend(db, a, k); err != nil {
		t.Fatal(err)
	}
	if acc, err := InviteFriend(db, k, a); err != nil || !acc {
		t.Fatalf("invitation croisée : %v %v", acc, err)
	}
	if !AreFriends(db, a, k) {
		t.Fatal("invitation croisée sans amitié")
	}
}

func TestFriendDeclineCooldownAndCancel(t *testing.T) {
	db, ids := setup(t, "kevin", "barbe")
	k, b := ids[0], ids[1]
	if _, err := InviteFriend(db, k, b); err != nil {
		t.Fatal(err)
	}
	if err := DeclineFriend(db, b, k); err != nil {
		t.Fatal(err)
	}
	if s := status(t, func() error { _, err := InviteFriend(db, k, b); return err }()); s != 409 {
		t.Fatalf("relance juste après un refus : %d", s)
	}
	// Après 24 h, on peut relancer.
	db.Model(&domain.FriendRequest{}).Where("from_id = ?", k).Update("declined_at", time.Now().Add(-25*time.Hour))
	if _, err := InviteFriend(db, k, b); err != nil {
		t.Fatalf("relance après 24 h : %v", err)
	}
	if err := CancelFriendInvite(db, k, b); err != nil {
		t.Fatal(err)
	}
	if s := status(t, AcceptFriend(db, b, k)); s != 404 {
		t.Fatalf("accepter une invitation retirée : %d", s)
	}
}

func TestGuildRecruitment(t *testing.T) {
	db, ids := setup(t, "kevin", "barbe", "anne", "jack")
	k, b, a, j := ids[0], ids[1], ids[2], ids[3]

	g, err := CreateGuild(db, k, "  Les   Frères ", false)
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != "Les Frères" {
		t.Fatalf("nom : %q", g.Name)
	}
	if _, err := CreateGuild(db, b, "les frères", false); status(t, err) != 409 {
		t.Fatal("nom en double (casse) accepté")
	}

	// Invitation par le chef, acceptée par Barbe.
	if joined, err := Invite(db, k, b); err != nil || joined {
		t.Fatalf("invitation : %v %v", joined, err)
	}
	if mails(db, b, "guild_invite") != 1 {
		t.Fatal("pas de message d'invitation de guilde")
	}
	ov, _ := GetOverview(db, b)
	if len(ov.GuildInvites) != 1 || ov.GuildInvites[0].By != "kevin" {
		t.Fatalf("invitations de barbe : %+v", ov.GuildInvites)
	}
	// Un matelot ne peut pas inviter.
	if joined, err := Join(db, b, g.ID); err != nil || !joined {
		t.Fatalf("barbe rejoint : %v %v", joined, err)
	}
	if !SameGuild(db, k, b) || !AreAllies(db, k, b) {
		t.Fatal("barbe pas dans la guilde")
	}
	if _, err := Invite(db, b, a); status(t, err) != 403 {
		t.Fatal("un matelot a pu inviter")
	}

	// Demande d'Anne, acceptée par Barbe une fois officier.
	if joined, err := Join(db, a, g.ID); err != nil || joined {
		t.Fatalf("demande : %v %v", joined, err)
	}
	if mails(db, k, "guild_request") != 1 {
		t.Fatal("le chef n'a pas été prévenu")
	}
	if err := SetRole(db, k, b, RoleOfficier); err != nil {
		t.Fatal(err)
	}
	gv, _ := GetGuildView(db, &domain.Player{ID: b, GuildID: &g.ID})
	if gv.MyRole != RoleOfficier || len(gv.Requests) != 1 {
		t.Fatalf("vue officier : %+v", gv)
	}
	if err := AcceptRequest(db, b, a); err != nil {
		t.Fatal(err)
	}
	if mails(db, a, "guild_accept") != 1 {
		t.Fatal("anne pas prévenue")
	}
	// Un officier ne peut pas exclure un officier, mais un matelot si.
	if err := SetRole(db, k, a, RoleOfficier); err != nil {
		t.Fatal(err)
	}
	if status(t, Kick(db, b, a)) != 403 {
		t.Fatal("officier a exclu un officier")
	}
	if err := SetRole(db, k, a, RoleMatelot); err != nil {
		t.Fatal(err)
	}
	if err := Kick(db, b, a); err != nil {
		t.Fatal(err)
	}
	if SameGuild(db, a, k) {
		t.Fatal("anne toujours dans la guilde")
	}

	// Guilde ouverte : Jack entre directement.
	if err := SetOpen(db, b, true); status(t, err) != 403 {
		t.Fatal("un officier a changé le réglage")
	}
	if err := SetOpen(db, k, true); err != nil {
		t.Fatal(err)
	}
	if joined, err := Join(db, j, g.ID); err != nil || !joined {
		t.Fatalf("guilde ouverte : %v %v", joined, err)
	}

	// Classement : réputation = somme des membres.
	st, _ := Standings(db)
	if len(st) != 1 || st[0].Members != 3 || st[0].Reputation != 10+20+40 || st[0].Rank != 1 {
		t.Fatalf("classement : %+v", st)
	}
}

func TestGuildFullAndInviteAcceptsRequest(t *testing.T) {
	names := []string{"chef"}
	for i := 0; i < GuildMaxMembers+1; i++ {
		names = append(names, "m"+string(rune('a'+i)))
	}
	db, ids := setup(t, names...)
	g, err := CreateGuild(db, ids[0], "Pleine", true)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < GuildMaxMembers; i++ {
		if _, err := Join(db, ids[i], g.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Join(db, ids[GuildMaxMembers], g.ID); status(t, err) != 409 {
		t.Fatal("16e membre accepté")
	}

	// Inviter quelqu'un qui avait demandé = il entre.
	db2, ids2 := setup(t, "chef", "pirate")
	g2, _ := CreateGuild(db2, ids2[0], "Sur demande", false)
	if _, err := Join(db2, ids2[1], g2.ID); err != nil {
		t.Fatal(err)
	}
	if joined, err := Invite(db2, ids2[0], ids2[1]); err != nil || !joined {
		t.Fatalf("invitation après demande : %v %v", joined, err)
	}
}

func TestGuildSuccessionAndDissolution(t *testing.T) {
	db, ids := setup(t, "kevin", "barbe", "anne")
	k, b, a := ids[0], ids[1], ids[2]
	g, _ := CreateGuild(db, k, "Staffy", true)
	if _, err := Join(db, b, g.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if _, err := Join(db, a, g.ID); err != nil {
		t.Fatal(err)
	}
	// Anne est officier : c'est elle qui hérite, même si Barbe est plus ancien.
	if err := SetRole(db, k, a, RoleOfficier); err != nil {
		t.Fatal(err)
	}
	if dissolved, err := Leave(db, k); err != nil || dissolved {
		t.Fatalf("départ du chef : %v %v", dissolved, err)
	}
	var got domain.Guild
	db.First(&got, "id = ?", g.ID)
	if got.OwnerID != a {
		t.Fatal("l'officier n'a pas hérité")
	}
	if mails(db, a, "guild_role") == 0 {
		t.Fatal("héritière pas prévenue")
	}
	// Passer la barre.
	if err := SetRole(db, a, b, RoleChef); err != nil {
		t.Fatal(err)
	}
	db.First(&got, "id = ?", g.ID)
	if got.OwnerID != b {
		t.Fatal("barre pas passée")
	}

	var p domain.Player
	db.First(&p, "id = ?", k)
	if p.GuildTicket != 0 {
		t.Fatal("ticket rendu trop tôt")
	}
	if _, err := Leave(db, a); err != nil {
		t.Fatal(err)
	}
	if dissolved, err := Leave(db, b); err != nil || !dissolved {
		t.Fatalf("dernier départ : %v %v", dissolved, err)
	}
	db.First(&p, "id = ?", k)
	if p.GuildTicket != 1 {
		t.Fatal("ticket pas rendu au fondateur")
	}
	// Le nom est libre.
	if _, err := CreateGuild(db, a, "Staffy", false); err != nil {
		t.Fatalf("nom pas libéré : %v", err)
	}
}

func TestMigrateLegacy(t *testing.T) {
	db, ids := setup(t, "kevin", "psyko", "vieux")
	k, p, v := ids[0], ids[1], ids[2]
	// Ancien système : Kevin a ajouté Psyko sans réciprocité.
	db.Create(&domain.Friend{ID: uuid.New(), PlayerID: k, FriendID: p, CreatedAt: time.Now()})
	// Une guilde vide (le chef est parti) et une guilde normale.
	empty := domain.Guild{ID: uuid.New(), Name: "Orpheline", OwnerID: v, CreatedAt: time.Now()}
	db.Create(&empty)
	db.Model(&domain.Player{}).Where("id = ?", v).Update("guild_ticket", 0)
	ok := domain.Guild{ID: uuid.New(), Name: "Staffy", OwnerID: k, CreatedAt: time.Now()}
	db.Create(&ok)
	db.Create(&domain.GuildMember{GuildID: ok.ID, PlayerID: k, JoinedAt: time.Now()})
	db.Model(&domain.Player{}).Where("id = ?", k).Update("guild_id", ok.ID)

	conv, diss, err := MigrateLegacy(db)
	if err != nil || conv != 1 || diss != 1 {
		t.Fatalf("migration : %d %d %v", conv, diss, err)
	}
	if AreFriends(db, k, p) {
		t.Fatal("l'amitié à sens unique est restée")
	}
	if Relations(db, p, []uuid.UUID{k})[k] != RelReceived {
		t.Fatal("pas d'invitation pour Psyko")
	}
	var pl domain.Player
	db.First(&pl, "id = ?", v)
	if pl.GuildTicket != 1 {
		t.Fatal("ticket pas rendu pour la guilde orpheline")
	}
	var g domain.Guild
	db.First(&g, "id = ?", ok.ID)
	if g.FounderID == nil || *g.FounderID != k {
		t.Fatal("fondateur pas renseigné")
	}
	// Une seconde fois : rien à faire.
	if conv, diss, err := MigrateLegacy(db); err != nil || conv != 0 || diss != 0 {
		t.Fatalf("migration rejouée : %d %d %v", conv, diss, err)
	}
}
