package economy

import (
	"testing"

	"github.com/google/uuid"
)

// Le rapport de combat contient de quoi rejouer le combat en animation
// (client combat_anim.go) : les navires des deux camps, chaque tir avec ses
// dégâts réels, et la somme des dégâts par navire colle avec les coulés.
func TestCombatReplayData(t *testing.T) {
	a := pvePlayerFleet("frigate", "brigantine", "sloop")
	b := pvePlayerFleet("sloop", "sloop")
	e := ComputeEngagementMorale(a, b, nil, nil)
	r, err := ExecuteNavalCombat(&a, &b, nil, nil, e, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Ships) != 5 {
		t.Fatalf("navires engagés : %d, attendu 5", len(r.Ships))
	}
	hp := map[uuid.UUID]float64{}
	sides := map[string]int{}
	for _, s := range r.Ships {
		sides[s.Side]++
		if s.HP <= 0 || s.MaxHP < s.HP || s.Type == "" {
			t.Fatalf("navire mal rempli : %+v", s)
		}
		hp[s.ID] = s.HP
	}
	if sides["a"] != 3 || sides["b"] != 2 {
		t.Fatalf("camps : %v", sides)
	}
	for _, round := range r.Rounds {
		for _, at := range round.Attacks {
			if _, ok := hp[at.AttackerID]; !ok {
				t.Fatalf("tireur inconnu %s", at.AttackerID)
			}
			hp[at.TargetID] -= at.DamageTaken
		}
	}
	for _, id := range append(r.ShipsDestroyedA, r.ShipsDestroyedB...) {
		if hp[id] > 0.01 {
			t.Fatalf("navire coulé avec %.1f PV restants selon les tirs", hp[id])
		}
	}
	d := r.ToDTO()
	if len(d.Ships) != 5 || d.Ships[0].ID == "" {
		t.Fatalf("DTO sans navires")
	}
}

func TestBossReplayData(t *testing.T) {
	f := pvePlayerFleet("frigate", "sloop")
	r, dmg := SimulateBossAttack(&f, nil, BossSetup{Ship: "manowar", Morale: 100}, 1e9, nil)
	if dmg <= 0 || len(r.Ships) != 3 || r.Ships[2].Side != "b" || r.Ships[2].Type != "manowar" {
		t.Fatalf("boss : dégâts %.0f, navires %+v", dmg, r.Ships)
	}
}
