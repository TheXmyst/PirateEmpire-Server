package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

func loadQuestTestConfig(t *testing.T) {
	t.Helper()
	if err := LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatalf("buildings.json: %v", err)
	}
	if err := LoadItemsConfig("../../configs/items.json"); err != nil {
		t.Fatalf("items.json: %v", err)
	}
	if err := LoadQuestConfig("../../configs/quests.json"); err != nil {
		t.Fatalf("quests.json: %v", err)
	}
}

func TestQuestConfigShape(t *testing.T) {
	loadQuestTestConfig(t)
	count := map[string]int{}
	tickets := 0
	for _, d := range QuestDefs() {
		count[d.Family]++
		tickets += d.Reward.Tickets
	}
	// Bâtiments : 30 niveaux pour 10 bâtiments, 1 seul pour la Taverne (Chambre des Plans pas encore constructible).
	// 07/12/2026 : + chapitre 3 de l'Histoire (10) et 64 défis.
	if count[QuestFamilyStory] != 25 || count[QuestFamilyBuilding] != 301 || count[QuestFamilyChallenge] != 88 {
		t.Errorf("familles : %v (attendu 25 / 301 / 88)", count)
	}
	if tickets != 39 {
		t.Errorf("tickets : %d (attendu 39)", tickets)
	}
	// Remboursement Bâtiments : 60 % jusqu'au niveau 5, 15 % ensuite.
	d, ok := GetQuestDef("bld:Hôtel de Ville:2")
	if !ok || d.Reward.Gold != 130 || d.Phase != 1 {
		t.Errorf("HdV 2 : %+v", d)
	}
	d, _ = GetQuestDef("bld:Hôtel de Ville:7")
	if d.Phase != 2 || d.Reward.Gold != 900 {
		t.Errorf("HdV 7 : %+v", d.Reward)
	}
	if d, _ := GetQuestDef("bld:Scierie:1"); d.Title != "Construire : Scierie" {
		t.Errorf("Scierie 1 : %+v", d)
	}
	if d, ok := GetQuestDef("bld:Tavern:1"); !ok || d.Title != "Construire : Taverne" {
		t.Errorf("nom affiché de la Taverne : %q", d.Title)
	}
	if _, ok := GetQuestDef("bld:Tavern:2"); ok {
		t.Errorf("la Taverne ne s'améliore pas : pas de quête niveau 2")
	}
	if _, ok := GetQuestDef("bld:Hôtel de Ville:30"); !ok {
		t.Errorf("les quêtes Bâtiments doivent aller jusqu'au niveau 30")
	}
	// 10 % du chrono en accélérateurs de construction : HdV 10 = 6 h -> 36 min.
	d, _ = GetQuestDef("bld:Hôtel de Ville:10")
	secs := 0
	for _, g := range d.Reward.Items {
		it, ok := GetItemDef(g.Item)
		if ok && it.Resource != nil {
			continue // caisses de ressources (crate_bonus_rate)
		}
		if !ok || it.Speedup == nil || it.Speedup.Scope != SpeedupScopeBuilding {
			t.Fatalf("HdV 10 : objet inattendu %+v", g)
		}
		secs += it.Speedup.Seconds * int(g.Qty)
	}
	if secs < 33*60 || secs > 39*60 {
		t.Errorf("HdV 10 : %d s d'accélérateurs, attendu ~36 min", secs)
	}
}

// Le calibrage annoncé : 60 % du coût jusqu'au niveau 5, 15 % ensuite.
func TestQuestRewardBudget(t *testing.T) {
	loadQuestTestConfig(t)
	var spent, got [3]float64
	for _, d := range QuestDefs() {
		if d.Family != QuestFamilyBuilding {
			continue
		}
		st, err := GetBuildingStats(d.Objective.Building, d.Objective.Level)
		if err != nil {
			t.Fatal(err)
		}
		spent[d.Phase] += st.Cost[domain.Wood] + st.Cost[domain.Stone] + st.Cost[domain.Gold]
		got[d.Phase] += d.Reward.Wood + d.Reward.Stone + d.Reward.Gold
	}
	if r := got[1] / spent[1]; r < 0.58 || r > 0.62 {
		t.Errorf("phase 1 : %.3f du coût rendu, attendu 0,60", r)
	}
	if r := got[2] / spent[2]; r < 0.145 || r > 0.155 {
		t.Errorf("phase 2 : %.3f du coût rendu, attendu 0,15", r)
	}
}

func newQuestState() *QuestPlayerState {
	return &QuestPlayerState{
		PveWins:   map[int]int{},
		Counters:  map[string]float64{},
		Claimed:   map[string]bool{},
	}
}

func visibleIDs(s *QuestPlayerState) map[string]QuestStatus {
	qs, _ := EvaluateQuests(s)
	out := map[string]QuestStatus{}
	for _, q := range qs {
		out[q.ID] = q
	}
	return out
}

func TestQuestVisibilityNewPlayer(t *testing.T) {
	loadQuestTestConfig(t)
	s := newQuestState()
	v := visibleIDs(s)

	// Histoire : seulement la première quête.
	if _, ok := v["story_first_building"]; !ok {
		t.Error("la première quête Histoire doit être visible")
	}
	if _, ok := v["story_first_research"]; ok {
		t.Error("la deuxième quête Histoire ne doit pas encore être visible")
	}
	// Bâtiments : le niveau suivant de chaque bâtiment, verrouillé si besoin.
	if q, ok := v["bld:Hôtel de Ville:1"]; !ok || q.Locked {
		t.Errorf("Hôtel de Ville 1 doit être visible et disponible : %+v", q)
	}
	if q, ok := v["bld:Scierie:1"]; !ok || !q.Locked {
		t.Errorf("Scierie 1 doit attendre l'Hôtel de Ville : %+v", q)
	}
	if q, ok := v["bld:Académie:1"]; !ok || !q.Locked || q.Hint == "" {
		t.Errorf("Académie 1 doit être verrouillée avec un indice : %+v", q)
	}
	if _, ok := v["bld:Scierie:2"]; ok {
		t.Error("Scierie 2 ne doit pas être visible avant la Scierie 1")
	}
	// Défis : le chat est ouvert à tous, les recherches attendent l'HdV 3.
	if _, ok := v["ch_chat"]; !ok {
		t.Error("le défi du chat doit être visible")
	}
	if _, ok := v["ch_tech_3"]; ok {
		t.Error("le défi des recherches attend l'Hôtel de Ville 3")
	}
	if n := len(ClaimableQuests(s)); n != 0 {
		t.Errorf("rien à réclamer pour un nouveau joueur, obtenu %d", n)
	}
}

func TestQuestProgressAndStoryChain(t *testing.T) {
	loadQuestTestConfig(t)
	s := newQuestState()
	s.Buildings = []domain.Building{{Type: "Hôtel de Ville", Level: 1}, {Type: "Scierie", Level: 3}}

	claimable := map[string]bool{}
	for _, d := range ClaimableQuests(s) {
		claimable[d.ID] = true
	}
	for _, id := range []string{"story_first_building", "bld:Scierie:1", "bld:Scierie:2", "bld:Scierie:3"} {
		if !claimable[id] {
			t.Errorf("%s devrait être réclamable", id)
		}
	}
	if claimable["bld:Scierie:4"] {
		t.Error("Scierie 4 n'est pas atteinte")
	}

	// Une construction en cours ne compte pas : Level = dernier niveau terminé.
	s.Buildings = append(s.Buildings, domain.Building{Type: "Mine d'Or", Level: 0, Constructing: true})
	if d, _ := GetQuestDef("bld:Mine d'Or:1"); QuestDone(d, s) {
		t.Error("une Mine d'Or en construction ne doit pas valider la quête")
	}

	// Réclamer la première quête Histoire ouvre la suivante.
	s.Claimed["story_first_building"] = true
	v := visibleIDs(s)
	if _, ok := v["story_first_research"]; !ok {
		t.Error("la deuxième quête Histoire doit s'ouvrir")
	}
	if _, ok := v["story_first_building"]; ok {
		t.Error("une quête réclamée ne doit plus être proposée")
	}
}

func TestQuestObjectives(t *testing.T) {
	loadQuestTestConfig(t)
	s := newQuestState()
	shipID := uuid.New()
	s.Ships = []domain.Ship{
		{ID: shipID, Type: "sloop", State: "Ready", MilitiaWarriors: 5},
		{ID: uuid.New(), Type: "sloop", State: "UnderConstruction"},
	}
	s.Captains = []domain.Captain{{Rarity: domain.RarityRare, AssignedShipID: &shipID}, {Rarity: domain.RarityCommon}}
	s.PveWins = map[int]int{1: 2, 2: 1}
	s.Counters[QuestCounterCaptainPulls] = 3

	cases := []struct {
		obj  QuestObjective
		want float64
	}{
		{QuestObjective{Type: "ships_owned", Count: 2}, 1}, // le navire en construction ne compte pas
		{QuestObjective{Type: "ship_crewed", Count: 1}, 1},
		{QuestObjective{Type: "captain_rarity", Rarity: "rare", Count: 1}, 1},
		{QuestObjective{Type: "captains_owned", Count: 3}, 2},
		{QuestObjective{Type: "pve_wins", Tier: 1, Count: 3}, 3}, // un tier plus haut compte aussi
		{QuestObjective{Type: "pve_wins", Tier: 3, Count: 3}, 0},
		{QuestObjective{Type: "pve_wins", Count: 10}, 3},
		{QuestObjective{Type: "counter", Counter: QuestCounterCaptainPulls, Count: 5}, 3},
		{QuestObjective{Type: "militia_all_types"}, 1},
	}
	for _, c := range cases {
		got, _ := QuestProgress(QuestDef{Objective: c.obj}, s)
		if got != c.want {
			t.Errorf("%+v : progression %.0f, attendu %.0f", c.obj, got, c.want)
		}
	}
}

func TestComputeStorageLimits(t *testing.T) {
	loadQuestTestConfig(t)
	base := ComputeStorageLimits(nil, nil)
	if base[domain.Wood] != 20000 || base[domain.Gold] != 25000 {
		t.Errorf("capacité de base : %v", base)
	}
	withWarehouse := ComputeStorageLimits([]domain.Building{{Type: "Entrepôt", Level: 1}}, nil)
	if withWarehouse[domain.Wood] != 40000 || withWarehouse[domain.Gold] != 60000 {
		t.Errorf("Entrepôt 1 : %v", withWarehouse)
	}
}

// « Bâtisseur » : la Taverne (niveau max 1) ne bloque pas « tous au niveau 5 ».
func TestBuildingsLevelAllIgnoresCappedTavern(t *testing.T) {
	loadQuestTestConfig(t)
	s := newQuestState()
	for _, n := range []string{"Hôtel de Ville", "Scierie", "Mine d'Or", "Entrepôt", "Carrière", "Distillerie", "Académie", "Chantier Naval", "Milice", "Infirmary"} {
		s.Buildings = append(s.Buildings, domain.Building{Type: n, Level: 5})
	}
	s.Buildings = append(s.Buildings, domain.Building{Type: "Tavern", Level: 1})
	d := QuestDef{Objective: QuestObjective{Type: "buildings_level", Buildings: []string{"all"}, Level: 5}}
	if p, tgt := QuestProgress(d, s); p != tgt || tgt != 10 {
		t.Errorf("tous au niveau 5 + Taverne 1 : %v/%v, attendu 10/10 (Taverne exclue)", p, tgt)
	}
}

// Objectifs ajoutés le 07/12/2026 (équipement, boss, flottes, amis).
func TestQuestObjectivesDecember(t *testing.T) {
	loadQuestTestConfig(t)
	s := newQuestState()
	s.Captains = []domain.Captain{
		{Equipment: map[string]string{"weapon": "eq_common_weapon", "arms": "eq_common_arms", "legs": "eq_common_legs"}},
		{Equipment: map[string]string{"weapon": "eq_rare_weapon_1"}},
	}
	s.BagEquipment = map[string]int{"eq_epic_arms_1": 1}
	s.BossAttacks = 4
	s.BossBestPct = 62.7
	s.Friends = 2
	s.Techs = []string{"nav_fleet_1"}
	s.Counters[QuestCounterDuelsWon] = 7

	cases := []struct {
		obj  QuestObjective
		want float64
	}{
		{QuestObjective{Type: "equipped_count", Count: 5}, 4},
		{QuestObjective{Type: "captain_equipped_full", Count: 5}, 3},
		{QuestObjective{Type: "equipment_rarity", Rarity: "rare"}, 1},
		{QuestObjective{Type: "equipment_rarity", Rarity: "epic"}, 1}, // dans le Sac
		{QuestObjective{Type: "equipment_rarity", Rarity: "legendary"}, 0},
		{QuestObjective{Type: "boss_attacks", Count: 10}, 4},
		{QuestObjective{Type: "boss_pct", Level: 50}, 50},
		{QuestObjective{Type: "boss_pct", Level: 75}, 62},
		{QuestObjective{Type: "fleets_unlocked", Count: 3}, 2},
		{QuestObjective{Type: "friends", Count: 5}, 2},
		{QuestObjective{Type: "counter", Counter: QuestCounterDuelsWon, Count: 10}, 7},
	}
	for _, c := range cases {
		got, _ := QuestProgress(QuestDef{Objective: c.obj}, s)
		if got != c.want {
			t.Errorf("%+v : progression %.0f, attendu %.0f", c.obj, got, c.want)
		}
	}
}

// Les nouveaux objets (bourses de perles, coffres d'équipement) existent et
// un coffre d'équipement donne bien une pièce de sa rareté.
func TestEquipmentChests(t *testing.T) {
	loadQuestTestConfig(t)
	for _, id := range []string{"pearls_10", "pearls_20", "pearls_50", "pearls_100", "pearls_200"} {
		d, ok := GetItemDef(id)
		if !ok || d.Resource == nil || d.Resource.Resource != string(domain.CoralPearl) {
			t.Errorf("%s : %+v", id, d)
		}
	}
	for _, r := range EquipmentRarities {
		d, ok := GetItemDef("chest_eq_" + r)
		if !ok || d.Chest == nil {
			t.Fatalf("chest_eq_%s manquant", r)
		}
		for i := 0; i < 20; i++ {
			gs, err := OpenChest(d.Chest.Loot, 10, func(n float64) float64 { return float64(i) * n / 20 })
			if err != nil || len(gs) != 1 {
				t.Fatalf("%s : %v %v", r, gs, err)
			}
			eq, ok := EquipmentOf(gs[0].Item)
			if !ok || eq.Equipment.Rarity != r {
				t.Errorf("%s a donné %s", r, gs[0].Item)
			}
		}
	}
}

// La Forge, comme la Taverne, n'a qu'un niveau et ne bloque pas l'HdV.
func TestForgeSingleLevel(t *testing.T) {
	loadQuestTestConfig(t)
	if !IsSingleLevel("Forge") || !IsSingleLevel("Tavern") || IsSingleLevel("Scierie") {
		t.Fatal("Forge et Taverne : un seul niveau ; Scierie : plusieurs")
	}
	p := &domain.Player{Islands: []domain.Island{{Buildings: []domain.Building{
		{Type: "Hôtel de Ville", Level: 5}, {Type: "Scierie", Level: 5}, {Type: "Forge", Level: 1}, {Type: "Tavern", Level: 1},
	}}}}
	if lag := TownHallLaggingBuildings(p, 6); len(lag) != 0 {
		t.Errorf("la Forge niveau 1 ne doit pas bloquer l'HdV 6 : %v", lag)
	}
}
