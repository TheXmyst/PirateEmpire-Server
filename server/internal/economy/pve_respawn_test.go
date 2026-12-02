package economy

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func countTier(ts []PveTarget, tier int) int {
	n := 0
	for _, t := range ts {
		if t.Tier == tier {
			n++
		}
	}
	return n
}

// Une cible battue n'est remplacée qu'après respawn_minutes, par une nouvelle
// cible (nouvel identifiant) ; les autres cibles restent les mêmes.
func TestPveTargetRespawnPerTarget(t *testing.T) {
	player := uuid.New()
	defer func() {
		pveCacheMutex.Lock()
		delete(pveTargetCache, player)
		pveCacheMutex.Unlock()
	}()
	first := GetPveTargets(player, 10, 20)
	var beaten PveTarget
	for _, tg := range first {
		if tg.Tier == 2 {
			beaten = tg
			break
		}
	}
	ConsumePveTarget(player, beaten.ID.String())

	// Même après les 10 min de l'ancien cache, rien n'est régénéré.
	pveCacheMutex.Lock()
	pveTargetCache[player].ExpiresAt = time.Now().Add(-time.Hour)
	at := pveTargetCache[player].Respawns[0].At
	pveCacheMutex.Unlock()
	if d := time.Until(at); d < 59*time.Minute || d > 61*time.Minute {
		t.Errorf("réapparition du palier 2 dans %v, attendu 1 h", d)
	}
	if next := PveNextRespawn(player, 2); !next.Equal(at) {
		t.Errorf("PveNextRespawn : %v, attendu %v", next, at)
	}
	second := GetPveTargets(player, 10, 20)
	if countTier(second, 2) != 2 || len(second) != len(first)-1 {
		t.Fatalf("après une victoire : %d cibles de palier 2, %d au total", countTier(second, 2), len(second))
	}
	for i := range second {
		if second[i].ID != first[i+boolInt(i >= indexOf(first, beaten.ID))].ID {
			t.Fatal("les cibles non battues ont changé")
		}
	}

	// Délai passé : une nouvelle cible de palier 2 apparaît.
	pveCacheMutex.Lock()
	pveTargetCache[player].Respawns[0].At = time.Now().Add(-time.Second)
	pveCacheMutex.Unlock()
	third := GetPveTargets(player, 10, 20)
	if countTier(third, 2) != 3 || len(third) != len(first) {
		t.Fatalf("après le délai : %d cibles de palier 2", countTier(third, 2))
	}
	seen := map[uuid.UUID]bool{}
	for _, tg := range first {
		seen[tg.ID] = true
	}
	fresh := third[len(third)-1]
	if fresh.Tier != 2 || seen[fresh.ID] {
		t.Errorf("la cible réapparue doit être un nouveau palier 2 : %+v", fresh)
	}
	if !PveNextRespawn(player, 2).IsZero() {
		t.Error("plus aucune place libre attendue")
	}
}

func indexOf(ts []PveTarget, id uuid.UUID) int {
	for i, t := range ts {
		if t.ID == id {
			return i
		}
	}
	return -1
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestPveDayStartParis(t *testing.T) {
	cases := map[string]string{
		"2026-12-02T23:30:00Z": "2026-12-02T23:00:00Z", // 00:30 à Paris le 3
		"2026-12-02T22:30:00Z": "2026-12-01T23:00:00Z", // 23:30 à Paris le 2
		"2026-07-01T21:59:00Z": "2026-06-30T22:00:00Z", // heure d'été
	}
	for in, want := range cases {
		now, _ := time.Parse(time.RFC3339, in)
		if got := PveDayStart(now).UTC().Format(time.RFC3339); got != want {
			t.Errorf("%s : %s, attendu %s", in, got, want)
		}
	}
}

func TestPveRewardFactor(t *testing.T) {
	for wins, want := range map[int]float64{0: 1, 4: 1, 5: 0.25, 12: 0.25} {
		if got := PveRewardFactor(wins); got != want {
			t.Errorf("%d victoires : x%v, attendu x%v", wins, got, want)
		}
	}
	loot := PveLoot(3)
	ScaleLoot(loot, 0.25)
	if loot["gold"] != 562 || loot["wood"] != 450 {
		t.Errorf("butin réduit : %v", loot)
	}
}
