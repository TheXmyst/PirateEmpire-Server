package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/mail"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

func setupMailDB(t *testing.T) (*domain.Player, *domain.Player) {
	t.Helper()
	p, _ := setupQuestDB(t)
	db := repository.GetDB()
	if err := db.AutoMigrate(&domain.Mail{}); err != nil {
		t.Fatal(err)
	}
	other := &domain.Player{ID: uuid.New(), Username: "Barbe_Noire"}
	if err := db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	mailRateLimiter.Lock()
	mailRateLimiter.last = map[uuid.UUID]time.Time{}
	mailRateLimiter.Unlock()
	return p, other
}

func mailCall(t *testing.T, h echo.HandlerFunc, p *domain.Player, target, body string, params ...string) (int, map[string]interface{}) {
	t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	if len(params) == 2 {
		c.SetParamNames(params[0])
		c.SetParamValues(params[1])
	}
	c.Set(auth.AuthContextKey, p)
	if err := h(c); err != nil {
		t.Fatal(err)
	}
	var out map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestSendPrivateMailFlow(t *testing.T) {
	kevin, bn := setupMailDB(t)

	if code, _ := mailCall(t, SendMail, kevin, "/", `{"to":"kevin","body":"coucou"}`); code != 400 {
		t.Fatalf("message à soi-même accepté : %d", code)
	}
	if code, _ := mailCall(t, SendMail, kevin, "/", `{"to":"personne","body":"coucou"}`); code != 404 {
		t.Fatalf("destinataire inconnu : %d", code)
	}
	if code, _ := mailCall(t, SendMail, kevin, "/", `{"to":"barbe_noire","body":"`+strings.Repeat("é", 501)+`"}`); code != 400 {
		t.Fatalf("message trop long accepté : %d", code)
	}
	// Pseudo sans tenir compte des majuscules.
	code, out := mailCall(t, SendMail, kevin, "/", `{"to":"barbe_noire","subject":"Alliance ?","body":"On s'allie ?"}`)
	if code != 200 || out["to"] != "Barbe_Noire" {
		t.Fatalf("envoi : %d %v", code, out)
	}
	if code, _ := mailCall(t, SendMail, kevin, "/", `{"to":"Barbe_Noire","body":"encore"}`); code != 429 {
		t.Fatalf("anti-spam absent : %d", code)
	}

	// Le destinataire a 1 non lu dans Privés.
	_, unread := mailCall(t, GetMailUnread, bn, "/", "")
	if unread["prive"] != 1.0 || unread["total"] != 1.0 {
		t.Fatalf("non lus : %v", unread)
	}
	// L'expéditeur garde une copie déjà lue.
	_, mine := mailCall(t, GetMailUnread, kevin, "/", "")
	if mine["total"] != 0.0 {
		t.Fatalf("la copie envoyée compte comme non lue : %v", mine)
	}
	_, list := mailCall(t, GetMail, kevin, "/?category=prive", "")
	msgs := list["messages"].([]interface{})
	if len(msgs) != 1 || msgs[0].(map[string]interface{})["kind"] != "sent" {
		t.Fatalf("copie envoyée : %v", msgs)
	}

	// Ouvrir le message le marque comme lu.
	_, list = mailCall(t, GetMail, bn, "/", "")
	id := list["messages"].([]interface{})[0].(map[string]interface{})["id"].(string)
	code, detail := mailCall(t, GetMailMessage, bn, "/", "", "id", id)
	if code != 200 || detail["message"].(map[string]interface{})["body"] != "On s'allie ?" {
		t.Fatalf("détail : %d %v", code, detail)
	}
	_, unread = mailCall(t, GetMailUnread, bn, "/", "")
	if unread["total"] != 0.0 {
		t.Fatalf("toujours non lu après ouverture : %v", unread)
	}
	// Personne d'autre ne peut le lire ni le supprimer.
	if code, _ := mailCall(t, GetMailMessage, kevin, "/", "", "id", id); code != 404 {
		t.Fatalf("message d'un autre lisible : %d", code)
	}
	mailCall(t, DeleteMail, kevin, "/", `{"ids":["`+id+`"]}`)
	_, list = mailCall(t, GetMail, bn, "/", "")
	if len(list["messages"].([]interface{})) != 1 {
		t.Fatalf("message d'un autre supprimé")
	}
	mailCall(t, DeleteMail, bn, "/", `{"ids":["`+id+`"]}`)
	_, list = mailCall(t, GetMail, bn, "/", "")
	if len(list["messages"].([]interface{})) != 0 {
		t.Fatalf("suppression ratée")
	}
}

func TestCombatMailAndReadAll(t *testing.T) {
	kevin, _ := setupMailDB(t)
	db := repository.GetDB()
	rep := &dto.FleetCombatReportDTO{
		At: time.Now().UTC(), Kind: "pvp", Side: "defense", Enemy: "Barbe_Noire",
		Result: &dto.CombatResultDTO{Winner: "fleet_b", ShipsDestroyedA: []string{}},
		Loot:   map[string]float64{"gold": 120, "wood": 300},
	}
	if err := mail.CombatReport(db, kevin.ID, rep); err != nil {
		t.Fatal(err)
	}
	_, list := mailCall(t, GetMail, kevin, "/?category=combat", "")
	m := list["messages"].([]interface{})[0].(map[string]interface{})
	if m["kind"] != "pvp_defense" || !strings.Contains(m["subject"].(string), "pillée par Barbe_Noire") ||
		!strings.Contains(m["body"].(string), "300 bois") {
		t.Fatalf("rapport de défense : %v", m)
	}
	if _, ok := m["report"]; ok {
		t.Errorf("la liste ne doit pas contenir le rapport complet")
	}
	_, detail := mailCall(t, GetMailMessage, kevin, "/", "", "id", m["id"].(string))
	if r, ok := detail["report"].(map[string]interface{}); !ok || r["side"] != "defense" {
		t.Fatalf("rapport complet absent : %v", detail)
	}

	_ = mail.System(db, kevin.ID, "x", "a", "b")
	_ = mail.System(db, kevin.ID, "y", "c", "d")
	_, out := mailCall(t, MarkMailRead, kevin, "/", `{"category":"annonce"}`)
	if out["annonce"] != 0.0 {
		t.Fatalf("tout lire : %v", out)
	}
}

func TestMailPruneKeepsNewest(t *testing.T) {
	kevin, _ := setupMailDB(t)
	db := repository.GetDB()
	// Un vieux message (31 jours) disparaît au prochain envoi.
	_ = mail.Send(db, &domain.Mail{PlayerID: kevin.ID, Category: mail.CatAnnonce, Subject: "vieux",
		CreatedAt: time.Now().UTC().Add(-31 * 24 * time.Hour)})
	base := time.Now().UTC().Add(-time.Hour)
	for i := 0; i < mail.MaxPerPlayer+5; i++ {
		_ = mail.Send(db, &domain.Mail{PlayerID: kevin.ID, Category: mail.CatAnnonce, Subject: "m",
			CreatedAt: base.Add(time.Duration(i) * time.Second)})
	}
	var n int64
	db.Model(&domain.Mail{}).Where("player_id = ?", kevin.ID).Count(&n)
	if n != mail.MaxPerPlayer {
		t.Fatalf("%d messages gardés, attendu %d", n, mail.MaxPerPlayer)
	}
	var old int64
	db.Model(&domain.Mail{}).Where("subject = ?", "vieux").Count(&old)
	if old != 0 {
		t.Fatalf("le vieux message est resté")
	}
}

func TestProtectionEndMailOnce(t *testing.T) {
	kevin, _ := setupMailDB(t)
	db := repository.GetDB()
	kevin.CreatedAt = time.Now().Add(-80 * time.Hour) // protection finie depuis 8 h
	mailCall(t, GetMailUnread, kevin, "/", "")
	_, out := mailCall(t, GetMailUnread, kevin, "/", "")
	if out["annonce"] != 1.0 {
		t.Fatalf("fin de protection : %v", out)
	}
	// Un vieux compte ne reçoit rien.
	_, old := setupMailDB(t)
	db = repository.GetDB()
	old.CreatedAt = time.Now().Add(-30 * 24 * time.Hour)
	_, out = mailCall(t, GetMailUnread, old, "/", "")
	if out["total"] != 0.0 {
		t.Fatalf("vieux compte prévenu : %v", out)
	}
	_ = db
}

func TestAdminAnnounce(t *testing.T) {
	kevin, bn := setupMailDB(t)
	if code, _ := mailCall(t, AdminAnnounce, kevin, "/", `{"subject":"Maj","body":"Nouveautés"}`); code != 403 {
		t.Fatalf("annonce par un non-admin : %d", code)
	}
	kevin.IsAdmin = true
	code, out := mailCall(t, AdminAnnounce, kevin, "/", `{"subject":"Maj","body":"Nouveautés"}`)
	if code != 200 || out["sent"] != 2.0 {
		t.Fatalf("annonce à tous : %d %v", code, out)
	}
	code, out = mailCall(t, AdminAnnounce, kevin, "/", `{"to":"barbe_noire","subject":"Coucou","body":"Rien que pour toi"}`)
	if code != 200 || out["sent"] != 1.0 {
		t.Fatalf("annonce à un joueur : %d %v", code, out)
	}
	_, unread := mailCall(t, GetMailUnread, bn, "/", "")
	if unread["annonce"] != 2.0 {
		t.Fatalf("annonces reçues : %v", unread)
	}
}
