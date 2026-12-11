package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

// loadNpcCaptainConfigs : navires, PvE, objets et stats (pièces des PNJ).
func loadNpcCaptainConfigs(t *testing.T) {
	t.Helper()
	for _, f := range []func() error{
		func() error { return LoadShipConfig("../../configs/ships.json") },
		func() error { return LoadItemsConfig("../../configs/items.json") },
		func() error { return LoadCaptainStatsConfig("../../configs/captain_stats.json") },
		func() error { return LoadPveConfig("../../configs/pve.json") },
	} {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
}

// Raretés des PNJ : commun, rare, légendaire ; jamais UL (choix de Kevin).
func TestValidateNpcCaptain(t *testing.T) {
	loadNpcCaptainConfigs(t)
	if err := ValidateNpcCaptain(domain.RarityLegendary, []string{"eq_common_weapon", "eq_common_necklace"}); err != nil {
		t.Errorf("légendaire + 2 pièces refusé : %v", err)
	}
	for name, c := range map[string]struct {
		r    domain.CaptainRarity
		gear []string
	}{
		"UL":              {domain.RarityUltra, nil},
		"sans rareté":     {"", nil},
		"objet pas pièce": {domain.RarityRare, []string{"speed_1h"}},
		"objet inconnu":   {domain.RarityRare, []string{"eq_nope"}},
		"deux armes":      {domain.RarityRare, []string{"eq_common_weapon", "eq_common_weapon"}},
	} {
		if err := ValidateNpcCaptain(c.r, c.gear); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
}

// Le capitaine d'un palier porte sa rareté et ses pièces ; elles comptent
// dans ses stats de duel.
func TestPveTierCaptains(t *testing.T) {
	loadNpcCaptainConfigs(t)
	want := map[int]struct {
		r    domain.CaptainRarity
		gear int
	}{1: {domain.RarityCommon, 0}, 3: {domain.RarityCommon, 0}, 4: {domain.RarityRare, 0}, 5: {domain.RarityRare, 1},
		7: {domain.RarityLegendary, 1}, 9: {domain.RarityLegendary, 2}}
	for tier, w := range want {
		c := PveTierCaptain(tier, "x", 50)
		if c.Rarity != w.r || len(c.Equipment) != w.gear || c.TemplateID != NpcCaptainTemplate {
			t.Errorf("palier %d : %s, %d pièces (%v)", tier, c.Rarity, len(c.Equipment), c.Equipment)
		}
	}
	bare := PveTierCaptain(4, "x", 50)
	geared := PveTierCaptain(5, "x", 50) // même rareté, + arme
	if ComputeCaptainStats(&geared).Total.Atk <= ComputeCaptainStats(&bare).Total.Atk {
		t.Error("l'arme du PNJ ne compte pas dans son attaque")
	}
	for tier := 1; tier <= PveTierCount(); tier++ {
		if r := GetPveTier(tier).CaptainRarity; r == domain.RarityUltra {
			t.Errorf("palier %d : capitaine UL", tier)
		}
	}
}

// Les cibles de la mer ont le capitaine de leur palier.
func TestSeaTargetsHaveTierCaptains(t *testing.T) {
	loadNpcCaptainConfigs(t)
	for _, tg := range GetSeaPveTargets(uuid.New(), uuid.New(), nil) {
		if tg.Elite != "" {
			continue // élites : capitaine de la semaine (pve_elites_sim_test.go)
		}
		tc := GetPveTier(tg.Tier)
		if tg.Captain.Rarity != tc.CaptainRarity || len(tg.Captain.Equipment) != len(tc.CaptainGear) {
			t.Fatalf("palier %d : capitaine %s %v", tg.Tier, tg.Captain.Rarity, tg.Captain.Equipment)
		}
		if tg.Captain.Level < tc.CaptainLevelMin || tg.Captain.Level > tc.CaptainLevelMax {
			t.Errorf("palier %d : niveau %d hors de %d-%d", tg.Tier, tg.Captain.Level, tc.CaptainLevelMin, tc.CaptainLevelMax)
		}
	}
}

// Boss : l'attaque commence par le duel ; un bon capitaine le gagne et tape
// plus fort, sans capitaine on perd le duel mais on ne perd rien d'autre.
func TestBossDuel(t *testing.T) {
	loadNpcCaptainConfigs(t)
	boss := NewNpcCaptain(uuid.New(), "Boss", domain.RarityLegendary, 80, []string{"eq_common_weapon", "eq_common_necklace"})
	setup := BossSetup{Ship: "manowar", Morale: 50}
	ul := &domain.Captain{ID: uuid.New(), TemplateID: "storm_king", Rarity: domain.RarityUltra, Level: 80, Stars: 5}

	base := EstimateBossDamage(ptrFleet(pvePlayerFleet("galleon", "galleon", "galleon")), ul, setup)
	setup.Captain = &boss
	f := pvePlayerFleet("galleon", "galleon", "galleon")
	res, _ := SimulateBossAttack(&f, ul, setup, 1e12, nil)
	if res.Duel == nil || res.Duel.Score <= 0.5 || res.Duel.DamageBonusA <= 0 {
		t.Fatalf("duel UL 80 contre le boss : %+v", res.Duel)
	}
	if won := EstimateBossDamage(ptrFleet(pvePlayerFleet("galleon", "galleon", "galleon")), ul, setup); won <= base {
		t.Errorf("duel gagné : %.0f dégâts, sans duel %.0f", won, base)
	}
	f2 := pvePlayerFleet("galleon", "galleon", "galleon")
	res2, dmg := SimulateBossAttack(&f2, nil, setup, 1e12, nil)
	if res2.Duel == nil || res2.Duel.Score != 0 || dmg <= 0 {
		t.Errorf("sans capitaine : duel %+v, dégâts %.0f", res2.Duel, dmg)
	}
}

func ptrFleet(f domain.Fleet) *domain.Fleet { return &f }
