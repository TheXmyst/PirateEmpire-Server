package economy

import (
	"testing"

	"github.com/google/uuid"
)

func oddsTarget(tier int) *PveTarget {
	tc := GetPveTier(tier)
	t := &PveTarget{ID: uuid.New(), Tier: tier}
	t.Captain.ID = uuid.New()
	t.Captain.Level = tc.CaptainLevelMin
	t.Captain.TemplateID = "npc_captain"
	return t
}

func TestPveOddsRating(t *testing.T) {
	for pct, want := range map[int]string{100: "safe", 80: "safe", 79: "close", 30: "close", 29: "suicide", 0: "suicide"} {
		if got := PveOddsRating(pct); got != want {
			t.Errorf("%d %% : %s, attendu %s", pct, got, want)
		}
	}
}

func TestEstimatePveOdds(t *testing.T) {
	brigs := pvePlayerFleet("brigantine", "brigantine", "brigantine")
	sloops := pvePlayerFleet("sloop", "sloop", "sloop")
	o := EstimatePveOdds(&brigs, nil, oddsTarget(2), 0)
	if o.Rating != "safe" {
		t.Errorf("3 brigantins contre le palier 2 : %d %% (%s), attendu sûr", o.WinPct, o.Rating)
	}
	if o.TierLabel != "Chasseurs" || len(o.Ships) != 2 || o.TicketPct != 20 || o.SinkMinPct != 10 || o.SinkMaxPct != 50 {
		t.Errorf("infos du palier 2 : %+v", o)
	}
	if o.MilitiaAtRisk != 300 {
		t.Errorf("milice en jeu : %d, attendu 300", o.MilitiaAtRisk)
	}
	if o2 := EstimatePveOdds(&sloops, nil, oddsTarget(2), 0); o2.Rating != "suicide" {
		t.Errorf("3 sloops contre le palier 2 : %d %% (%s), attendu suicide", o2.WinPct, o2.Rating)
	}
	// L'estimation ne touche pas à la flotte.
	if brigs.Ships[0].Health != brigs.Ships[0].MaxHealth || brigs.Ships[0].MilitiaWarriors == 0 {
		t.Error("la flotte a été modifiée par l'estimation")
	}
	// Mêmes graines : même résultat.
	if again := EstimatePveOdds(&brigs, nil, oddsTarget(2), 0); again.WinPct != o.WinPct {
		t.Errorf("estimation instable : %d puis %d", o.WinPct, again.WinPct)
	}
}

func TestPveOddsAfterDailyCap(t *testing.T) {
	brigs := pvePlayerFleet("brigantine", "brigantine", "brigantine")
	o := EstimatePveOdds(&brigs, nil, oddsTarget(2), 5)
	if o.RewardPct != 25 || o.Loot["gold"] != 375 || o.TicketPct != 5 || o.WinsToday != 5 || o.DailyFull != 5 {
		t.Errorf("après 5 victoires : %+v", o)
	}
	if o4 := EstimatePveOdds(&brigs, nil, oddsTarget(2), 4); o4.RewardPct != 100 || o4.Loot["gold"] != 1500 {
		t.Errorf("4e victoire : %+v", o4)
	}
}
