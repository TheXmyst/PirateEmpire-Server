package push

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/activity"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fakeSender struct {
	mu   sync.Mutex
	sent []Notification
	to   []string
	gone map[string]bool
}

func (f *fakeSender) send(_ context.Context, token string, n Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gone[token] {
		return errTokenGone
	}
	f.sent = append(f.sent, n)
	f.to = append(f.to, token)
	return nil
}

func setup(t *testing.T) (*gorm.DB, *fakeSender) {
	t.Helper()
	d, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", uuid.NewString())),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.AutoMigrate(&domain.Player{}, &domain.PushDevice{}, &domain.PushSettings{}); err != nil {
		t.Fatal(err)
	}
	f := &fakeSender{gone: map[string]bool{}}
	mu.Lock()
	db, out, client = d, f, &ClientConfig{}
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		db, out, client, queue = nil, nil, nil, nil
		nowFunc = time.Now
		mu.Unlock()
	})
	return d, f
}

func addPlayer(t *testing.T, d *gorm.DB, tokens ...string) uuid.UUID {
	id := uuid.New()
	if err := d.Create(&domain.Player{ID: id, Username: "p" + id.String()[:6]}).Error; err != nil {
		t.Fatal(err)
	}
	for _, tok := range tokens {
		d.Create(&domain.PushDevice{Token: tok, PlayerID: id, Platform: "android", UpdatedAt: time.Now()})
	}
	return id
}

// paris : une heure donnée à Paris (décembre = UTC+1).
func paris(h int) time.Time {
	return time.Date(2026, 12, 12, h-1, 30, 0, 0, time.UTC)
}

func TestDeliverRespectsSettingsAndOnline(t *testing.T) {
	d, f := setup(t)
	nowFunc = func() time.Time { return paris(15) }
	id := addPlayer(t, d, "tokA", "tokB")

	deliver(Notification{PlayerID: id, Family: FamilyBuilds, Title: "x"})
	if len(f.sent) != 2 {
		t.Fatalf("2 téléphones attendus, %d envois", len(f.sent))
	}

	st := domain.DefaultPushSettings(id)
	st.Builds = false
	d.Save(&st)
	deliver(Notification{PlayerID: id, Family: FamilyBuilds, Title: "x"})
	if len(f.sent) != 2 {
		t.Fatal("famille coupée : rien ne doit partir")
	}

	// En jeu : rien.
	activity.Touch(id)
	nowFunc = time.Now
	deliver(Notification{PlayerID: id, Family: FamilyFleets, Title: "x"})
	if len(f.sent) != 2 {
		t.Fatal("joueur en jeu : rien ne doit partir")
	}
}

func TestQuietNightKeepsPvP(t *testing.T) {
	d, f := setup(t)
	nowFunc = func() time.Time { return paris(2) }
	id := addPlayer(t, d, "tok")
	st := domain.DefaultPushSettings(id)
	st.QuietNight = true
	d.Save(&st)
	deliver(Notification{PlayerID: id, Family: FamilyMessages})
	deliver(Notification{PlayerID: id, Family: FamilyPvP})
	if len(f.sent) != 1 || f.sent[0].Family != FamilyPvP {
		t.Fatalf("la nuit, seule l'attaque passe : %+v", f.sent)
	}
	nowFunc = func() time.Time { return paris(9) }
	deliver(Notification{PlayerID: id, Family: FamilyMessages})
	if len(f.sent) != 2 {
		t.Fatal("après 8 h, les messages repassent")
	}
}

func TestGoneTokenIsForgotten(t *testing.T) {
	d, f := setup(t)
	nowFunc = func() time.Time { return paris(15) }
	id := addPlayer(t, d, "old", "new")
	f.gone["old"] = true
	deliver(Notification{PlayerID: id, Family: FamilySocial})
	var n int64
	d.Model(&domain.PushDevice{}).Where("player_id = ?", id).Count(&n)
	if n != 1 || len(f.sent) != 1 {
		t.Fatalf("le jeton périmé doit être oublié (reste %d, envois %d)", n, len(f.sent))
	}
}

func TestDailyReminder(t *testing.T) {
	d, f := setup(t)
	claimed := addPlayer(t, d, "c")
	d.Model(&domain.Player{}).Where("id = ?", claimed).Update("daily_reward_last_day", "2026-12-12")
	waiting := addPlayer(t, d, "w")
	off := addPlayer(t, d, "o")
	st := domain.DefaultPushSettings(off)
	st.Daily = false
	d.Save(&st)

	nowFunc = func() time.Time { return paris(18) }
	if n := sendDailyReminders(); n != 0 {
		t.Fatalf("avant 19 h : rien (%d)", n)
	}
	nowFunc = func() time.Time { return paris(19) }
	if n := sendDailyReminders(); n != 1 || f.to[0] != "w" {
		t.Fatalf("un seul rappel attendu, pour celui qui n'a pas pris sa récompense : %d %v", n, f.to)
	}
	if n := sendDailyReminders(); n != 0 {
		t.Fatal("un seul rappel par jour")
	}
	_ = waiting
}

func TestFromMail(t *testing.T) {
	q := make(chan Notification, 10)
	mu.Lock()
	queue = q
	mu.Unlock()
	t.Cleanup(func() { mu.Lock(); queue = nil; mu.Unlock() })
	id := uuid.New()
	FromMail(&domain.Mail{PlayerID: id, Category: "prive", Kind: "sent", Subject: "x"})
	FromMail(&domain.Mail{PlayerID: id, Category: "combat", Kind: "pve", Subject: "x"})
	FromMail(&domain.Mail{PlayerID: id, Category: "prive", Kind: "received", FromName: "Bob", Subject: "Salut"})
	FromMail(&domain.Mail{PlayerID: id, Category: "prive", Kind: "friend_invite", Subject: "Bob veut devenir ton ami"})
	FromMail(&domain.Mail{PlayerID: id, Category: "combat", Kind: "pvp_defense", Subject: "Raid repoussé"})
	close(q)
	var fams []string
	for n := range q {
		fams = append(fams, n.Family)
	}
	if strings.Join(fams, ",") != "messages,social,pvp" {
		t.Fatalf("familles : %v", fams)
	}
}

func TestParseGoogleServices(t *testing.T) {
	data := []byte(`{"project_info":{"project_number":"123","project_id":"seadogs-x"},
	 "client":[{"client_info":{"mobilesdk_app_id":"1:123:android:abc","android_client_info":{"package_name":"com.seadogs.app"}},
	 "api_key":[{"current_key":"AIzaKEY"}]}]}`)
	cc, err := parseGoogleServices(data)
	if err != nil || cc.SenderID != "123" || cc.AppID != "1:123:android:abc" || cc.APIKey != "AIzaKEY" || cc.ProjectID != "seadogs-x" {
		t.Fatalf("%+v %v", cc, err)
	}
	if _, err := parseGoogleServices([]byte(`{"client":[]}`)); err == nil {
		t.Fatal("fichier sans l'appli : erreur attendue")
	}
}

// TestFCMClient : jeton Google puis envoi, contre de faux serveurs.
func TestFCMClient(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			_ = r.ParseForm()
			if !strings.Contains(r.Form.Get("assertion"), ".") {
				w.WriteHeader(400)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"AT","expires_in":3600}`)
		case strings.HasSuffix(r.URL.Path, ":send"):
			if r.Header.Get("Authorization") != "Bearer AT" {
				w.WriteHeader(401)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&got)
			if strings.Contains(fmt.Sprint(got), "dead") {
				w.WriteHeader(404)
				_, _ = io.WriteString(w, `{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`)
				return
			}
			_, _ = io.WriteString(w, `{"name":"ok"}`)
		}
	}))
	defer srv.Close()

	sa, _ := json.Marshal(map[string]string{"project_id": "p", "client_email": "x@p.iam", "private_key": pemKey, "token_uri": srv.URL + "/token"})
	c, err := newFCMClient(sa)
	if err != nil {
		t.Fatal(err)
	}
	c.http = srv.Client()
	// Les envois partent vers le faux serveur.
	c.http.Transport = rewrite{srv.URL, http.DefaultTransport}
	if err := c.send(context.Background(), "tok", Notification{Family: FamilyPvP, Title: "T", Body: "B"}); err != nil {
		t.Fatal(err)
	}
	msg := got["message"].(map[string]any)
	android := msg["android"].(map[string]any)
	if android["priority"] != "HIGH" || android["notification"].(map[string]any)["channel_id"] != "pvp" {
		t.Fatalf("message : %v", msg)
	}
	if err := c.send(context.Background(), "dead", Notification{Family: FamilyMessages}); err != errTokenGone {
		t.Fatalf("jeton périmé attendu, reçu %v", err)
	}
}

type rewrite struct {
	base string
	rt   http.RoundTripper
}

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "fcm.googleapis.com" {
		u := *req.URL
		u.Scheme, u.Host = "http", strings.TrimPrefix(r.base, "http://")
		req = req.Clone(req.Context())
		req.URL = &u
		req.Host = u.Host
	}
	return r.rt.RoundTrip(req)
}

func TestWeekCaptainAnnounce(t *testing.T) {
	d, f := setup(t)
	addPlayer(t, d, "a")
	off := addPlayer(t, d, "o")
	st := domain.DefaultPushSettings(off)
	st.Daily = false
	d.Save(&st)

	// Lundi 14/12/2026 (décembre = UTC+1).
	monday := func(h int) time.Time { return time.Date(2026, 12, 14, h-1, 15, 0, 0, time.UTC) }
	nowFunc = func() time.Time { return monday(9) }
	if n := sendWeekCaptainAnnounces(); n != 0 {
		t.Fatalf("avant 10 h : rien (%d)", n)
	}
	nowFunc = func() time.Time { return monday(10) }
	if n := sendWeekCaptainAnnounces(); n != 1 || f.to[0] != "a" {
		t.Fatalf("une annonce attendue pour le joueur qui a gardé le rappel : %d %v", n, f.to)
	}
	if !strings.Contains(f.sent[0].Body, "«") {
		t.Fatalf("le nom du capitaine doit être dans l'annonce : %q", f.sent[0].Body)
	}
	if n := sendWeekCaptainAnnounces(); n != 0 {
		t.Fatal("une seule annonce par semaine")
	}
	nowFunc = func() time.Time { return time.Date(2026, 12, 15, 9, 15, 0, 0, time.UTC) } // mardi 10 h
	if n := sendWeekCaptainAnnounces(); n != 0 {
		t.Fatal("seulement le lundi")
	}
}
