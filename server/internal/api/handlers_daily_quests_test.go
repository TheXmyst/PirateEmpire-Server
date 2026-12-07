package api

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
)

func setupDailyQuestDB(t *testing.T) (*domain.Player, *domain.Island) {
	t.Helper()
	p, island := setupQuestDB(t)
	if err := economy.LoadDailyQuestConfig("../../configs/daily_quests.json"); err != nil {
		t.Fatal(err)
	}
	if err := repository.DB.AutoMigrate(&domain.PlayerPeriodCounter{}, &domain.PlayerDailyPicks{}, &domain.PlayerPeriodClaim{}); err != nil {
		t.Fatal(err)
	}
	// Mardi 08/12/2026, 10 h à Paris.
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	old := dailyNow
	dailyNow = func() time.Time { return now }
	t.Cleanup(func() { dailyNow = old })
	return p, island
}

func TestDailyQuestsFlow(t *testing.T) {
	p, _ := setupDailyQuestDB(t)

	code, out := questCall(t, GetDailyQuests, p, "")
	if code != 200 {
		t.Fatalf("GET /daily-quests : %d %v", code, out)
	}
	daily := out["daily"].([]interface{})
	// HdV 1 : connexion + les quêtes sans Hôtel de Ville requis (3 compteurs différents).
	if len(daily) < 2 {
		t.Fatalf("quêtes du jour : %v", daily)
	}
	if pts := out["points"].(float64); pts != 10 {
		t.Errorf("points au départ = %v, attendu 10 (connexion)", pts)
	}
	// Les mêmes quêtes à chaque appel.
	_, out2 := questCall(t, GetDailyQuests, p, "")
	if len(out2["daily"].([]interface{})) != len(daily) {
		t.Error("les quêtes du jour ne doivent pas changer dans la journée")
	}

	// Coffre de 20 pas encore atteint.
	if code, _ := questCall(t, ClaimDailyQuest, p, `{"chest":20}`); code != 400 {
		t.Errorf("coffre 20 avec 10 points : code %d", code)
	}

	// On remplit la 2e quête (la 1re est la connexion) via son compteur.
	id := daily[1].(map[string]interface{})["id"].(string)
	q, _ := economy.GetDailyQuest(id)
	BumpQuestCounter(repository.DB, p.ID, q.Counter, float64(q.Count))
	_, out = questCall(t, GetDailyQuests, p, "")
	if pts := out["points"].(float64); pts != 30 {
		t.Fatalf("points = %v, attendu 30 (%s : %s)", pts, id, q.Counter)
	}
	code, out = questCall(t, ClaimDailyQuest, p, `{"chest":20}`)
	if code != 200 || len(out["granted"].([]interface{})) == 0 {
		t.Fatalf("coffre 20 : %d %v", code, out)
	}
	if code, _ := questCall(t, ClaimDailyQuest, p, `{"chest":20}`); code != 400 {
		t.Errorf("coffre 20 pris deux fois : code %d", code)
	}
	var items int64
	repository.DB.Model(&domain.PlayerItem{}).Where("player_id = ?", p.ID).Count(&items)
	if items == 0 {
		t.Error("le coffre doit donner des objets dans le Sac")
	}

	// Semaine : 5 cases du calendrier.
	if code, _ := questCall(t, ClaimDailyQuest, p, `{"weekly":"w_login_5"}`); code != 400 {
		t.Errorf("w_login_5 pas terminée : code %d", code)
	}
	BumpQuestCounter(repository.DB, p.ID, economy.QuestCounterLoginDays, 5)
	if code, out := questCall(t, ClaimDailyQuest, p, `{"weekly":"w_login_5"}`); code != 200 {
		t.Errorf("w_login_5 : %d %v", code, out)
	}

	// Le lendemain : nouvelles quêtes, compteurs du jour à zéro, semaine gardée.
	dailyNow = func() time.Time { return time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC) }
	_, out = questCall(t, GetDailyQuests, p, "")
	if pts := out["points"].(float64); pts != 10 {
		t.Errorf("lendemain : points = %v, attendu 10", pts)
	}
	if wp := out["week_points"].(float64); wp != 40 {
		t.Errorf("points de la semaine = %v, attendu 40 (30 + 10)", wp)
	}
	for _, w := range out["weekly"].([]interface{}) {
		m := w.(map[string]interface{})
		if m["id"] == "w_login_5" && m["claimed"] != true {
			t.Error("w_login_5 doit rester prise dans la semaine")
		}
	}
	// Lundi suivant : la semaine repart.
	dailyNow = func() time.Time { return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC) }
	_, out = questCall(t, GetDailyQuests, p, "")
	for _, w := range out["weekly"].([]interface{}) {
		m := w.(map[string]interface{})
		if m["id"] == "w_login_5" && (m["claimed"] == true || m["done"] == true) {
			t.Error("w_login_5 doit repartir à zéro le lundi")
		}
	}
}

func TestPickDailyQuests(t *testing.T) {
	if err := economy.LoadItemsConfig("../../configs/items.json"); err != nil {
		t.Fatal(err)
	}
	if err := economy.LoadDailyQuestConfig("../../configs/daily_quests.json"); err != nil {
		t.Fatal(err)
	}
	a := economy.PickDailyQuests("joueur", "2026-12-08", 15)
	b := economy.PickDailyQuests("joueur", "2026-12-08", 15)
	if len(a) != 6 || len(b) != 6 || a[0] != b[0] || a[5] != b[5] {
		t.Fatalf("tirage : %v / %v", a, b)
	}
	seen := map[string]bool{}
	for _, id := range a {
		q, _ := economy.GetDailyQuest(id)
		if seen[q.Counter] {
			t.Errorf("deux quêtes sur %s", q.Counter)
		}
		seen[q.Counter] = true
	}
	for _, id := range economy.PickDailyQuests("joueur", "2026-12-08", 1) {
		if q, _ := economy.GetDailyQuest(id); q.MinTownHall > 1 {
			t.Errorf("%s demande l'HdV %d", id, q.MinTownHall)
		}
	}
}
