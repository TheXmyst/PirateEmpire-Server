package economy

import (
	"math/rand"
	"os"
	"reflect"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/gamedata"
	"github.com/google/uuid"
)

// pvePlayerFleet : une flotte de joueur, coque pleine, milice pleine (50
// matelots par rang de navire), moral par défaut, sans capitaine.
func pvePlayerFleet(types ...string) domain.Fleet {
	rank := map[string]int{"sloop": 1, "brigantine": 2, "frigate": 3, "galleon": 4, "manowar": 5}
	f := domain.Fleet{ID: uuid.New()}
	for _, ty := range types {
		bs, err := gamedata.GetShipBaseStats(ty)
		if err != nil {
			panic(err)
		}
		c := 50 * rank[ty]
		f.Ships = append(f.Ships, domain.Ship{
			ID: uuid.New(), Type: ty, Health: bs.HP, MaxHealth: bs.HP, State: "Ready",
			MilitiaWarriors: c - 2*(c/3), MilitiaArchers: c / 3, MilitiaGunners: c / 3,
		})
	}
	f.FlagshipShipID = &f.Ships[0].ID
	m := DefaultFleetMorale
	f.MoraleCruise = &m
	return f
}

// pveWinRate : part des victoires d'une flotte contre un palier. Le PNJ a la
// rareté et les pièces de son palier (07/12/2026). withCaptain : le joueur a
// un capitaine commun du niveau minimum du PNJ (sans pièce), sinon aucun.
func pveWinRate(t *testing.T, tier, n int, withCaptain bool, types ...string) float64 {
	t.Helper()
	tc := GetPveTier(tier)
	rng := rand.New(rand.NewSource(42))
	wins := 0
	for i := 0; i < n; i++ {
		a := pvePlayerFleet(types...)
		b := GenerateNpcFleet(tier, "test")
		lvl := tc.CaptainLevelMin + rng.Intn(tc.CaptainLevelMax-tc.CaptainLevelMin+1)
		cb := PveTierCaptain(tier, "PNJ", lvl)
		capB := &cb
		var capA *domain.Captain
		if withCaptain {
			capA = &domain.Captain{ID: uuid.New(), Level: tc.CaptainLevelMin, Rarity: domain.RarityCommon, TemplateID: "sailor_john"}
		}
		e := ComputeEngagementMorale(a, b, capA, capB)
		r, err := ExecuteNavalCombat(&a, &b, capA, capB, e, int64(i*31+tier))
		if err != nil {
			t.Fatal(err)
		}
		if r.Winner == "fleet_a" {
			wins++
		}
	}
	return float64(wins) / float64(n)
}

// Le fichier livré est valide et identique aux valeurs par défaut du code.
func TestPveConfigFileMatchesDefaults(t *testing.T) {
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../configs/pve.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { pveConfig = defaultPveConfig() }()
	if err := LoadPveConfigData(data); err != nil {
		t.Fatal(err)
	}
	if got, want := GetPveConfig(), defaultPveConfig(); !reflect.DeepEqual(got, want) {
		t.Errorf("configs/pve.json diffère des valeurs par défaut :\n%+v\n%+v", got, want)
	}
}

func TestPveConfigRejectsBadValues(t *testing.T) {
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	defer func() { pveConfig = defaultPveConfig() }()
	for name, js := range map[string]string{
		"navire inconnu":  `{"targets_per_tier":3,"tiers":[{"names":["a"],"ships":["radeau"],"hull_factor":1,"captain_level_min":1,"captain_level_max":1}],"losses":{}}`,
		"aucun palier":    `{"targets_per_tier":3,"tiers":[],"losses":{}}`,
		"pertes > 100 %":  `{"targets_per_tier":3,"tiers":[{"names":["a"],"ships":["sloop"],"hull_factor":1,"captain_level_min":1,"captain_level_max":1}],"losses":{"defeat_sink_base":0.6,"defeat_sink_intensity":0.6}}`,
		"ticket au butin": `{"targets_per_tier":3,"tiers":[{"names":["a"],"ships":["sloop"],"hull_factor":1,"captain_level_min":1,"captain_level_max":1,"loot":{"captain_ticket":1}}],"losses":{}}`,
	} {
		if err := LoadPveConfigData([]byte(js)); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
}

// Chaque palier est battu par la flotte prévue (3 navires jusqu'au palier 4,
// puis 4-5 galions / vaisseaux de guerre), menée par un capitaine commun du
// niveau du PNJ, et bat la flotte du dessous sans capitaine (le combat est
// presque déterministe : on vise 90 % / 10 %). Avec un capitaine, la flotte
// du dessous peut parfois passer (3 galions + commun : ~16 % au palier 5).
func TestPveTiersMatchShipProgression(t *testing.T) {
	loadNpcCaptainConfigs(t)
	cases := []struct {
		tier       int
		win, loses []string
	}{
		{1, []string{"sloop"}, nil},
		{2, []string{"brigantine", "brigantine", "brigantine"}, []string{"sloop", "sloop", "sloop"}},
		{3, []string{"frigate", "frigate", "frigate"}, []string{"frigate", "brigantine", "brigantine"}},
		{4, []string{"galleon", "galleon", "galleon"}, []string{"frigate", "frigate", "frigate"}},
		// Paliers 5 à 9 (07/12/2026) : flottes de 4-5 navires
		{5, []string{"galleon", "galleon", "galleon", "galleon"}, []string{"galleon", "galleon", "galleon"}},
		{6, []string{"galleon", "galleon", "galleon", "galleon", "galleon"}, []string{"frigate", "frigate", "frigate", "frigate", "frigate"}},
		{7, []string{"manowar", "manowar", "manowar"}, []string{"manowar", "manowar", "galleon"}},
		{8, []string{"manowar", "manowar", "manowar", "manowar"}, []string{"manowar", "manowar", "manowar"}},
		{9, []string{"manowar", "manowar", "manowar", "manowar", "manowar"}, []string{"manowar", "manowar", "manowar", "manowar"}},
	}
	if PveTierCount() != len(cases) {
		t.Fatalf("%d paliers, attendu %d", PveTierCount(), len(cases))
	}
	for _, c := range cases {
		if r := pveWinRate(t, c.tier, 200, true, c.win...); r < 0.9 {
			t.Errorf("palier %d, %v : %.0f %% de victoires, attendu au moins 90 %%", c.tier, c.win, r*100)
		}
		if c.loses != nil {
			if r := pveWinRate(t, c.tier, 200, false, c.loses...); r > 0.1 {
				t.Errorf("palier %d, %v : %.0f %% de victoires, attendu au plus 10 %%", c.tier, c.loses, r*100)
			}
		}
	}
}

func TestPveFixedCompositions(t *testing.T) {
	want := map[int][]string{1: {"sloop"}, 2: {"brigantine", "brigantine"}, 3: {"frigate", "frigate"}, 4: {"galleon", "frigate", "frigate"},
		5: {"galleon", "galleon", "frigate"}, 6: {"galleon", "galleon", "galleon"}, 7: {"manowar", "galleon", "galleon"},
		8: {"manowar", "manowar", "galleon"}, 9: {"manowar", "manowar", "manowar"}}
	for tier, types := range want {
		f := GenerateNpcFleet(tier, "x")
		var got []string
		for _, s := range f.Ships {
			got = append(got, s.Type)
		}
		if !reflect.DeepEqual(got, types) {
			t.Errorf("palier %d : %v, attendu %v", tier, got, types)
		}
	}
}

func TestPveLootPerTier(t *testing.T) {
	// Ressources (cale) + caisses du Sac dès le palier 4 (11/12/2026).
	want := map[int]float64{1: 1500, 2: 4500, 3: 6750, 4: 20000, 5: 27200, 6: 35500, 7: 48200, 8: 58900, 9: 81600}
	for tier, total := range want {
		sum := 0.0
		loot := PveLoot(tier)
		for _, v := range loot {
			sum += v
		}
		sum += PveLootItemsValue(PveLootItems(tier, 1, nil))
		if sum != total {
			t.Errorf("palier %d : butin %v, attendu %v", tier, sum, total)
		}
		loot[domain.Gold] = 0 // copie : la config ne doit pas bouger
		if PveLoot(tier)[domain.Gold] == 0 {
			t.Errorf("palier %d : PveLoot renvoie la map de la config", tier)
		}
	}
}

// En PvE, une victoire ne coule aucun navire, même tombé à 0 PV.
func TestPveVictoryKeepsShips(t *testing.T) {
	f := defeatFleet(2)
	res := &CombatResult{Winner: "fleet_a", ShipsDestroyedA: []uuid.UUID{f.Ships[0].ID}}
	l := ResolveFleetLosses(res, f, rand.New(rand.NewSource(1)), PveLossRules())
	if len(l.Sunk) != 0 || len(res.ShipsDestroyedA) != 0 || l.MilitiaLost != 0 {
		t.Errorf("victoire PvE : %+v, détruits %v", l, res.ShipsDestroyedA)
	}
	if f.Ships[0].MilitiaWarriors != 10 {
		t.Error("la milice d'un navire à 0 PV doit rester à bord")
	}
}

// En PvE, une défaite coule ~10 % + 40 % x intensité des navires.
func TestPveDefeatSinkRate(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	sunk, total := 0, 0
	for i := 0; i < 400; i++ {
		f := defeatFleet(5)
		res := &CombatResult{Winner: "fleet_b", EnemyHealthLeftA: 0.5} // p = 30 %
		l := ResolveFleetLosses(res, f, rng, PveLossRules())
		if l.MilitiaLost != 100 {
			t.Fatalf("milice perdue %d, attendu 100", l.MilitiaLost)
		}
		sunk += len(l.Sunk)
		total += 5
	}
	if r := float64(sunk) / float64(total); r < 0.25 || r > 0.35 {
		t.Errorf("taux de naufrage %.2f, attendu ~0.30", r)
	}
}

// Dès le palier 4, le butin brut tient dans ~90 % de la cale de la flotte du
// palier (même composition) : le reste passe en caisses dans le Sac.
func TestPveLootFitsHold(t *testing.T) {
	for tier := 4; tier <= PveTierCount(); tier++ {
		tc := GetPveTier(tier)
		hold := 0.0
		for _, s := range tc.Ships {
			hold += ShipCargoCapacity(s)
		}
		sum := 0.0
		for _, v := range PveLoot(tier) {
			sum += v
		}
		if sum > 0.9*hold+1 {
			t.Errorf("palier %d : butin %v > 90 %% de la cale %v", tier, sum, hold)
		}
		if len(tc.LootItems) == 0 {
			t.Errorf("palier %d : pas de caisses", tier)
		}
	}
	// Flotte trop forte : chaque caisse gardée avec la probabilité du facteur.
	rng := rand.New(rand.NewSource(1))
	got := 0
	for i := 0; i < 2000; i++ {
		for _, n := range PveLootItems(4, 0.25, rng) {
			got += n
		}
	}
	if got < 1300 || got > 1700 { // 3 caisses x 2000 x 25 % = 1500
		t.Errorf("caisses réduites : %d, attendu ~1500", got)
	}
}
