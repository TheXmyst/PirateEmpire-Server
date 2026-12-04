package economy

import (
	"math"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestHalfRoundsDown(t *testing.T) {
	for _, c := range []struct{ in, want float64 }{
		{0.15, 0.07}, {0.10, 0.05}, {0.063, 0.03}, {0.29, 0.14}, {0.01, 0}, {0, 0},
	} {
		if got := halfPct(c.in); !near(got, c.want) {
			t.Errorf("halfPct(%v) = %v, want %v", c.in, got, c.want)
		}
	}
	for in, want := range map[int]int{5: 2, 10: 5, 1: 0, 0: 0, 25: 12} {
		if got := halfInt(in); got != want {
			t.Errorf("halfInt(%d) = %d, want %d", in, got, want)
		}
	}
}

// fleetWith : flotte de navires ; captains[i] (ou nil) sur le navire i.
func fleetWith(captains ...*domain.Captain) (*domain.Fleet, []domain.Captain) {
	f := &domain.Fleet{ID: uuid.New()}
	var all []domain.Captain
	for _, c := range captains {
		s := domain.Ship{ID: uuid.New(), FleetID: &f.ID, Type: "sloop", State: "Docked"}
		if c != nil {
			c.ID = uuid.New()
			c.AssignedShipID = &s.ID
			s.CaptainID = &c.ID
			all = append(all, *c)
		}
		f.Ships = append(f.Ships, s)
	}
	f.FlagshipShipID = &f.Ships[0].ID
	return f, all
}

func TestSecondsAddHalfTheirEffects(t *testing.T) {
	speed := &domain.Captain{Level: 80, SkillID: "fleet_speed_bonus"} // +10 %
	loot := &domain.Captain{Level: 80, SkillID: "loot_bonus"}         // +22 %
	dep := &domain.Captain{Level: 80, SkillID: "departure_morale_bonus"}
	f, caps := fleetWith(speed, loot, dep)

	cmd := FleetCaptain(f, caps)
	if cmd == nil || cmd.SkillID != "fleet_speed_bonus" || len(cmd.Seconds) != 2 {
		t.Fatalf("FleetCaptain = %+v", cmd)
	}
	e := ComputeCaptainEffects(cmd)
	if !near(e.SpeedPct, 0.10) {
		t.Errorf("vitesse amiral = %v, want 0.10 (entière)", e.SpeedPct)
	}
	if !near(e.LootPct, 0.11) {
		t.Errorf("butin second = %v, want 0.11 (moitié de 22 %%)", e.LootPct)
	}
	if e.DepartureMorale != 5 {
		t.Errorf("moral au départ second = %d, want 5 (moitié de 10)", e.DepartureMorale)
	}
	// Seul, le capitaine garde ses effets à 100 %.
	if solo := ComputeCaptainEffects(&caps[1]); !near(solo.LootPct, 0.22) {
		t.Errorf("effets d'un capitaine seul modifiés : %v", solo.LootPct)
	}
}

func TestSecondsDoNotShareAllOrNothingEffects(t *testing.T) {
	amiral := &domain.Captain{Level: 1, SkillID: "small_loot_bonus"}
	storm := &domain.Captain{Level: 1, SkillID: "ul_storm_king"}
	flag := &domain.Captain{Level: 80, SkillID: "flagship_damage_bonus"}
	f, caps := fleetWith(amiral, storm, flag)
	e := ComputeCaptainEffects(FleetCaptain(f, caps))
	if e.WindNeverUnfavorable || e.NoSeaDecay {
		t.Error("effet tout-ou-rien transmis par un second")
	}
	if e.FlagshipDamagePct != 0 {
		t.Error("bonus du navire amiral transmis par un second")
	}
	if !near(e.SpeedPct, 0.07) { // 15 % -> 7 %
		t.Errorf("vitesse du second = %v, want 0.07", e.SpeedPct)
	}
}

func TestSecondsRespectCaps(t *testing.T) {
	g := func() *domain.Captain {
		return &domain.Captain{Level: 80, SkillID: "ul_ghost_admiral", Stars: 5, Rarity: "ultra"}
	}
	low := func() *domain.Captain { return &domain.Captain{Level: 80, SkillID: "low_morale_decay_slowdown"} }
	f, caps := fleetWith(g(), g(), g())
	e := ComputeCaptainEffects(FleetCaptain(f, caps))
	if e.DamageTakenReduction > maxDamageTakenBonus+1e-9 {
		t.Errorf("réduction de dégâts %v au-dessus du plafond", e.DamageTakenReduction)
	}
	if e.MoraleFloor != 70 { // plancher : la plus haute valeur, pas la somme
		t.Errorf("moral plancher = %d, want 70", e.MoraleFloor)
	}
	f, caps = fleetWith(low(), low(), low())
	if r := ComputeCaptainEffects(FleetCaptain(f, caps)).LowMoraleDecayReduction; r > maxStackedReduction+1e-9 {
		t.Errorf("réduction de baisse du moral %v au-dessus de %v", r, maxStackedReduction)
	}
}

func TestFlagshipFix(t *testing.T) {
	c := &domain.Captain{Level: 1, SkillID: "cargo_bonus"}
	f, _ := fleetWith(nil, c) // amiral enregistré sans capitaine, le 2e en a un
	want, fix := FlagshipFix(f)
	if !fix || want == nil || *want != f.Ships[1].ID {
		t.Errorf("FlagshipFix = %v %v, want le navire avec capitaine", want, fix)
	}
	f.FlagshipShipID = &f.Ships[1].ID
	if _, fix := FlagshipFix(f); fix {
		t.Error("rien à corriger, mais FlagshipFix demande un changement")
	}
	empty := &domain.Fleet{FlagshipShipID: &f.Ships[0].ID}
	if want, fix := FlagshipFix(empty); !fix || want != nil {
		t.Error("une flotte vide doit perdre son amiral")
	}
}
