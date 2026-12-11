package economy

import "testing"

func loadItemsTestConfig(t *testing.T) {
	t.Helper()
	if err := LoadItemsConfig("../../configs/items.json"); err != nil {
		t.Fatalf("items.json: %v", err)
	}
}

func TestItemsConfigLoads(t *testing.T) {
	loadItemsTestConfig(t)
	if FreeFinishSeconds() != 300 {
		t.Errorf("fin gratuite : %d s, attendu 300", FreeFinishSeconds())
	}
	d, ok := GetItemDef("speed_1h")
	if !ok || d.Speedup.Seconds != 3600 || d.Speedup.Scope != SpeedupScopeAny {
		t.Errorf("speed_1h : %+v", d)
	}
	for _, g := range StartingItems() {
		if _, ok := GetItemDef(g.Item); !ok {
			t.Errorf("objet de départ inconnu : %s", g.Item)
		}
	}
}

func TestItemsConfigRejectsMistakes(t *testing.T) {
	bad := []string{
		`{"items":[{"id":"a","category":"speedup","speedup":{"seconds":60,"scope":"nope"}}]}`,
		`{"items":[{"id":"a","category":"chest","chest":{"loot":"missing"}}]}`,
		`{"items":[{"id":"a","category":"resource","resource":{"resource":"wood","amount":1}},{"id":"a","category":"resource","resource":{"resource":"wood","amount":1}}]}`,
		`{"items":[{"id":"c","category":"chest","chest":{"loot":"t"}}],"loot_tables":{"t":{"brackets":[{"max_townhall":30,"grants":[{"item":"ghost","qty":1}]}]}}}`,
	}
	for i, js := range bad {
		if err := LoadItemsConfigData([]byte(js)); err == nil {
			t.Errorf("cas %d : erreur attendue", i)
		}
	}
	loadItemsTestConfig(t) // remettre le vrai catalogue
}

func TestSpeedupAllowed(t *testing.T) {
	loadItemsTestConfig(t)
	any, _ := GetItemDef("speed_5min")
	build, _ := GetItemDef("speed_build_5min")
	research, _ := GetItemDef("speed_research_5min")
	crate, _ := GetItemDef("crate_wood_1k")
	ship, _ := GetItemDef("speed_ship_10min")
	heal, _ := GetItemDef("speed_heal_30min")
	cases := []struct {
		d     ItemDef
		timer string
		want  bool
	}{
		{any, TimerShip, true},
		{build, TimerBuilding, true},
		{build, TimerResearch, false},
		{research, TimerResearch, true},
		{research, TimerMilitia, false},
		{crate, TimerBuilding, false},
		{any, TimerHeal, true},
		{ship, TimerShip, true},
		{ship, TimerBuilding, false},
		{heal, TimerHeal, true},
		{heal, TimerShip, false},
		{build, TimerHeal, false},
	}
	for _, c := range cases {
		if got := SpeedupAllowed(c.d, c.timer); got != c.want {
			t.Errorf("%s sur %s : %v, attendu %v", c.d.ID, c.timer, got, c.want)
		}
	}
}

func TestSpeedupGrantsFor(t *testing.T) {
	loadItemsTestConfig(t)
	// 9 h 12 min en construction : 1 x 5 h + 2 x 2 h + 1 x 10 min (+ 2 min
	// arrondies à rien). Le 8 h (retiré) n'est plus distribué.
	gs := SpeedupGrantsFor(9*3600+12*60, SpeedupScopeBuilding)
	want := map[string]float64{"speed_build_5h": 1, "speed_build_2h": 2, "speed_build_10min": 1}
	if len(gs) != len(want) {
		t.Fatalf("obtenu %+v", gs)
	}
	for _, g := range gs {
		if want[g.Item] != g.Qty {
			t.Errorf("obtenu %+v, attendu %v", gs, want)
		}
	}
	// 3 min : arrondi à un objet de 5 min
	if gs := SpeedupGrantsFor(180, SpeedupScopeBuilding); len(gs) != 1 || gs[0].Item != "speed_build_5min" {
		t.Errorf("3 min : %+v", gs)
	}
}

func TestPlanSpeedups(t *testing.T) {
	stock := []SpeedupStock{
		{ItemID: "any_1h", Seconds: 3600, Scope: SpeedupScopeAny, Qty: 5},
		{ItemID: "any_5m", Seconds: 300, Scope: SpeedupScopeAny, Qty: 10},
		{ItemID: "b_1h", Seconds: 3600, Scope: SpeedupScopeBuilding, Qty: 1},
		{ItemID: "b_5m", Seconds: 300, Scope: SpeedupScopeBuilding, Qty: 2},
	}
	// 2 h 12 min : le spécialisé d'abord (1 h + 2 x 5 min), puis 1 h universel,
	// et il reste 2 min : le plus petit qui couvre = 5 min universel.
	plan := PlanSpeedups(2*3600+12*60, stock)
	want := map[string]int{"b_1h": 1, "b_5m": 2, "any_1h": 1, "any_5m": 1}
	if len(plan) != len(want) {
		t.Fatalf("plan %v, attendu %v", plan, want)
	}
	for k, v := range want {
		if plan[k] != v {
			t.Errorf("plan %v, attendu %v", plan, want)
		}
	}
	// Stock insuffisant : on utilise tout ce qui sert.
	small := []SpeedupStock{{ItemID: "any_5m", Seconds: 300, Scope: SpeedupScopeAny, Qty: 2}}
	if p := PlanSpeedups(3600, small); p["any_5m"] != 2 {
		t.Errorf("stock insuffisant : %v", p)
	}
	if p := PlanSpeedups(0, stock); len(p) != 0 {
		t.Errorf("rien à accélérer : %v", p)
	}
}

func TestOpenChestBrackets(t *testing.T) {
	js := `{"items":[{"id":"c","category":"chest","chest":{"loot":"t"}},{"id":"s","category":"speedup","speedup":{"seconds":60,"scope":"any"}}],
	"loot_tables":{"t":{"brackets":[
	  {"max_townhall":5,"grants":[{"res":"wood","qty":100}]},
	  {"max_townhall":30,"grants":[{"res":"wood","qty":900}],"random":[{"item":"s","qty":2,"weight":1}],"picks":2}]}}}`
	if err := LoadItemsConfigData([]byte(js)); err != nil {
		t.Fatal(err)
	}
	defer loadItemsTestConfig(t)
	zero := func(float64) float64 { return 0 }
	low, _ := OpenChest("t", 3, zero)
	if len(low) != 1 || low[0].Qty != 100 {
		t.Errorf("HdV 3 : %+v", low)
	}
	high, _ := OpenChest("t", 12, zero)
	if len(high) != 2 || high[1].Item != "s" || high[1].Qty != 4 {
		t.Errorf("HdV 12 : %+v (2 tirages de 2 accélérateurs regroupés)", high)
	}
}

// Les caisses du pass suivent la production de l'île au-delà de l'HdV 10.
func TestScaleResourceGrants(t *testing.T) {
	gs := []Grant{{Item: "crate_wood_5k", Qty: 1}, {Item: "speed_1h", Qty: 2}}
	if got := ScaleResourceGrants(gs, 8); len(got) != 2 || got[0].Item != "crate_wood_5k" {
		t.Fatalf("HdV 8 : rien ne doit changer, %+v", got)
	}
	total, speed := 0.0, 0.0
	for _, g := range ScaleResourceGrants(gs, 20) {
		if d, ok := GetItemDef(g.Item); ok && d.Resource != nil {
			total += d.Resource.Amount * g.Qty
		}
		if g.Item == "speed_1h" {
			speed += g.Qty
		}
	}
	want := 5000 * TownHallRewardFactor(20) // ~20 228
	if total < want || total > want+1000 {
		t.Errorf("HdV 20 : %v bois en caisses, attendu ~%v", total, want)
	}
	if speed != 2 {
		t.Errorf("les accélérateurs ne doivent pas bouger : %v", speed)
	}
}
