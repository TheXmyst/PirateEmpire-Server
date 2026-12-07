package api

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
)

func setupPassDB(t *testing.T) *domain.Player {
	t.Helper()
	p, _ := setupDailyQuestDB(t)
	if err := economy.LoadBattlePassConfig("../../configs/battle_pass.json"); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBattlePassSeasonsAndTiers(t *testing.T) {
	setupPassDB(t)
	if n := len(economy.PassTiers()); n != 40 {
		t.Fatalf("40 paliers attendus, got %d", n)
	}
	for day, want := range map[string]int{"2026-12-07": 1, "2027-01-03": 1, "2027-01-04": 2, "2027-02-01": 3} {
		if s := economy.PassSeasonFor(day); s.Number != want || len(s.Days) != 28 {
			t.Errorf("%s : saison %d (%d jours), attendu %d", day, s.Number, len(s.Days), want)
		}
	}
	if s := economy.PassSeasonFor("2027-01-10"); s.Start != "2027-01-04" || s.End != "2027-01-31" {
		t.Errorf("saison 2 : %s -> %s", s.Start, s.End)
	}
	if economy.PassTierFor(119) != 0 || economy.PassTierFor(120) != 1 || economy.PassTierFor(99999) != 40 {
		t.Error("paliers : 120 XP chacun, plafond 40")
	}
	if economy.PassBonusEarned(4800) != 0 || economy.PassBonusEarned(4800+650) != 2 {
		t.Error("coffre bonus : un tous les 300 XP après le palier 40")
	}
}

func TestBattlePassFlow(t *testing.T) {
	p := setupPassDB(t)
	code, out := questCall(t, GetBattlePass, p, "")
	if code != 200 {
		t.Fatalf("GET /battle-pass : %d %v", code, out)
	}
	if out["xp"].(float64) != 10 || out["tier"].(float64) != 0 || out["season"].(float64) != 1 {
		t.Fatalf("départ : xp %v palier %v saison %v", out["xp"], out["tier"], out["season"])
	}
	if code, _ := questCall(t, ClaimBattlePass, p, `{}`); code != 400 {
		t.Errorf("rien à prendre : code %d", code)
	}
	// Une quête de la semaine réclamée (+100) et une quête du jour (+20).
	BumpQuestCounter(repository.DB, p.ID, economy.QuestCounterLoginDays, 5)
	if code, out := questCall(t, ClaimDailyQuest, p, `{"weekly":"w_login_5"}`); code != 200 {
		t.Fatalf("w_login_5 : %d %v", code, out)
	}
	_, dq := questCall(t, GetDailyQuests, p, "")
	id := dq["daily"].([]interface{})[1].(map[string]interface{})["id"].(string)
	q, _ := economy.GetDailyQuest(id)
	BumpQuestCounter(repository.DB, p.ID, q.Counter, float64(q.Count))

	_, out = questCall(t, GetBattlePass, p, "")
	if out["xp"].(float64) != 130 || out["tier"].(float64) != 1 || out["claimable"].(float64) != 1 {
		t.Fatalf("après les quêtes : xp %v palier %v à prendre %v", out["xp"], out["tier"], out["claimable"])
	}
	code, out = questCall(t, ClaimBattlePass, p, `{}`)
	if code != 200 || itemQty(t, p, "crate_wood_5k") != 1 {
		t.Fatalf("palier 1 gratuit : %d %v", code, out)
	}
	if code, _ := questCall(t, ClaimBattlePass, p, `{}`); code != 400 {
		t.Errorf("palier 1 pris deux fois")
	}
	// Passe premium acheté en cours de saison : rattrapage du palier 1.
	until := dailyNow().Add(30 * 24 * time.Hour)
	repository.DB.Model(&domain.Player{}).Where("id = ?", p.ID).Update("pass_premium_until", until)
	_, out = questCall(t, GetBattlePass, p, "")
	if out["premium"] != true || out["claimable"].(float64) != 1 {
		t.Fatalf("premium : %v à prendre %v", out["premium"], out["claimable"])
	}
	if code, out := questCall(t, ClaimBattlePass, p, `{}`); code != 200 || itemQty(t, p, "crate_wood_5k") != 3 {
		t.Fatalf("palier 1 premium : %d %v", code, out)
	}
	// Saison suivante : XP et prises repartent à zéro.
	dailyNow = func() time.Time { return time.Date(2027, 1, 5, 9, 0, 0, 0, time.UTC) }
	_, out = questCall(t, GetBattlePass, p, "")
	if out["season"].(float64) != 2 || out["xp"].(float64) != 10 {
		t.Errorf("saison 2 : saison %v xp %v", out["season"], out["xp"])
	}
}
