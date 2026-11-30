package api

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

// setupTutorialDB : un joueur tout neuf (île vide, coffre de bienvenue).
func setupTutorialDB(t *testing.T, step int) (*domain.Player, *domain.Island) {
	t.Helper()
	p, island := setupQuestDB(t)
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	if err := economy.LoadTutorialConfig("../../configs/tutorial.json"); err != nil {
		t.Fatal(err)
	}
	db := repository.GetDB()
	db.Where("island_id = ?", island.ID).Delete(&domain.Building{})
	db.Model(&domain.Player{}).Where("id = ?", p.ID).Update("tutorial_step", step)
	if err := addItems(db, p.ID, economy.StartingItems()); err != nil {
		t.Fatal(err)
	}
	return p, island
}

func tutorialStepID(out map[string]interface{}) string {
	s, _ := out["step"].(map[string]interface{})
	id, _ := s["id"].(string)
	return id
}

func TestTutorialNewPlayerFlow(t *testing.T) {
	p, island := setupTutorialDB(t, 1)
	db := repository.GetDB()

	code, out := questCall(t, GetTutorial, p, "")
	if code != 200 || tutorialStepID(out) != "hdv_build" || out["index"].(float64) != 1 {
		t.Fatalf("début du tuto : %d %v", code, out)
	}
	// HdV terminé : les deux premières étapes passent, 2 accélérateurs 5 min.
	db.Create(&domain.Building{ID: uuid.New(), IslandID: island.ID, Type: "Hôtel de Ville", Level: 1})
	_, out = questCall(t, GetTutorial, p, "")
	if tutorialStepID(out) != "sawmill" || len(out["completed"].([]interface{})) != 2 {
		t.Fatalf("après l'HdV 1 : %v", out)
	}
	var it domain.PlayerItem
	db.First(&it, "player_id = ? AND item_id = ?", p.ID, "speed_5min")
	if it.Qty != 2 {
		t.Errorf("accélérateurs 5 min : %d, attendu 2", it.Qty)
	}
	// Un deuxième appel ne redonne rien.
	_, out = questCall(t, GetTutorial, p, "")
	if out["granted"] != nil {
		t.Errorf("récompense donnée deux fois : %v", out["granted"])
	}
	// L'étape finale ne se valide pas avant son tour.
	if code, _ := questCall(t, AdvanceTutorial, p, `{"id":"end"}`); code != 400 {
		t.Errorf("valider la fin trop tôt : %d, attendu 400", code)
	}
}

func TestTutorialSkipGivesSloop(t *testing.T) {
	p, island := setupTutorialDB(t, 1)
	db := repository.GetDB()
	code, out := questCall(t, SkipTutorial, p, `{}`)
	if code != 200 || out["done"] != true {
		t.Fatalf("passer : %d %v", code, out)
	}
	var ships []domain.Ship
	db.Where("island_id = ?", island.ID).Find(&ships)
	if len(ships) != 1 || ships[0].Type != "sloop" || ships[0].State != "Ready" || ships[0].FleetID == nil {
		t.Fatalf("Sloop offert : %+v", ships)
	}
	var fleet domain.Fleet
	db.First(&fleet, "id = ?", *ships[0].FleetID)
	if fleet.Name != "Flotte 1" || fleet.FlagshipShipID == nil || *fleet.FlagshipShipID != ships[0].ID {
		t.Errorf("le Sloop doit être le navire amiral de la Flotte 1 : %+v", fleet)
	}
	var is domain.Island
	db.First(&is, "id = ?", island.ID)
	if is.ActiveFleetID == nil || *is.ActiveFleetID != fleet.ID {
		t.Errorf("la Flotte 1 doit devenir la flotte active : %v", is.ActiveFleetID)
	}
	if is.Resources[domain.CaptainTicket] != 1 {
		t.Errorf("ticket de fin : %v", is.Resources[domain.CaptainTicket])
	}
	// Une fois passé, plus rien.
	_, out = questCall(t, GetTutorial, p, "")
	if out["done"] != true || out["step"] != nil {
		t.Errorf("tuto fini : %v", out)
	}
	if _, out := questCall(t, SkipTutorial, p, `{}`); out["granted"] != nil {
		t.Errorf("passer deux fois redonne les récompenses : %v", out)
	}
}

// Un compte d'avant le tuto reprend à l'étape de son île, sans les
// récompenses des étapes déjà faites.
func TestTutorialExistingAccountCatchUp(t *testing.T) {
	p, island := setupTutorialDB(t, 0)
	db := repository.GetDB()
	for _, b := range []domain.Building{
		{ID: uuid.New(), IslandID: island.ID, Type: "Hôtel de Ville", Level: 3},
		{ID: uuid.New(), IslandID: island.ID, Type: "Scierie", Level: 2},
		{ID: uuid.New(), IslandID: island.ID, Type: "Mine d'Or", Level: 2},
		{ID: uuid.New(), IslandID: island.ID, Type: "Carrière", Level: 2},
	} {
		db.Create(&b)
	}
	db.Create(&domain.PlayerQuestClaim{PlayerID: p.ID, QuestID: "story_first_building"})
	db.Model(&domain.PlayerItem{}).Where("player_id = ?", p.ID).Update("qty", 0)

	_, out := questCall(t, GetTutorial, p, "")
	if tutorialStepID(out) != "research" || out["granted"] != nil {
		t.Fatalf("reprise : %v", out)
	}
	var pl domain.Player
	db.First(&pl, "id = ?", p.ID)
	if pl.TutorialStep != 10 {
		t.Errorf("étape gardée : %d, attendu 10", pl.TutorialStep)
	}
}

func TestTutorialManualEnd(t *testing.T) {
	steps := len(func() []economy.TutorialStep {
		_ = economy.LoadTutorialConfig("../../configs/tutorial.json")
		return economy.TutorialSteps()
	}())
	p, island := setupTutorialDB(t, steps)
	code, out := questCall(t, AdvanceTutorial, p, `{"id":"end"}`)
	if code != 200 || out["done"] != true || out["granted"] == nil {
		t.Fatalf("fin du tuto : %d %v", code, out)
	}
	var is domain.Island
	repository.GetDB().First(&is, "id = ?", island.ID)
	if is.Resources[domain.CaptainTicket] != 1 {
		t.Errorf("ticket : %v", is.Resources[domain.CaptainTicket])
	}
}
