package engine

import (
	"encoding/json"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// setCombatReport range le résultat du combat dans la flotte (sauvegardé avec
// elle) : le client l'affiche dès qu'il en voit un nouveau.
func setCombatReport(fleet *domain.Fleet, kind, enemy string, res *economy.CombatResult, loot map[domain.ResourceType]float64) {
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
	if data, err := json.Marshal(rep); err == nil {
		fleet.LastCombatJSON = data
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
