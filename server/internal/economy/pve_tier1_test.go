package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

// « Premier sang » : un débutant avec un seul sloop doit battre un tier 1.
func TestTier1BeatableWithOneSloop(t *testing.T) {
	npc := GenerateNpcFleet(1, "t")
	if len(npc.Ships) != 1 || npc.Ships[0].Type != "sloop" {
		t.Fatalf("tier 1 attendu : 1 sloop, obtenu %+v", npc.Ships)
	}
	wins := 0
	const n = 200
	for i := 0; i < n; i++ {
		a := pvePlayerFleet("sloop") // le premier sloop d'un débutant, sans milice
		for i := range a.Ships {
			a.Ships[i].MilitiaWarriors, a.Ships[i].MilitiaArchers, a.Ships[i].MilitiaGunners = 0, 0, 0
		}
		b := GenerateNpcFleet(1, "x")
		capB := &domain.Captain{ID: uuid.New(), Level: 5, TemplateID: "npc_captain"}
		e := ComputeEngagementMorale(a, b, nil, capB)
		r, err := ExecuteNavalCombat(&a, &b, nil, capB, e, int64(i))
		if err != nil {
			t.Fatal(err)
		}
		if r.Winner == "fleet_a" {
			wins++
		}
	}
	if wins < n*3/4 {
		t.Errorf("1 sloop contre tier 1 : %d/%d victoires, attendu au moins 75 %%", wins, n)
	}
}
