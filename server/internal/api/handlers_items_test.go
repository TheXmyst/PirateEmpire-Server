package api

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func giveItems(t *testing.T, p *domain.Player, items map[string]int) {
	t.Helper()
	var gs []economy.Grant
	for id, n := range items {
		gs = append(gs, economy.Grant{Item: id, Qty: float64(n)})
	}
	if err := addItems(repository.GetDB(), p.ID, gs); err != nil {
		t.Fatal(err)
	}
}

func itemQty(t *testing.T, p *domain.Player, id string) int {
	t.Helper()
	var row domain.PlayerItem
	if err := repository.GetDB().Where("player_id = ? AND item_id = ?", p.ID, id).First(&row).Error; err != nil {
		return 0
	}
	return row.Qty
}

func constructing(t *testing.T, island *domain.Island, left time.Duration) *domain.Building {
	t.Helper()
	b := &domain.Building{ID: uuid.New(), IslandID: island.ID, Type: "Carrière", Level: 1,
		Constructing: true, FinishTime: time.Now().Add(left)}
	if err := repository.GetDB().Create(b).Error; err != nil {
		t.Fatal(err)
	}
	return b
}

func finishOf(t *testing.T, b *domain.Building) time.Time {
	t.Helper()
	var got domain.Building
	if err := repository.GetDB().First(&got, "id = ?", b.ID).Error; err != nil {
		t.Fatal(err)
	}
	return got.FinishTime
}

func TestSpeedupFreeFinish(t *testing.T) {
	p, island := setupQuestDB(t)
	long := constructing(t, island, 20*time.Minute)
	if code, out := questCall(t, SpeedupTimer, p, `{"kind":"building","id":"`+long.ID.String()+`","free":true}`); code != 400 {
		t.Fatalf("fin gratuite à 20 min acceptée : %d %v", code, out)
	}
	short := constructing(t, island, 4*time.Minute)
	code, out := questCall(t, SpeedupTimer, p, `{"kind":"building","id":"`+short.ID.String()+`","free":true}`)
	if code != 200 || out["finished"] != true {
		t.Fatalf("fin gratuite à 4 min : %d %v", code, out)
	}
	if !finishOf(t, short).Before(time.Now()) {
		t.Errorf("le chrono n'est pas terminé")
	}
}

func TestSpeedupAutoUsesSpecialisedFirst(t *testing.T) {
	p, island := setupQuestDB(t)
	giveItems(t, p, map[string]int{"speed_1h": 3, "speed_build_1h": 1, "speed_research_1h": 5})
	b := constructing(t, island, 2*time.Hour+10*time.Minute)
	code, out := questCall(t, SpeedupTimer, p, `{"kind":"building","id":"`+b.ID.String()+`","auto":true}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if itemQty(t, p, "speed_build_1h") != 0 || itemQty(t, p, "speed_research_1h") != 5 {
		t.Errorf("spécialisé construction pas utilisé en premier, ou recherche touchée : %v", out["used"])
	}
	// 2 h 10 - 5 min gratuites = 2 h 05 : 1 h construction + 2 h universelles (on ne gâche pas plus d'une heure)
	if itemQty(t, p, "speed_1h") != 1 {
		t.Errorf("universels restants : %d, attendu 1 (%v)", itemQty(t, p, "speed_1h"), out["used"])
	}
	if out["finished"] != true {
		t.Errorf("chrono pas terminé : %v", out)
	}
}

func TestSpeedupManualRejectsWrongScope(t *testing.T) {
	p, island := setupQuestDB(t)
	giveItems(t, p, map[string]int{"speed_research_1h": 1, "speed_1h": 1})
	b := constructing(t, island, 3*time.Hour)
	if code, _ := questCall(t, SpeedupTimer, p, `{"kind":"building","id":"`+b.ID.String()+`","items":{"speed_research_1h":1}}`); code != 400 {
		t.Errorf("accélérateur de recherche accepté sur un bâtiment : %d", code)
	}
	if code, _ := questCall(t, SpeedupTimer, p, `{"kind":"building","id":"`+b.ID.String()+`","items":{"speed_1h":2}}`); code != 400 {
		t.Errorf("plus d'objets que possédés accepté : %d", code)
	}
	code, out := questCall(t, SpeedupTimer, p, `{"kind":"building","id":"`+b.ID.String()+`","items":{"speed_1h":1}}`)
	if code != 200 || out["finished"] == true {
		t.Fatalf("%d %v", code, out)
	}
	left := time.Until(finishOf(t, b))
	if left < 115*time.Minute || left > 121*time.Minute {
		t.Errorf("reste %v, attendu environ 2 h", left)
	}
	if itemQty(t, p, "speed_1h") != 0 || itemQty(t, p, "speed_research_1h") != 1 {
		t.Errorf("mauvais objets retirés")
	}
}

func TestUseCrateRespectsStorage(t *testing.T) {
	p, island := setupQuestDB(t)
	giveItems(t, p, map[string]int{"crate_wood_1k": 2})
	code, out := questCall(t, UseItem, p, `{"item_id":"crate_wood_1k","qty":2}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	var got domain.Island
	repository.GetDB().First(&got, "id = ?", island.ID)
	if got.Resources[domain.Wood] != 3000 {
		t.Errorf("bois %v, attendu 3000", got.Resources[domain.Wood])
	}
	// Entrepôt plein : la caisse reste dans le Sac
	repository.GetDB().Model(&domain.Island{}).Where("id = ?", island.ID).
		Update("resources", []byte(`{"wood":19995,"stone":0,"gold":0}`))
	giveItems(t, p, map[string]int{"crate_wood_1k": 1})
	if code, _ := questCall(t, UseItem, p, `{"item_id":"crate_wood_1k"}`); code != 400 {
		t.Errorf("caisse ouverte malgré l'entrepôt plein : %d", code)
	}
	if itemQty(t, p, "crate_wood_1k") != 1 {
		t.Errorf("caisse perdue alors que l'ouverture a échoué")
	}
}

func TestWelcomeChestOpens(t *testing.T) {
	p, _ := setupQuestDB(t)
	giveItems(t, p, map[string]int{"chest_welcome": 1})
	code, out := questCall(t, UseItem, p, `{"item_id":"chest_welcome"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if itemQty(t, p, "chest_welcome") != 0 {
		t.Errorf("le coffre est toujours là")
	}
	code, inv := questCall(t, GetInventory, p, "")
	items, _ := inv["items"].([]interface{})
	if code != 200 || len(items) == 0 {
		t.Errorf("Sac vide après le coffre de bienvenue : %d %v", code, inv)
	}
	if code, _ := questCall(t, UseItem, p, `{"item_id":"speed_5min"}`); code != 400 {
		t.Errorf("un accélérateur ne s'utilise pas depuis le Sac")
	}
}

func TestBuildQueueLimit(t *testing.T) {
	island := &domain.Island{Buildings: []domain.Building{
		{Type: "Hôtel de Ville", Level: 2},
		{Type: "Scierie", Level: 1, Constructing: true},
	}}
	if buildQueueFullMessage(island) == "" {
		t.Errorf("HdV 2 : un seul chantier autorisé")
	}
	island.Buildings[0].Level = 3
	if msg := buildQueueFullMessage(island); msg != "" {
		t.Errorf("HdV 3 : 2e file refusée : %s", msg)
	}
	island.Buildings = append(island.Buildings, domain.Building{Type: "Carrière", Level: 1, Constructing: true})
	if buildQueueFullMessage(island) == "" {
		t.Errorf("HdV 3 : 3e chantier accepté")
	}
}

func TestSpeedupHealInjuredCaptain(t *testing.T) {
	p, _ := setupQuestDB(t)
	until := time.Now().Add(2*time.Hour + 20*time.Minute)
	cpt := &domain.Captain{ID: uuid.New(), PlayerID: p.ID, Name: "Barbe Grise", InjuredUntil: &until}
	if err := repository.GetDB().Create(cpt).Error; err != nil {
		t.Fatal(err)
	}
	other := &domain.Captain{ID: uuid.New(), PlayerID: uuid.New(), Name: "Pas à moi", InjuredUntil: &until}
	if err := repository.GetDB().Create(other).Error; err != nil {
		t.Fatal(err)
	}
	giveItems(t, p, map[string]int{"speed_heal_2h": 1, "speed_build_1h": 3, "speed_ship_1h": 3, "speed_15min": 1})
	if code, _ := questCall(t, SpeedupTimer, p, `{"kind":"heal","id":"`+other.ID.String()+`","auto":true}`); code != 400 {
		t.Errorf("soin du capitaine d'un autre joueur accepté : %d", code)
	}
	if code, _ := questCall(t, SpeedupTimer, p, `{"kind":"heal","id":"`+cpt.ID.String()+`","items":{"speed_ship_1h":1}}`); code != 400 {
		t.Errorf("accélérateur de navire accepté sur un soin : %d", code)
	}
	// 2 h 20 - 5 min gratuites = 2 h 15 : 2 h Soin d'abord, puis 15 min universelles.
	code, out := questCall(t, SpeedupTimer, p, `{"kind":"heal","id":"`+cpt.ID.String()+`","auto":true}`)
	if code != 200 || out["finished"] != true {
		t.Fatalf("%d %v", code, out)
	}
	if itemQty(t, p, "speed_heal_2h") != 0 || itemQty(t, p, "speed_15min") != 0 ||
		itemQty(t, p, "speed_build_1h") != 3 || itemQty(t, p, "speed_ship_1h") != 3 {
		t.Errorf("mauvais objets utilisés : %v", out["used"])
	}
	var got domain.Captain
	repository.GetDB().First(&got, "id = ?", cpt.ID)
	if got.InjuredUntil == nil || got.InjuredUntil.After(time.Now()) {
		t.Errorf("capitaine toujours blessé : %v", got.InjuredUntil)
	}
	if code, _ := questCall(t, SpeedupTimer, p, `{"kind":"heal","id":"`+cpt.ID.String()+`","auto":true}`); code != 400 {
		t.Errorf("soin d'un capitaine guéri accepté : %d", code)
	}
}
