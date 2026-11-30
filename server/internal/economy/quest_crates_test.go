package economy

import "testing"

func loadQuestCrateConfigs(t *testing.T) {
	t.Helper()
	if err := LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadItemsConfig("../../configs/items.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadQuestConfig("../../configs/quests.json"); err != nil {
		t.Fatal(err)
	}
}

func TestResourceCrateGrantsFor(t *testing.T) {
	loadQuestCrateConfigs(t)
	cases := []struct {
		amount float64
		want   map[string]float64
	}{
		{20, map[string]float64{"crate_wood_100": 1}},
		{520, map[string]float64{"crate_wood_500": 1, "crate_wood_100": 1}},
		{2550, map[string]float64{"crate_wood_1k": 2, "crate_wood_500": 1, "crate_wood_100": 1}},
		{0, map[string]float64{}},
	}
	for _, c := range cases {
		got := map[string]float64{}
		for _, g := range ResourceCrateGrantsFor("wood", c.amount) {
			got[g.Item] += g.Qty
		}
		if len(got) != len(c.want) {
			t.Fatalf("%v : got %v, want %v", c.amount, got, c.want)
		}
		for k, v := range c.want {
			if got[k] != v {
				t.Fatalf("%v : got %v, want %v", c.amount, got, c.want)
			}
		}
	}
}

func TestEveryResourceQuestGivesCrates(t *testing.T) {
	loadQuestCrateConfigs(t)
	amount := func(gs []Grant, res string) float64 {
		total := 0.0
		for _, g := range gs {
			if d, ok := GetItemDef(g.Item); ok && d.Resource != nil && d.Resource.Resource == res {
				total += d.Resource.Amount * g.Qty
			}
		}
		return total
	}
	for _, d := range QuestDefs() {
		r := d.Reward
		for _, x := range []struct {
			res string
			v   float64
		}{{"wood", r.Wood}, {"stone", r.Stone}, {"gold", r.Gold}, {"rum", r.Rum}} {
			got := amount(d.CrateBonus, x.res)
			if x.v == 0 && got != 0 || x.v > 0 && (got < x.v*0.5 || got > x.v*0.5+100) {
				t.Fatalf("quest %s %s: reward %v, crates %v", d.ID, x.res, x.v, got)
			}
			if got > 0 && amount(d.Reward.Items, x.res) != got {
				t.Fatalf("quest %s: crates missing from Reward.Items", d.ID)
			}
		}
	}
}
