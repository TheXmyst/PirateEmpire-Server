package economy

import (
	"math/rand"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

func loadEliteTestConfigs(t *testing.T) {
	t.Helper()
	if err := LoadItemsConfig("../../configs/items.json"); err != nil {
		t.Fatal(err)
	}
	loadPveTestConfigs(t)
}

// eliteWinRate : part des victoires d'une flotte de joueur (capitaine
// légendaire du niveau donné, sans pièce, moral par défaut) contre une élite.
func eliteWinRate(t *testing.T, e PveEliteConfig, n, capLevel int, types ...string) float64 {
	t.Helper()
	week := CaptainTemplate{TemplateID: "sailor_john", Name: "John"}
	wins := 0
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < n; i++ {
		a := pvePlayerFleet(types...)
		b := GenerateEliteFleet(e, "sim")
		cb := EliteCaptain(e, week)
		capA := &domain.Captain{ID: uuid.New(), Level: capLevel, Rarity: domain.RarityLegendary, TemplateID: "lady_coral"}
		eng := ComputeEngagementMorale(a, b, capA, &cb)
		r, err := ExecuteNavalCombat(&a, &b, capA, &cb, eng, rng.Int63())
		if err != nil {
			t.Fatal(err)
		}
		if r.Winner == "fleet_a" {
			wins++
		}
	}
	return float64(wins) / float64(n)
}

// Calibrage des élites (simulation, 11/12/2026). Le combat dépend surtout
// de la composition : la bonne flotte gagne, celle d'en dessous perd.
func TestEliteWinRates(t *testing.T) {
	loadEliteTestConfigs(t)
	cases := []struct {
		id       string
		lvl      int
		min, max float64
		ships    []string
	}{
		{"elite_1", 40, 0, 0.1, []string{"galleon", "frigate", "frigate"}},    // palier 4 : perd
		{"elite_1", 50, 0.5, 0.85, []string{"galleon", "galleon", "frigate"}}, // palier 5 : ~2/3
		{"elite_1", 50, 0.95, 1, []string{"galleon", "galleon", "galleon"}},   // palier 6 : gagne
		{"elite_2", 60, 0, 0.1, []string{"manowar", "galleon", "galleon"}},    // palier 7 : perd
		{"elite_2", 70, 0.45, 0.8, []string{"manowar", "manowar", "galleon"}}, // palier 8 : ~60 %
		{"elite_2", 70, 0.95, 1, []string{"manowar", "manowar", "manowar"}},   // palier 9 : gagne
		{"elite_3", 80, 0, 0.1, []string{"manowar", "manowar", "manowar", "galleon"}},
		{"elite_3", 80, 0.95, 1, []string{"manowar", "manowar", "manowar", "manowar", "manowar"}}, // Grande Armada
	}
	for _, c := range cases {
		e, ok := GetPveElite(c.id)
		if !ok {
			t.Fatalf("élite %s absente", c.id)
		}
		if w := eliteWinRate(t, e, 300, c.lvl, c.ships...); w < c.min || w > c.max {
			t.Errorf("%s contre %v : %.0f %% de victoires, attendu %.0f-%.0f %%", e.Name, c.ships, w*100, c.min*100, c.max*100)
		}
	}
}

// Butin : Larmes, fragments du capitaine de la semaine, Cœur seulement en III,
// réduit (au moins 1) si la flotte est trop forte.
func TestEliteDrop(t *testing.T) {
	loadEliteTestConfigs(t)
	week := CaptainTemplate{TemplateID: "sailor_john", Name: "John"}
	e1, _ := GetPveElite("elite_1")
	d := RollEliteDrop(e1, week, 1, rand.New(rand.NewSource(1)))
	if d.Items["mat_kraken_tear"] != 3 || d.Shards != 3 || d.ShardsTpl != "sailor_john" || d.Items["mat_leviathan_heart"] != 0 {
		t.Fatalf("élite I : %+v", d)
	}
	d = RollEliteDrop(e1, week, 0.25, rand.New(rand.NewSource(1)))
	if d.Items["mat_kraken_tear"] != 1 || d.Shards != 1 {
		t.Fatalf("élite I, flotte trop forte : %+v", d)
	}
	e3, _ := GetPveElite("elite_3")
	rng := rand.New(rand.NewSource(3))
	hearts := 0
	for i := 0; i < 4000; i++ {
		hearts += RollEliteDrop(e3, week, 1, rng).Items["mat_leviathan_heart"]
	}
	if hearts < 140 || hearts > 260 { // 5 % de 4000 = 200
		t.Fatalf("Cœurs sur 4000 Élites III : %d", hearts)
	}
}

// Chaque mer a ses élites (4 / 2 / 1), à part des paliers, qui réapparaissent
// après leur délai et prennent le capitaine de la semaine.
func TestSeaElites(t *testing.T) {
	loadEliteTestConfigs(t)
	sea, player := uuid.New(), uuid.New()
	targets := GetSeaPveTargets(player, sea, []IslandPos{})
	count := map[string]int{}
	normal := 0
	for _, tg := range targets {
		if tg.Elite != "" {
			count[tg.Elite]++
			week := globalWeekCaptain(time.Now())
			if tg.Captain.TemplateID != week.TemplateID {
				t.Fatalf("capitaine de l'élite %q, attendu %q", tg.Captain.TemplateID, week.TemplateID)
			}
			if f := NpcFleetForTarget(&tg); len(f.Ships) != len(tg.Ships) {
				t.Fatalf("flotte de l'élite : %d navires", len(f.Ships))
			}
		} else {
			normal++
		}
	}
	if count["elite_1"] != 4 || count["elite_2"] != 2 || count["elite_3"] != 1 {
		t.Fatalf("élites par mer : %v", count)
	}
	if normal != SeaTargetCount(0) {
		t.Fatalf("cibles normales : %d, attendu %d", normal, SeaTargetCount(0))
	}
	// Une élite coulée réapparaît après son délai, pas avant.
	var id string
	for _, tg := range targets {
		if tg.Elite == "elite_3" {
			id = tg.ID.String()
		}
	}
	ConsumePveTargetBy(player, id, "Test")
	after := GetSeaPveTargets(player, sea, nil)
	for _, tg := range after {
		if tg.Elite == "elite_3" {
			t.Fatal("l'Élite III est revenue tout de suite")
		}
	}
	if n, err := DevSpawnElites(player); err != nil || n != 7 {
		t.Fatalf("triche dev : %d %v", n, err)
	}
}
