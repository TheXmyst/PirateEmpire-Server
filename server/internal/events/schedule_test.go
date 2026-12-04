package events

import (
	"testing"
	"time"
)

func parisTime(t *testing.T, s string) time.Time {
	t.Helper()
	if err := LoadConfig("../../configs/events.json"); err != nil {
		t.Fatal(err)
	}
	v, err := time.ParseInLocation("2006-01-02 15:04", s, location())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Annonce 15 min avant midi, apparition à midi, rien après 13 h.
func TestDueSchedule(t *testing.T) {
	mu.Lock()
	current, scheduledDay, announcedDay = nil, "", ""
	lastActivity = time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC) // pas d'écriture d'activité pendant le test
	mu.Unlock()

	if got := Due(parisTime(t, "2026-12-05 11:40")); got != ActNone {
		t.Fatalf("11 h 40 : rien attendu, eu %d", got)
	}
	if got := Due(parisTime(t, "2026-12-05 11:50")); got != ActAnnounce {
		t.Fatalf("11 h 50 : annonce attendue, eu %d", got)
	}
	if got := Due(parisTime(t, "2026-12-05 12:00")); got != ActSpawn {
		t.Fatalf("12 h 00 : apparition attendue, eu %d", got)
	}
	if got := Due(parisTime(t, "2026-12-05 12:40")); got != ActSpawn {
		t.Fatalf("12 h 40 (serveur redémarré) : apparition attendue, eu %d", got)
	}
	if got := Due(parisTime(t, "2026-12-05 13:00")); got != ActNone {
		t.Fatalf("13 h 00 : trop tard, eu %d", got)
	}
	mu.Lock()
	scheduledDay = "2026-12-05"
	mu.Unlock()
	if got := Due(parisTime(t, "2026-12-05 12:10")); got != ActNone {
		t.Fatalf("déjà apparu aujourd'hui : rien attendu, eu %d", got)
	}
}

func TestTierReachedAndCrewRotation(t *testing.T) {
	b := BossConfig()
	if err := LoadConfig("../../configs/events.json"); err != nil {
		t.Fatal(err)
	}
	b = BossConfig()
	cases := map[float64]int{10: 0, 25: 25, 49.9: 25, 60: 50, 75: 75, 99.9: 75, 100: 100}
	for pct, want := range cases {
		got := 0
		if tr := tierReached(pct, b); tr != nil {
			got = tr.Pct
		}
		if got != want {
			t.Errorf("%.1f %% : palier %d, attendu %d", pct, got, want)
		}
	}
	seen := map[string]bool{}
	d := parisTime(t, "2026-12-05 12:00")
	for i := 0; i < 3; i++ {
		seen[crewForDay(d.AddDate(0, 0, i), b)] = true
	}
	if len(seen) != 3 {
		t.Fatalf("la tournante doit passer par les 3 équipages en 3 jours : %v", seen)
	}
	if formatInt(1234567) != "1 234 567" {
		t.Fatalf("formatInt : %q", formatInt(1234567))
	}
}
