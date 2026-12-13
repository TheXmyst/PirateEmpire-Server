package api

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
)

// Quête d'élites : les fragments vont au capitaine de la semaine.
func TestWeeklyEliteQuestGivesWeekShards(t *testing.T) {
	p, _, _ := setupAscension(t)
	if err := economy.LoadDailyQuestConfig("../../configs/daily_quests.json"); err != nil {
		t.Fatal(err)
	}
	if err := repository.DB.AutoMigrate(&domain.PlayerPeriodCounter{}, &domain.PlayerDailyPicks{}, &domain.PlayerPeriodClaim{}); err != nil {
		t.Fatal(err)
	}
	old := dailyNow
	dailyNow = func() time.Time { return time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { dailyNow = old })
	setShards(t, p, "sailor_john", 5)

	_, out := questCall(t, GetDailyQuests, p, "")
	found := false
	for _, w := range out["weekly"].([]interface{}) {
		m := w.(map[string]interface{})
		if m["id"] == "w_elite_3" {
			found = true
			r := m["reward"].(map[string]interface{})
			if r["shards"].(float64) != 10 || r["shards_template"] != "sailor_john" {
				t.Errorf("récompense affichée : %v", r)
			}
		}
	}
	if !found {
		t.Fatal("quête w_elite_3 absente")
	}
	if code, _ := questCall(t, ClaimDailyQuest, p, `{"weekly":"w_elite_3"}`); code != 400 {
		t.Errorf("w_elite_3 pas terminée : code %d", code)
	}
	BumpQuestCounter(repository.DB, p.ID, economy.DailyCounterEliteWins, 3)
	code, out := questCall(t, ClaimDailyQuest, p, `{"weekly":"w_elite_3"}`)
	if code != 200 {
		t.Fatalf("w_elite_3 : %d %v", code, out)
	}
	if n := shardsOf(p, "sailor_john"); n != 15 {
		t.Errorf("fragments = %d, attendu 15", n)
	}
	g := out["granted"].([]interface{})[0].(map[string]interface{})
	if g["template"] != "sailor_john" {
		t.Errorf("ligne de récompense : %v", g)
	}
}

// La bannière s'affiche une fois par jour.
func TestWeekPopupOncePerDay(t *testing.T) {
	p, _, _ := setupAscension(t)
	if err := repository.DB.AutoMigrate(&domain.PlayerPeriodClaim{}); err != nil {
		t.Fatal(err)
	}
	old := nowFunc
	t.Cleanup(func() { nowFunc = old })
	nowFunc = func() time.Time { return time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC) }

	info := buildAscensionInfo(repository.DB, p.ID)
	if !info.ShowPopup || !info.Owned || !info.StarsFull || info.NextRarity != "uncommon" {
		t.Fatalf("info : %+v", info)
	}
	if code, _ := questCall(t, SeenWeekPopup, p, ""); code != 200 {
		t.Fatalf("popup-seen : %d", code)
	}
	if buildAscensionInfo(repository.DB, p.ID).ShowPopup {
		t.Error("la bannière ne doit plus revenir aujourd'hui")
	}
	nowFunc = func() time.Time { return time.Date(2026, 12, 13, 23, 30, 0, 0, time.UTC) } // lundi 0 h 30 à Paris
	if !buildAscensionInfo(repository.DB, p.ID).ShowPopup {
		t.Error("la bannière doit revenir le lendemain")
	}
}
