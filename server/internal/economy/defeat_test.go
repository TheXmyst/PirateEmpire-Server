package economy

import (
	"math/rand"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

func defeatFleet(n int) *domain.Fleet {
	f := &domain.Fleet{ID: uuid.New()}
	for i := 0; i < n; i++ {
		f.Ships = append(f.Ships, domain.Ship{ID: uuid.New(), Type: "sloop", MilitiaWarriors: 10, MilitiaArchers: 5, MilitiaGunners: 5})
	}
	return f
}

func TestDefeatSinkChance(t *testing.T) {
	if p := PvpLossRules.SinkChance(0); p != 0.30 {
		t.Errorf("PvP, défaite serrée : %v, attendu 0.30", p)
	}
	if p := PvpLossRules.SinkChance(1); p < 0.899 || p > 0.901 {
		t.Errorf("PvP, raclée : %v, attendu 0.90", p)
	}
	pve := PveLossRules()
	if p := pve.SinkChance(0); p < 0.099 || p > 0.101 {
		t.Errorf("PvE, défaite serrée : %v, attendu 0.10", p)
	}
	if p := pve.SinkChance(1); p < 0.499 || p > 0.501 {
		t.Errorf("PvE, raclée : %v, attendu 0.50", p)
	}
}

func TestResolveFleetLossesDefeat(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	sunk, total := 0, 0
	for i := 0; i < 400; i++ {
		f := defeatFleet(5)
		res := &CombatResult{Winner: "fleet_b", EnemyHealthLeftA: 0.5} // p = 60 %
		l := ResolveFleetLosses(res, f, rng, PvpLossRules)
		if l.MilitiaLost != 100 {
			t.Fatalf("milice perdue %d, attendu 100", l.MilitiaLost)
		}
		gone := map[uuid.UUID]bool{}
		for _, id := range l.Sunk {
			gone[id] = true
		}
		for _, s := range f.Ships {
			if !gone[s.ID] && s.MilitiaWarriors+s.MilitiaArchers+s.MilitiaGunners != 0 {
				t.Fatal("un survivant garde sa milice")
			}
		}
		sunk += len(l.Sunk)
		total += 5
	}
	if r := float64(sunk) / float64(total); r < 0.55 || r > 0.65 {
		t.Errorf("taux de naufrage %.2f, attendu ~0.60", r)
	}
}

func TestResolveFleetLossesVictoryUnchanged(t *testing.T) {
	f := defeatFleet(2)
	res := &CombatResult{Winner: "fleet_a", ShipsDestroyedA: []uuid.UUID{f.Ships[0].ID}}
	l := ResolveFleetLosses(res, f, rand.New(rand.NewSource(1)), PvpLossRules)
	if len(l.Sunk) != 1 || l.Sunk[0] != f.Ships[0].ID || l.MilitiaLost != 20 {
		t.Errorf("victoire : %+v", l)
	}
	if f.Ships[1].MilitiaWarriors != 10 {
		t.Error("victoire : la milice du survivant ne doit pas bouger")
	}
}

func TestCaptainInjuryDurationInfirmary(t *testing.T) {
	if d := CaptainInjuryDuration(domain.RarityRare, 0); d != 2*time.Hour {
		t.Errorf("rare sans infirmerie : %v", d)
	}
	if d := CaptainInjuryDuration(domain.RarityRare, 10); d != 84*time.Minute {
		t.Errorf("rare infirmerie 10 : %v, attendu 1h24", d)
	}
	if d := CaptainInjuryDuration(domain.RarityRare, 30); d != 48*time.Minute {
		t.Errorf("rare infirmerie 30 (plafond -60 %%) : %v", d)
	}
}

func TestEnemyHealthLeft(t *testing.T) {
	a := pvePlayerFleet("sloop", "sloop")
	b := GenerateNpcFleet(2, "b")
	e := ComputeEngagementMorale(a, b, nil, nil)
	r, err := ExecuteNavalCombat(&a, &b, nil, nil, e, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Winner == "fleet_b" && (r.EnemyHealthLeftA <= 0 || r.EnemyHealthLeftA > 1) {
		t.Errorf("intensité hors bornes : %v", r.EnemyHealthLeftA)
	}
}

func TestCapLootToHold(t *testing.T) {
	loot := map[domain.ResourceType]float64{domain.Gold: 1000, domain.Wood: 500, domain.CaptainTicket: 1}
	left := CapLootToHold(loot, 500)
	if loot[domain.Gold] != 333 || loot[domain.Wood] != 166 || loot[domain.CaptainTicket] != 1 {
		t.Errorf("butin plafonné : %v", loot)
	}
	if left != 1001 {
		t.Errorf("laissé sur place : %v, attendu 1001", left)
	}
	small := map[domain.ResourceType]float64{domain.Gold: 100}
	if CapLootToHold(small, 500) != 0 || small[domain.Gold] != 100 {
		t.Error("butin sous la capacité : ne doit pas bouger")
	}
}

func TestOverloadAndLootRoom(t *testing.T) {
	f := &domain.Fleet{Ships: []domain.Ship{{ID: uuid.New(), Type: "sloop"}}}
	capa := ShipCargoCapacity("sloop")
	for _, c := range []struct {
		load int
		want float64
	}{{0, capa}, {100, capa}, {125, capa * 1.25}, {150, capa * 1.5}, {999, capa * 1.5}} {
		f.LoadPct = c.load
		if got := LootRoom(f, 0); got != c.want {
			t.Errorf("chargement %d : place %v, attendu %v", c.load, got, c.want)
		}
	}
	for _, c := range []struct {
		fill float64
		want float64
	}{{1.0, 1}, {1.25, 0.6}, {1.5, 0.2}, {2, 0.2}, {0.5, 1}} {
		f.Cargo = map[domain.ResourceType]float64{domain.Gold: capa * c.fill}
		if got := OverloadSpeedFactor(f, 0); got < c.want-1e-9 || got > c.want+1e-9 {
			t.Errorf("cale à %.0f %% : vitesse x%v, attendu x%v", c.fill*100, got, c.want)
		}
	}
}
