package economy

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestTechTiers : chaque palier s'ouvre au même niveau d'Académie et d'HdV
// dans tous les onglets, et les paliers vont jusqu'à l'Académie 30 (niveau
// max des bâtiments). Un palier plus haut coûte et dure plus que le précédent.
func TestTechTiers(t *testing.T) {
	data, err := os.ReadFile("../../configs/tech.json")
	if err != nil {
		t.Fatal(err)
	}
	var trees map[string][]Technology
	if err := json.Unmarshal(data, &trees); err != nil {
		t.Fatal(err)
	}
	wantAcad := map[int]int{1: 1, 2: 6, 3: 10, 4: 15, 5: 20, 6: 25, 7: 30}
	seen := map[string]bool{}
	for tree, list := range trees {
		perTier := map[int]Technology{}
		for _, tc := range list {
			if seen[tc.ID] {
				t.Errorf("techno %q en double", tc.ID)
			}
			seen[tc.ID] = true
			want, ok := wantAcad[tc.Tier]
			if !ok {
				t.Errorf("%s : palier %d inconnu", tc.ID, tc.Tier)
				continue
			}
			if tc.ReqAcad != want {
				t.Errorf("%s (palier %d) : Académie %d, attendu %d", tc.ID, tc.Tier, tc.ReqAcad, want)
			}
			if tc.Tier > 1 && tc.ReqTH != want {
				t.Errorf("%s (palier %d) : HdV %d, attendu %d", tc.ID, tc.Tier, tc.ReqTH, want)
			}
			perTier[tc.Tier] = tc
		}
		for tier := 2; tier <= 7; tier++ {
			prev, ok1 := perTier[tier-1]
			cur, ok2 := perTier[tier]
			if !ok1 || !ok2 {
				t.Errorf("onglet %s : palier %d ou %d vide", tree, tier-1, tier)
				continue
			}
			if cur.TimeSec <= prev.TimeSec || cur.Cost.Gold <= prev.Cost.Gold {
				t.Errorf("onglet %s : le palier %d ne coûte/dure pas plus que le %d", tree, tier, tier-1)
			}
		}
	}
}

// TestTechClientCopy : le client lit sa propre copie de tech.json (arbre de
// l'Académie) ; elle doit rester identique à celle du serveur.
func TestTechClientCopy(t *testing.T) {
	read := func(p string) any {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if !reflect.DeepEqual(read("../../configs/tech.json"), read("../../../client/internal/game/resources/data/tech.json")) {
		t.Error("client/internal/game/resources/data/tech.json diffère de server/configs/tech.json")
	}
}
