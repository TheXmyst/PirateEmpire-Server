package economy

import (
	"math/rand"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

func avgDuel(a, b *domain.Captain, n int) (score, wins float64) {
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < n; i++ {
		r := RunCaptainDuel(a, b, rng)
		score += r.Score
		if r.Score > 0.5 {
			wins++
		}
	}
	return score / float64(n), wins / float64(n)
}

func cpt(tpl string, r domain.CaptainRarity, lvl int) *domain.Captain {
	return &domain.Captain{TemplateID: tpl, Name: tpl, Rarity: r, Level: lvl}
}

// Mêmes résultats que les simulations du plan des stats (à ±3 points).
func TestDuelMatchesStatsPlan(t *testing.T) {
	loadGearConfigs(t)
	cases := []struct {
		name     string
		a, b     *domain.Captain
		min, max float64
	}{
		{"Rare 40 contre Commun 40", cpt("sailor_john", domain.RarityRare, 40), cpt("old_salt", domain.RarityCommon, 40), 0.64, 0.72},
		{"UL 40 contre Commun 40", cpt("abyss_merchant", domain.RarityUltra, 40), cpt("old_salt", domain.RarityCommon, 40), 0.88, 0.96},
		{"miroir", cpt("old_salt", domain.RarityCommon, 40), cpt("old_salt", domain.RarityCommon, 40), 0.47, 0.53},
	}
	for _, c := range cases {
		s, _ := avgDuel(c.a, c.b, 2000)
		if s < c.min || s > c.max {
			t.Errorf("%s : score moyen %.3f hors de [%.2f ; %.2f]", c.name, s, c.min, c.max)
		}
	}
}

func TestDuelWithoutCaptain(t *testing.T) {
	loadGearConfigs(t)
	a := cpt("sailor_john", domain.RarityCommon, 1)
	rng := rand.New(rand.NewSource(1))
	if r := RunCaptainDuel(a, nil, rng); r.Score != 1 || r.DamageBonusA != 0.25 || r.DamageBonusB != 0 {
		t.Fatalf("contre personne : %+v", r)
	}
	if r := RunCaptainDuel(nil, a, rng); r.Score != 0 || r.DamageBonusB != 0.25 {
		t.Fatalf("sans capitaine : %+v", r)
	}
	if r := RunCaptainDuel(nil, nil, rng); r.Score != 0.5 || r.DamageBonusA != 0 || r.DamageBonusB != 0 {
		t.Fatalf("personne : %+v", r)
	}
}

func TestDuelRoundsAndBonus(t *testing.T) {
	loadGearConfigs(t)
	r := RunCaptainDuel(cpt("sailor_john", domain.RarityRare, 40), cpt("old_salt", domain.RarityCommon, 40), rand.New(rand.NewSource(3)))
	if len(r.Rounds) == 0 || len(r.Rounds) > 5 {
		t.Fatalf("manches : %d", len(r.Rounds))
	}
	a, b := DuelDamageBonus(0.7, GetDuelConfig())
	if a != 0.1 || b != 0 {
		t.Fatalf("bonus pour 70 %% : %v %v", a, b)
	}
	a, b = DuelDamageBonus(0.2, GetDuelConfig())
	if a != 0 || b != 0.15 {
		t.Fatalf("bonus pour 20 %% : %v %v", a, b)
	}
}

func TestDuelSecondsAddHalf(t *testing.T) {
	loadGearConfigs(t)
	adm := cpt("sailor_john", domain.RarityCommon, 1)
	alone := DuelStats(adm)
	adm.Seconds = []domain.Captain{*cpt("old_salt", domain.RarityCommon, 1)}
	with := DuelStats(adm)
	if with.HP != alone.HP+200 || with.Atk != alone.Atk+20 {
		t.Fatalf("second à 50 %% : %+v -> %+v", alone, with)
	}
}

// La bataille joue le duel et applique le bonus de dégâts du gagnant.
func TestNavalCombatAppliesDuel(t *testing.T) {
	loadGearConfigs(t)
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	a := pvePlayerFleet("frigate")
	b := pvePlayerFleet("frigate")
	capA := cpt("abyss_merchant", domain.RarityUltra, 60)
	e := ComputeEngagementMorale(a, b, capA, nil)
	r, err := ExecuteNavalCombat(&a, &b, capA, nil, e, 11)
	if err != nil {
		t.Fatal(err)
	}
	if r.Duel == nil || r.Duel.Score != 1 || r.Duel.DamageBonusA != 0.25 {
		t.Fatalf("duel contre une flotte sans capitaine : %+v", r.Duel)
	}
	if len(r.Rounds) == 0 || len(r.Rounds[0].Attacks) == 0 {
		t.Fatal("aucune attaque")
	}
	for _, att := range r.Rounds[0].Attacks {
		isA := att.AttackerID == a.Ships[0].ID
		if isA && att.CaptainBonus < 1.25 {
			t.Fatalf("bonus du duel absent : x%.2f", att.CaptainBonus)
		}
		if !isA && att.CaptainBonus != 1 {
			t.Fatalf("la flotte B ne doit rien gagner : x%.2f", att.CaptainBonus)
		}
	}
	if d := r.ToDTO().Duel; d == nil || d.Mirror().Score != 0 || d.Mirror().DamageBonusB != 0.25 {
		t.Fatalf("rapport du duel / vue défense : %+v", d)
	}
}
