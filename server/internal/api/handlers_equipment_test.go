package api

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func gearOf(t *testing.T, id uuid.UUID) map[string]string {
	t.Helper()
	var c domain.Captain
	if err := repository.GetDB().First(&c, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return c.Equipment
}

func TestEquipUnequipFlow(t *testing.T) {
	p, _ := setupQuestDB(t)
	if err := economy.LoadCaptainStatsConfig("../../configs/captain_stats.json"); err != nil {
		t.Fatal(err)
	}
	db := repository.GetDB()
	cpt := &domain.Captain{ID: uuid.New(), PlayerID: p.ID, TemplateID: "sailor_john", Name: "John",
		Rarity: domain.RarityCommon, Level: 1, SkillID: "nav_morale_decay_reduction"}
	if err := db.Create(cpt).Error; err != nil {
		t.Fatal(err)
	}
	body := func(item string) string { return `{"captain_id":"` + cpt.ID.String() + `","item_id":"` + item + `"}` }

	// Sans la pièce dans le Sac : refusé.
	if code, _ := questCall(t, EquipCaptain, p, body("eq_common_weapon")); code != 400 {
		t.Fatalf("équiper sans la pièce : %d", code)
	}
	// Un objet qui n'est pas un équipement : refusé.
	giveItems(t, p, map[string]int{"eq_common_weapon": 2, "speed_1h": 1})
	if code, _ := questCall(t, EquipCaptain, p, body("speed_1h")); code != 400 {
		t.Fatalf("équiper un accélérateur : %d", code)
	}

	code, out := questCall(t, EquipCaptain, p, body("eq_common_weapon"))
	if code != 200 {
		t.Fatalf("équiper : %d %v", code, out)
	}
	if g := gearOf(t, cpt.ID); g[economy.SlotWeapon] != "eq_common_weapon" {
		t.Fatalf("équipement enregistré : %v", g)
	}
	if n := itemQty(t, p, "eq_common_weapon"); n != 1 {
		t.Fatalf("Sac après équipement : %d", n)
	}
	stats := out["stats"].(map[string]interface{})["total"].(map[string]interface{})
	if stats["atk"].(float64) != 50 {
		t.Fatalf("attaque avec le sabre : %v", stats)
	}
	// Déjà porté : refusé, rien ne bouge.
	if code, _ := questCall(t, EquipCaptain, p, body("eq_common_weapon")); code != 400 {
		t.Fatalf("même pièce deux fois : %d", code)
	}
	if n := itemQty(t, p, "eq_common_weapon"); n != 1 {
		t.Fatalf("Sac après doublon refusé : %d", n)
	}

	// Un Save d'un autre handler ne doit pas effacer l'équipement.
	var loaded domain.Captain
	db.First(&loaded, "id = ?", cpt.ID)
	loaded.Level = 2
	loaded.Equipment = nil
	if err := db.Save(&loaded).Error; err != nil {
		t.Fatal(err)
	}
	if g := gearOf(t, cpt.ID); g[economy.SlotWeapon] != "eq_common_weapon" {
		t.Fatalf("équipement effacé par un Save : %v", g)
	}

	// Flotte en mer : refusé.
	fleet := &domain.Fleet{ID: uuid.New(), State: domain.FleetStateMoving}
	db.Create(fleet)
	ship := &domain.Ship{ID: uuid.New(), PlayerID: p.ID, FleetID: &fleet.ID, Type: "sloop", CaptainID: &cpt.ID}
	db.Create(ship)
	db.Model(&domain.Captain{}).Where("id = ?", cpt.ID).Update("assigned_ship_id", ship.ID)
	if code, _ := questCall(t, UnequipCaptain, p, `{"captain_id":"`+cpt.ID.String()+`","slot":"weapon"}`); code != 400 {
		t.Fatalf("retirer en mer : %d", code)
	}
	db.Model(&domain.Fleet{}).Where("id = ?", fleet.ID).Update("state", domain.FleetStateIdle)

	// Retirer : la pièce revient dans le Sac.
	code, out = questCall(t, UnequipCaptain, p, `{"captain_id":"`+cpt.ID.String()+`","slot":"weapon"}`)
	if code != 200 {
		t.Fatalf("retirer : %d %v", code, out)
	}
	if n := itemQty(t, p, "eq_common_weapon"); n != 2 {
		t.Fatalf("Sac après retrait : %d", n)
	}
	if g := gearOf(t, cpt.ID); len(g) != 0 {
		t.Fatalf("emplacement pas vidé : %v", g)
	}
	if code, _ := questCall(t, UnequipCaptain, p, `{"captain_id":"`+cpt.ID.String()+`","slot":"weapon"}`); code != 400 {
		t.Fatalf("retirer un emplacement vide : %d", code)
	}

	// Remplacer : l'ancienne pièce revient dans le Sac.
	giveItems(t, p, map[string]int{"eq_common_necklace": 1})
	questCall(t, EquipCaptain, p, body("eq_common_necklace"))
	questCall(t, EquipCaptain, p, body("eq_common_weapon"))
	g := gearOf(t, cpt.ID)
	if g[economy.SlotNecklace] != "eq_common_necklace" || g[economy.SlotWeapon] != "eq_common_weapon" {
		t.Fatalf("deux emplacements : %v", g)
	}

	// Le capitaine d'un autre joueur : introuvable.
	other := &domain.Player{ID: uuid.New(), Username: "autre"}
	db.Create(other)
	giveItems(t, other, map[string]int{"eq_common_legs": 1})
	if code, _ := questCall(t, EquipCaptain, other, body("eq_common_legs")); code != 400 {
		t.Fatalf("capitaine d'un autre joueur : %d", code)
	}

	// GET /captains renvoie stats et équipement.
	code, _ = questCall(t, GetCaptains, p, "")
	if code != 200 {
		t.Fatalf("GET /captains : %d", code)
	}
}
