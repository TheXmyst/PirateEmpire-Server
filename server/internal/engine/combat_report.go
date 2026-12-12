package engine

import (
	"encoding/json"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
	"github.com/TheXmyst/Sea-Dogs/server/internal/mail"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// setCombatReport range le résultat du combat dans la flotte (sauvegardé avec
// elle) : le client l'affiche dès qu'il en voit un nouveau. Le même rapport
// part aussi dans la messagerie du joueur (onglet Combats).
func setCombatReport(db *gorm.DB, fleet *domain.Fleet, kind, enemy string, res *economy.CombatResult, loot map[domain.ResourceType]float64, drop ...*economy.EliteDrop) {
	if fleet == nil || res == nil {
		return
	}
	rep := dto.FleetCombatReportDTO{
		At:                  time.Now().UTC(),
		Kind:                kind,
		Enemy:               enemy,
		Result:              res.ToDTO(),
		MilitiaLost:         res.MilitiaLostA,
		LootLeft:            res.LootLeftA,
		CaptainInjuredUntil: res.CaptainInjuredUntilA,
	}
	if res.CaptainInjuredUntilA != nil {
		rep.CaptainName = res.CaptainInjuredNameA
	}
	if res.Winner == "fleet_a" && len(loot) > 0 {
		rep.Loot = map[string]float64{}
		for k, v := range loot {
			rep.Loot[string(k)] = v
		}
	}
	if len(drop) > 0 && drop[0] != nil && res.Winner == "fleet_a" {
		rep.Items, rep.Shards, rep.ShardsName = drop[0].Items, drop[0].Shards, drop[0].ShardsName
		rep.ItemNames = map[string]string{}
		for id := range rep.Items {
			if d, ok := economy.GetItemDef(id); ok {
				rep.ItemNames[id] = d.Name
			}
		}
	}
	if data, err := json.Marshal(rep); err == nil {
		fleet.LastCombatJSON = data
	}
	if db != nil {
		if err := mail.CombatReport(db, fleetOwnerID(db, fleet), &rep); err != nil {
			logger.Warn("[MAIL] combat report not saved", "fleet_id", fleet.ID, "error", err)
		}
	}
}

// fleetOwnerID : le joueur à qui appartient la flotte.
func fleetOwnerID(db *gorm.DB, fleet *domain.Fleet) uuid.UUID {
	if fleet.Island.PlayerID != uuid.Nil {
		return fleet.Island.PlayerID
	}
	var island domain.Island
	if err := db.Select("id", "player_id").First(&island, "id = ?", fleet.IslandID).Error; err == nil {
		return island.PlayerID
	}
	return uuid.Nil
}

// sendDefenseReport : le joueur attaqué reçoit lui aussi son rapport, vu de
// son côté (A = sa défense, B = l'attaquant). Ses navires ne coulent pas en
// défense (voir executePvpCombat) ; seule la garnison perd des hommes
// (garrisonLost, retirés de la réserve de milice).
func sendDefenseReport(db *gorm.DB, defenderID uuid.UUID, attackerName string, res *economy.CombatResult, loot map[domain.ResourceType]float64, garrisonLost int) {
	if db == nil || res == nil || defenderID == uuid.Nil {
		return
	}
	r := res.ToDTO()
	mirrored := *r
	switch r.Winner {
	case "fleet_a":
		mirrored.Winner = "fleet_b"
	case "fleet_b":
		mirrored.Winner = "fleet_a"
	}
	mirrored.FleetAID, mirrored.FleetBID = r.FleetBID, r.FleetAID
	mirrored.ShipsDestroyedA = []string{}
	mirrored.ShipsDestroyedB = r.ShipsDestroyedA
	mirrored.CaptainInjuredA, mirrored.CaptainInjuredB = nil, r.CaptainInjuredA
	mirrored.Rounds = make([]dto.CombatRoundDTO, len(r.Rounds))
	for i, round := range r.Rounds {
		round.ShipsAliveA, round.ShipsAliveB = round.ShipsAliveB, round.ShipsAliveA
		mirrored.Rounds[i] = round
	}
	mirrored.Applied = nil
	mirrored.Duel = r.Duel.Mirror()
	mirrored.Ships = make([]dto.CombatShipDTO, len(r.Ships))
	for i, sh := range r.Ships {
		if sh.Side == "a" {
			sh.Side = "b"
		} else {
			sh.Side = "a"
		}
		mirrored.Ships[i] = sh
	}
	rep := dto.FleetCombatReportDTO{
		At:          time.Now().UTC(),
		Kind:        "pvp",
		Side:        "defense",
		Enemy:       attackerName,
		Result:      &mirrored,
		MilitiaLost: garrisonLost,
	}
	if r.Winner == "fleet_a" && len(loot) > 0 {
		rep.Loot = map[string]float64{}
		for k, v := range loot {
			rep.Loot[string(k)] = v
		}
	}
	if err := mail.CombatReport(db, defenderID, &rep); err != nil {
		logger.Warn("[MAIL] defense report not saved", "player_id", defenderID, "error", err)
	}
}

// islandOwnerName : nom du joueur propriétaire d'une île (pour le rapport).
func islandOwnerName(db *gorm.DB, islandID uuid.UUID) string {
	var island domain.Island
	if err := db.Preload("Player").First(&island, "id = ?", islandID).Error; err == nil && island.Player.Username != "" {
		return island.Player.Username
	}
	return "un joueur"
}

// fleetWiped : une flotte dont tous les navires ont coulé n'a
// plus rien à ramener : elle redevient simplement disponible au port.
func fleetWiped(fleet *domain.Fleet) bool {
	if len(fleet.Ships) > 0 {
		return false
	}
	fleet.State = domain.FleetStateIdle
	fleet.FreeNav = false
	fleet.TargetX = nil
	fleet.TargetY = nil
	fleet.TargetPveID = nil
	fleet.TargetIslandID = nil
	return true
}
