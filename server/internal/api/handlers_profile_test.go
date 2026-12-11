package api

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/profile"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
)

func setupProfileDB(t *testing.T) (*domain.Player, *domain.Island) {
	t.Helper()
	p, island := setupShopDB(t)
	if err := repository.DB.AutoMigrate(&domain.ChatMessage{}); err != nil {
		t.Fatal(err)
	}
	return p, island
}

func TestChangeUsernameOnce(t *testing.T) {
	p, _ := setupProfileDB(t)
	db := repository.DB
	other := &domain.Player{ID: uuid.New(), Username: "Barbe"}
	db.Create(other)
	db.Create(&domain.ChatMessage{ID: uuid.New(), PlayerID: p.ID, Author: p.Username, Text: "salut"})
	db.Create(&domain.Mail{ID: uuid.New(), PlayerID: other.ID, FromID: &p.ID, FromName: p.Username})
	db.Create(&domain.EventAttempt{ID: uuid.New(), PlayerID: p.ID, PlayerName: p.Username})

	// Refus : invalide, pris (casse ignorée), identique.
	for _, body := range []string{`{"username":"ab"}`, `{"username":"a b c"}`, `{"username":"barbe"}`,
		`{"username":"` + p.Username + `"}`} {
		if code, _ := questCall(t, ChangeUsername, p, body); code == 200 {
			t.Errorf("%s : accepté, attendu un refus", body)
		}
	}

	if code, out := questCall(t, ChangeUsername, p, `{"username":"  Capitaine_K "}`); code != 200 {
		t.Fatalf("changement : %d %v", code, out)
	}
	got := reloadPlayer(t, p.ID)
	if got.Username != "Capitaine_K" || !got.UsernameChanged {
		t.Fatalf("après changement : %q changed=%v", got.Username, got.UsernameChanged)
	}
	var msg domain.ChatMessage
	db.First(&msg, "player_id = ?", p.ID)
	var mail domain.Mail
	db.First(&mail, "from_id = ?", p.ID)
	var att domain.EventAttempt
	db.First(&att, "player_id = ?", p.ID)
	if msg.Author != "Capitaine_K" || mail.FromName != "Capitaine_K" || att.PlayerName != "Capitaine_K" {
		t.Errorf("noms recopiés : chat %q, courrier %q, boss %q", msg.Author, mail.FromName, att.PlayerName)
	}

	// Une 2e fois : refusé (définitif).
	if code, _ := questCall(t, ChangeUsername, p, `{"username":"Autre"}`); code != 409 {
		t.Errorf("2e changement : code %d, attendu 409", code)
	}
	if reloadPlayer(t, p.ID).Username != "Capitaine_K" {
		t.Errorf("le 2e changement a modifié le pseudo")
	}
}

func TestRenameIslandMonthly(t *testing.T) {
	p, island := setupProfileDB(t)
	now := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	old := profileNow
	profileNow = func() time.Time { return now }
	t.Cleanup(func() { profileNow = old })

	for _, body := range []string{`{"name":"ab"}`, `{"name":"Une île au nom beaucoup trop long"}`, `{"name":"<script>"}`} {
		if code, _ := questCall(t, RenameIsland, p, body); code == 200 {
			t.Errorf("%s : accepté, attendu un refus", body)
		}
	}
	if code, out := questCall(t, RenameIsland, p, `{"name":"  L'Île   aux Crânes "}`); code != 200 {
		t.Fatalf("renommer : %d %v", code, out)
	}
	var isl domain.Island
	repository.DB.First(&isl, "id = ?", island.ID)
	if isl.Name != "L'Île aux Crânes" {
		t.Errorf("nom : %q", isl.Name)
	}

	// 29 jours plus tard : refusé ; 30 jours : accepté.
	now = now.Add(29 * 24 * time.Hour)
	if code, out := questCall(t, RenameIsland, p, `{"name":"Tortuga"}`); code != 409 {
		t.Errorf("avant 30 j : code %d %v, attendu 409", code, out)
	}
	now = now.Add(24 * time.Hour)
	if code, out := questCall(t, RenameIsland, p, `{"name":"Tortuga"}`); code != 200 {
		t.Errorf("après 30 j : code %d %v", code, out)
	}
}

func TestSetAvatarOwnedOnly(t *testing.T) {
	p, _ := setupProfileDB(t)
	db := repository.DB
	t0 := time.Now().Add(-time.Hour)
	db.Create(&domain.Captain{ID: uuid.New(), PlayerID: p.ID, TemplateID: "accountant", CreatedAt: t0})
	db.Create(&domain.Captain{ID: uuid.New(), PlayerID: p.ID, TemplateID: "black_gale", CreatedAt: t0.Add(time.Minute)})

	// Sans choix : le premier capitaine obtenu.
	if a := profile.AvatarsFor(db, []uuid.UUID{p.ID})[p.ID]; a != "accountant" {
		t.Errorf("avatar par défaut : %q", a)
	}
	if code, _ := questCall(t, SetAvatar, p, `{"template_id":"red_isabella"}`); code != 403 {
		t.Errorf("capitaine non débloqué : code %d, attendu 403", code)
	}
	if code, out := questCall(t, SetAvatar, p, `{"template_id":"black_gale"}`); code != 200 {
		t.Fatalf("choisir : %d %v", code, out)
	}
	if a := profile.AvatarsFor(db, []uuid.UUID{p.ID})[p.ID]; a != "black_gale" {
		t.Errorf("avatar choisi : %q", a)
	}
	// Sans capitaine : pas d'avatar (initiale).
	lone := &domain.Player{ID: uuid.New(), Username: "Mousse"}
	db.Create(lone)
	if a, ok := profile.AvatarsFor(db, []uuid.UUID{lone.ID})[lone.ID]; ok {
		t.Errorf("joueur sans capitaine : %q", a)
	}
}

func TestGetProfileAvatars(t *testing.T) {
	p, _ := setupProfileDB(t)
	repository.DB.Create(&domain.Captain{ID: uuid.New(), PlayerID: p.ID, TemplateID: "sailor_john"})
	code, out := questCall(t, GetProfile, p, "")
	if code != 200 {
		t.Fatalf("profil : %d %v", code, out)
	}
	avs, _ := out["avatars"].([]interface{})
	if len(avs) != 40 {
		t.Fatalf("avatars : %d, attendu 40", len(avs))
	}
	first := avs[0].(map[string]interface{})
	if first["template_id"] != "sailor_john" || first["unlocked"] != true {
		t.Errorf("le capitaine débloqué doit venir en premier : %v", first)
	}
	if out["avatar"] != "sailor_john" {
		t.Errorf("avatar : %v", out["avatar"])
	}
}
