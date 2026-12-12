package game

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Les effets qui réduisent (durée, coût, pertes, pénalité) doivent s'afficher
// en « -x % » : le serveur les applique en x(1 - v).
func TestTechEffectSigns(t *testing.T) {
	b, err := os.ReadFile("resources/data/tech.json")
	if err != nil {
		t.Fatal(err)
	}
	var root CTechRoot
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]CTechnology{root.Economy, root.Naval, root.Combat, root.Logistics} {
		for _, tech := range list {
			for k, v := range tech.Effects {
				if _, ok := techEffectNames[k]; !ok {
					t.Errorf("%s : effet %q sans libellé", tech.ID, k)
				}
				got := formatTechEffect(k, v)
				wantMinus := techReducingEffects[k]
				if wantMinus && !strings.Contains(got, " -") {
					t.Errorf("%s : %q devrait être en -x %%", tech.ID, got)
				}
				if !wantMinus && !strings.Contains(got, " +") {
					t.Errorf("%s : %q devrait être en +x", tech.ID, got)
				}
			}
		}
	}
	if got := formatTechEffect("research_reduce", 0.03); got != "Temps de recherche -3 %" {
		t.Errorf("got %q", got)
	}
}

func TestTechResearchDuration(t *testing.T) {
	root := CTechRoot{Logistics: []CTechnology{
		{ID: "a", Effects: map[string]float64{"research_reduce": 0.03}},
		{ID: "b", Effects: map[string]float64{"research_reduce": 0.05}},
	}}
	// 8 % de technos + Académie 10 (5 x 0,75 %) = 11,75 %
	r := techResearchReduction(root, []string{"a", "b"}, 10)
	if r < 0.1174 || r > 0.1176 {
		t.Fatalf("réduction %v", r)
	}
	if d := techResearchDuration(10000, r); d != 8825 {
		t.Fatalf("durée %d", d)
	}
	// plafond 90 %
	if r := techResearchReduction(root, []string{"a", "b"}, 200); r != 0.9 {
		t.Fatalf("plafond %v", r)
	}
}
