package engine

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/counters"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/events"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// handleBossArrival : une flotte arrive au contact du boss de l'événement
// (internal/events). Le boss ne rend pas les coups : on compte les dégâts,
// on montre le rapport, et la flotte rentre. Si le boss est déjà parti, la
// flotte rentre sans perdre d'attaque.
func handleBossArrival(db *gorm.DB, fleet *domain.Fleet, playerID uuid.UUID, target *economy.PveTarget) {
	captain := economy.FleetCaptain(fleet, fleetPlayerCaptains(db, fleet))
	name := fleet.Island.Player.Username
	if name == "" {
		var p domain.Player
		if err := db.Select("id", "username").First(&p, "id = ?", playerID).Error; err == nil {
			name = p.Username
		}
	}
	rep, res, err := events.Attack(db, playerID, name, fleet, captain, time.Now())
	if err != nil || rep == nil {
		fmt.Printf("[EVENTS] attaque annulée fleet=%s : %v\n", fleet.Name, err)
		returnHome(db, fleet)
		return
	}
	countDuelWon(db, playerID, fleet, res.Duel)
	if weekCaptainAboard(db, fleet, playerID) {
		counters.Add(db, playerID, economy.CounterWeekCptBossAttacks, 1)
	}
	report := dto.FleetCombatReportDTO{
		At:     time.Now().UTC(),
		Kind:   "boss",
		Enemy:  target.Name,
		Result: res.ToDTO(),
		Boss:   rep,
	}
	if data, err := json.Marshal(report); err == nil {
		fleet.LastCombatJSON = data
	}
	returnHome(db, fleet)
}
