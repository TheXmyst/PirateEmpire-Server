// Package push : les notifications de l'appli Android (Firebase Cloud
// Messaging).
//
// Le jeu appelle Notify (fin d'un chantier, flotte rentrée, message reçu,
// flotte ennemie en route...). Notify ne bloque jamais : la notification
// est rangée dans une file, et un fil d'exécution à part l'envoie :
//
//  1. rien si le joueur est en train de jouer (il le voit déjà à l'écran) ;
//  2. rien si le joueur a coupé cette famille dans Réglages > Notifications,
//     ni pendant la « nuit calme » (23 h - 8 h, heure de Paris) s'il l'a
//     activée, sauf une attaque ;
//  3. sinon, envoi à chacun de ses téléphones.
//
// Sans les fichiers Firebase sur le serveur (voir Init), tout est ignoré
// sans erreur : le jeu marche comme avant.
package push

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/activity"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Familles de notifications. Ce sont aussi les « canaux » Android (créés
// par l'appli, MainActivity.createChannels) : le joueur peut régler le son
// de chacun dans les paramètres du téléphone.
const (
	FamilyBuilds   = "builds"
	FamilyFleets   = "fleets"
	FamilyPvP      = "pvp"
	FamilySocial   = "social"
	FamilyMessages = "messages"
	FamilyDaily    = "daily"
)

// Notification : un message pour les téléphones d'un joueur.
type Notification struct {
	PlayerID uuid.UUID
	Family   string
	Title    string
	Body     string
	// Tag : une nouvelle notification avec le même tag remplace l'ancienne
	// sur le téléphone (ex. un seul « nouveau message » à la fois).
	Tag string
	// TTL : au-delà, Firebase ne la livre plus (téléphone éteint). 0 = 24 h.
	TTL time.Duration
}

// OnlineWindow : un joueur passé il y a moins longtemps que ça est en jeu
// (le jeu interroge le serveur toutes les 1-2 s).
const OnlineWindow = 45 * time.Second

// Heure du rappel quotidien (heure de Paris) et fin de la fenêtre d'envoi.
const (
	ReminderHour    = 19
	ReminderEndHour = 23
	// Annonce du capitaine de la semaine : le lundi, de 10 h à midi (Paris).
	WeekCaptainHour    = 10
	WeekCaptainEndHour = 12
	quietStartHour     = 23
	quietEndHour       = 8
)

// sender : ce qui envoie vraiment (Firebase, ou un faux dans les tests).
type sender interface {
	send(ctx context.Context, token string, n Notification) error
}

var (
	mu      sync.RWMutex
	db      *gorm.DB
	out     sender
	queue   chan Notification
	client  *ClientConfig
	nowFunc = time.Now
)

// ClientConfig : ce dont l'appli a besoin pour démarrer Firebase (valeurs
// publiques, lues dans google-services.json). L'appli la demande au serveur
// (GET /push/config) : pas besoin de recompiler l'APK pour changer de projet.
type ClientConfig struct {
	APIKey    string `json:"api_key"`
	AppID     string `json:"app_id"`
	ProjectID string `json:"project_id"`
	SenderID  string `json:"sender_id"`
}

// Fichiers par défaut sur le VPS (modifiables par variables d'environnement).
const (
	defaultServiceAccount = "/etc/seadogs/firebase-service-account.json"
	defaultClientConfig   = "/etc/seadogs/google-services.json"
	androidPackage        = "com.seadogs.app"
)

// Init lit les fichiers Firebase et démarre l'envoi. Sans fichiers, les
// notifications sont simplement désactivées.
func Init(database *gorm.DB) {
	saPath := envOr("FIREBASE_SERVICE_ACCOUNT", defaultServiceAccount)
	ccPath := envOr("FIREBASE_CLIENT_CONFIG", defaultClientConfig)
	saData, err1 := os.ReadFile(saPath)
	ccData, err2 := os.ReadFile(ccPath)
	if err1 != nil || err2 != nil {
		fmt.Printf("[PUSH] notifications désactivées : fichiers Firebase absents (%s, %s)\n", saPath, ccPath)
		return
	}
	fcm, err := newFCMClient(saData)
	if err != nil {
		fmt.Printf("[PUSH] notifications désactivées : %v\n", err)
		return
	}
	cc, err := parseGoogleServices(ccData)
	if err != nil {
		fmt.Printf("[PUSH] notifications désactivées : %v\n", err)
		return
	}
	start(database, fcm, cc)
	go reminderLoop()
	fmt.Printf("[PUSH] notifications actives (projet Firebase %s)\n", cc.ProjectID)
}

func start(database *gorm.DB, s sender, cc *ClientConfig) {
	mu.Lock()
	db, out, client = database, s, cc
	queue = make(chan Notification, 2000)
	q := queue
	mu.Unlock()
	go worker(q)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Enabled : les notifications sont-elles configurées sur ce serveur ?
func Enabled() bool {
	mu.RLock()
	defer mu.RUnlock()
	return out != nil
}

// Client : la configuration pour l'appli (nil si désactivé).
func Client() *ClientConfig {
	mu.RLock()
	defer mu.RUnlock()
	return client
}

// parseGoogleServices lit le google-services.json de Firebase.
func parseGoogleServices(data []byte) (*ClientConfig, error) {
	var gs struct {
		ProjectInfo struct {
			ProjectNumber string `json:"project_number"`
			ProjectID     string `json:"project_id"`
		} `json:"project_info"`
		Client []struct {
			ClientInfo struct {
				AppID   string `json:"mobilesdk_app_id"`
				Android struct {
					Package string `json:"package_name"`
				} `json:"android_client_info"`
			} `json:"client_info"`
			APIKey []struct {
				CurrentKey string `json:"current_key"`
			} `json:"api_key"`
		} `json:"client"`
	}
	if err := json.Unmarshal(data, &gs); err != nil {
		return nil, fmt.Errorf("google-services.json illisible : %w", err)
	}
	for _, c := range gs.Client {
		if c.ClientInfo.Android.Package != androidPackage || len(c.APIKey) == 0 {
			continue
		}
		cc := &ClientConfig{
			APIKey:    c.APIKey[0].CurrentKey,
			AppID:     c.ClientInfo.AppID,
			ProjectID: gs.ProjectInfo.ProjectID,
			SenderID:  gs.ProjectInfo.ProjectNumber,
		}
		if cc.APIKey == "" || cc.AppID == "" || cc.ProjectID == "" || cc.SenderID == "" {
			break
		}
		return cc, nil
	}
	return nil, fmt.Errorf("google-services.json : pas d'appli Android %q dedans", androidPackage)
}

// Notify range une notification dans la file. Ne bloque jamais (appelé
// pendant le tick du monde) : si la file est pleine, elle est perdue.
func Notify(n Notification) {
	if n.PlayerID == uuid.Nil {
		return
	}
	mu.RLock()
	q := queue
	mu.RUnlock()
	if q == nil {
		return
	}
	select {
	case q <- n:
	default:
	}
}

func worker(q chan Notification) {
	for n := range q {
		deliver(n)
	}
}

// Online : le joueur joue-t-il en ce moment ?
func Online(id uuid.UUID) bool {
	seen := activity.LastSeen(id)
	return !seen.IsZero() && nowFunc().Sub(seen) < OnlineWindow
}

// LoadSettings : réglages du joueur (par défaut s'il n'a rien touché).
func LoadSettings(database *gorm.DB, id uuid.UUID) domain.PushSettings {
	s := domain.DefaultPushSettings(id)
	var row domain.PushSettings
	if database.Where("player_id = ?", id).Limit(1).Find(&row).RowsAffected > 0 {
		s = row
	}
	return s
}

func wants(s domain.PushSettings, family string) bool {
	switch family {
	case FamilyBuilds:
		return s.Builds
	case FamilyFleets:
		return s.Fleets
	case FamilyPvP:
		return s.PvP
	case FamilySocial:
		return s.Social
	case FamilyMessages:
		return s.Messages
	case FamilyDaily:
		return s.Daily
	}
	return false
}

func quietHour(t time.Time) bool {
	h := economy.InParis(t).Hour()
	return h >= quietStartHour || h < quietEndHour
}

// deliver : vérifications puis envoi à tous les téléphones du joueur.
func deliver(n Notification) {
	mu.RLock()
	database, s := db, out
	mu.RUnlock()
	if database == nil || s == nil {
		return
	}
	if Online(n.PlayerID) {
		return
	}
	st := LoadSettings(database, n.PlayerID)
	if !wants(st, n.Family) {
		return
	}
	if st.QuietNight && n.Family != FamilyPvP && quietHour(nowFunc()) {
		return
	}
	sendToDevices(database, s, n)
}

// sendToDevices : envoi brut (sans les vérifications de deliver).
func sendToDevices(database *gorm.DB, s sender, n Notification) int {
	var devices []domain.PushDevice
	database.Where("player_id = ?", n.PlayerID).Find(&devices)
	sent := 0
	for _, d := range devices {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := s.send(ctx, d.Token, n)
		cancel()
		switch {
		case err == nil:
			sent++
		case err == errTokenGone:
			database.Delete(&domain.PushDevice{}, "token = ?", d.Token)
		default:
			fmt.Printf("[PUSH] envoi raté pour %s : %v\n", n.PlayerID, err)
		}
	}
	return sent
}

// ---------------------------------------------------------------------------
// Rappel quotidien : à partir de 19 h (Paris), un rappel aux joueurs qui
// n'ont pas pris la récompense du jour du calendrier. Un seul par jour ;
// s'il joue à 19 h, le rappel attend qu'il quitte le jeu (jusqu'à 23 h).

func reminderLoop() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for range t.C {
		sendDailyReminders()
		sendWeekCaptainAnnounces()
	}
}

func sendDailyReminders() int {
	mu.RLock()
	database, s := db, out
	mu.RUnlock()
	if database == nil || s == nil {
		return 0
	}
	now := nowFunc()
	h := economy.InParis(now).Hour()
	if h < ReminderHour || h >= ReminderEndHour {
		return 0
	}
	today := economy.ParisDay(now)
	var ids []uuid.UUID
	database.Model(&domain.PushDevice{}).Distinct().Pluck("player_id", &ids)
	n := 0
	for _, id := range ids {
		st := LoadSettings(database, id)
		if !st.Daily || st.LastReminderDay == today || Online(id) {
			continue
		}
		var p domain.Player
		if database.Select("id, daily_reward_last_day").Where("id = ?", id).Limit(1).Find(&p).RowsAffected == 0 {
			continue
		}
		st.LastReminderDay = today // même si déjà pris : on ne revérifie plus aujourd'hui
		database.Save(&st)
		if p.DailyRewardLastDay == today {
			continue
		}
		sendToDevices(database, s, Notification{
			PlayerID: id, Family: FamilyDaily, Tag: "daily", TTL: 4 * time.Hour,
			Title: "Ta récompense du jour t'attend !",
			Body:  "Passe sur ton île pour la récupérer avant minuit, capitaine.",
		})
		n++
	}
	return n
}

// ---------------------------------------------------------------------------
// Annonce du lundi : « Nouveau capitaine de la semaine ». Une seule par
// semaine et par joueur, entre 10 h et midi (heure de Paris), avec le réglage
// « rappel du jour ». Un joueur en jeu ne la reçoit pas (il voit la bannière).

func sendWeekCaptainAnnounces() int {
	mu.RLock()
	database, s := db, out
	mu.RUnlock()
	if database == nil || s == nil {
		return 0
	}
	now := nowFunc()
	lt := economy.InParis(now)
	if lt.Weekday() != time.Monday || lt.Hour() < WeekCaptainHour || lt.Hour() >= WeekCaptainEndHour {
		return 0
	}
	today := economy.ParisDay(now)
	var ids []uuid.UUID
	database.Model(&domain.PushDevice{}).Distinct().Pluck("player_id", &ids)
	n := 0
	for _, id := range ids {
		st := LoadSettings(database, id)
		if !st.Daily || st.LastWeekCaptainDay == today {
			continue
		}
		st.LastWeekCaptainDay = today
		database.Save(&st)
		if Online(id) {
			continue
		}
		week, _ := economy.WeekCaptainFor(id, now)
		if week.Name == "" {
			continue
		}
		sendToDevices(database, s, Notification{
			PlayerID: id, Family: FamilyDaily, Tag: "week_captain", TTL: 12 * time.Hour,
			Title: "⚓ Nouveau capitaine de la semaine !",
			Body:  week.Name + " t'attend : bats les élites pour gagner ses fragments et monte-le jusqu'en LR.",
		})
		n++
	}
	return n
}
