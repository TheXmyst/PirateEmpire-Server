package api

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
)

// Événement de la semaine : objectifs tirés, fragments au capitaine de la
// semaine, coffre final quand tout est accompli.
func TestWeekEventObjectivesAndBonus(t *testing.T) {
	p, _, _ := setupAscension(t)
	if err := economy.LoadWeekEventConfig("../../configs/week_event.json"); err != nil {
		t.Fatal(err)
	}
	if err := repository.DB.AutoMigrate(&domain.PlayerPeriodCounter{}, &domain.PlayerPeriodClaim{}, &domain.PlayerItem{}); err != nil {
		t.Fatal(err)
	}
	old := dailyNow
	dailyNow = func() time.Time { return time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC) } // dimanche
	t.Cleanup(func() { dailyNow = old })
	setShards(t, p, "sailor_john", 5)

	code, out := questCall(t, GetWeekEvent, p, "")
	if code != 200 {
		t.Fatalf("GET : %d %v", code, out)
	}
	objs := out["objectives"].([]interface{})
	cfg := economy.WeekEvent()
	if len(objs) != cfg.DailyPicks+cfg.OtherPicks {
		t.Fatalf("%d objectifs, attendu %d", len(objs), cfg.DailyPicks+cfg.OtherPicks)
	}
	if out["template_id"] != "sailor_john" || out["owns"] != true {
		t.Fatalf("capitaine : %v %v", out["template_id"], out["owns"])
	}
	if code, _ := questCall(t, ClaimWeekEvent, p, `{"bonus":true}`); code != 400 {
		t.Errorf("bonus avant la fin : code %d", code)
	}

	// Tout accomplir : chaque jour de la semaine pour les objectifs « jours »,
	// le total de la semaine pour les autres.
	picks := economy.PickWeekObjectives(economy.WeekStart("2026-12-13"))
	days := economy.WeekDays("2026-12-13")
	want := 5
	for _, o := range picks {
		_, counter, count := economy.WeekObjectiveFor(o, "John", true)
		if o.Kind == "days" {
			for _, d := range days {
				repository.DB.Save(&domain.PlayerPeriodCounter{PlayerID: p.ID, Period: economy.DayPeriod(d), Counter: counter, Value: 1})
			}
		} else {
			repository.DB.Save(&domain.PlayerPeriodCounter{PlayerID: p.ID, Period: economy.WeekPeriod("2026-12-13"), Counter: counter, Value: float64(count)})
		}
	}
	first := picks[0]
	code, out = questCall(t, ClaimWeekEvent, p, `{"objective":"`+first.ID+`"}`)
	if code != 200 {
		t.Fatalf("objectif %s : %d %v", first.ID, code, out)
	}
	want += first.Shards
	if n := shardsOf(p, "sailor_john"); n != want {
		t.Errorf("fragments = %d, attendu %d", n, want)
	}
	if code, _ := questCall(t, ClaimWeekEvent, p, `{"objective":"`+first.ID+`"}`); code != 400 {
		t.Errorf("deux fois le même objectif : code %d", code)
	}
	code, out = questCall(t, ClaimWeekEvent, p, `{"bonus":true}`)
	if code != 200 {
		t.Fatalf("bonus : %d %v", code, out)
	}
	want += cfg.CompleteBonus.Shards
	if n := shardsOf(p, "sailor_john"); n != want {
		t.Errorf("fragments après le bonus = %d, attendu %d", n, want)
	}
	if n := itemQty(t, p, "mat_kraken_tear"); n != 10 {
		t.Errorf("Larmes = %d, attendu 10", n)
	}
}

// Sans le capitaine de la semaine, les objectifs « avec lui » prennent leur
// version de secours.
func TestWeekObjectiveFallback(t *testing.T) {
	o := economy.WeekObjectiveDef{ID: "x", Kind: "total", Counter: economy.CounterWeekCptDuelsWon, Count: 5, Shards: 8,
		Title: "Gagner 5 duels avec {cpt}", FallbackCounter: economy.QuestCounterDuelsWon, FallbackTitle: "Gagner 5 duels"}
	if title, ctr, _ := economy.WeekObjectiveFor(o, "Ophélie", true); title != "Gagner 5 duels avec Ophélie" || ctr != economy.CounterWeekCptDuelsWon {
		t.Errorf("avec le capitaine : %q %q", title, ctr)
	}
	if title, ctr, _ := economy.WeekObjectiveFor(o, "Ophélie", false); title != "Gagner 5 duels" || ctr != economy.QuestCounterDuelsWon {
		t.Errorf("sans le capitaine : %q %q", title, ctr)
	}
	if economy.ShortCaptainName("Ophélie « Dame Corail »") != "Ophélie" {
		t.Error("nom court")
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
