package engine

import (
	"encoding/json"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
)

// Le défenseur reçoit le rapport vu de son côté : A = lui, B = l'attaquant.
func TestDefenseReportIsMirrored(t *testing.T) {
	db := newTestDB(t)
	if err := db.AutoMigrate(&domain.Mail{}); err != nil {
		t.Fatal(err)
	}
	defender := uuid.New()
	sunk := uuid.New()
	res := &economy.CombatResult{
		Winner:          "fleet_a",
		ShipsDestroyedA: []uuid.UUID{sunk},
		Rounds:          []economy.CombatRound{{RoundNumber: 1, ShipsAliveA: 3, ShipsAliveB: 1}},
	}
	sendDefenseReport(db, defender, "Barbe_Noire", res, map[domain.ResourceType]float64{domain.Gold: 50}, 0)

	var m domain.Mail
	if err := db.First(&m, "player_id = ?", defender).Error; err != nil {
		t.Fatal(err)
	}
	if m.Category != "combat" || m.Kind != "pvp_defense" || m.FromName != "Barbe_Noire" {
		t.Fatalf("message : %+v", m)
	}
	var rep dto.FleetCombatReportDTO
	if err := json.Unmarshal(m.Report, &rep); err != nil {
		t.Fatal(err)
	}
	r := rep.Result
	if rep.Side != "defense" || r.Winner != "fleet_b" || len(r.ShipsDestroyedA) != 0 || len(r.ShipsDestroyedB) != 1 {
		t.Fatalf("rapport pas inversé : %+v", r)
	}
	if r.Rounds[0].ShipsAliveA != 1 || r.Rounds[0].ShipsAliveB != 3 {
		t.Fatalf("manches pas inversées : %+v", r.Rounds[0])
	}
	if rep.Loot["gold"] != 50 {
		t.Fatalf("butin volé absent : %v", rep.Loot)
	}
}

// L'attaquant reçoit aussi son rapport dans la messagerie.
func TestAttackReportGoesToMailbox(t *testing.T) {
	db := newTestDB(t)
	if err := db.AutoMigrate(&domain.Mail{}); err != nil {
		t.Fatal(err)
	}
	player := uuid.New()
	island := domain.Island{ID: uuid.New(), PlayerID: player}
	if err := db.Create(&island).Error; err != nil {
		t.Fatal(err)
	}
	fleet := &domain.Fleet{ID: uuid.New(), IslandID: island.ID}
	setCombatReport(db, fleet, "pve", "Pirates du Récif", &economy.CombatResult{Winner: "fleet_a"},
		map[domain.ResourceType]float64{domain.Wood: 80})
	var m domain.Mail
	if err := db.First(&m, "player_id = ?", player).Error; err != nil {
		t.Fatal(err)
	}
	if m.Subject != "Victoire contre Pirates du Récif" || m.Body != "Butin : 80 bois. Aucune perte." {
		t.Fatalf("message : %q / %q", m.Subject, m.Body)
	}
	if len(fleet.LastCombatJSON) == 0 {
		t.Fatal("le rapport de la flotte n'est plus rempli")
	}
}
