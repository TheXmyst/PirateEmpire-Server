package engine

import (
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/counters"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// week_event_counters.go : compteurs de l'événement « Capitaine de la
// semaine » (13/12/2026) qui dépendent de la flotte : le capitaine de la
// semaine commande-t-il un des navires ?

// weekCaptainAboard : le capitaine de la semaine est capitaine d'un navire
// de la flotte (amiral ou second).
func weekCaptainAboard(db *gorm.DB, fleet *domain.Fleet, playerID uuid.UUID) bool {
	if fleet == nil {
		return false
	}
	week, _ := economy.WeekCaptainFor(playerID, time.Now())
	if week.TemplateID == "" {
		return false
	}
	byID := map[uuid.UUID]string{}
	for _, c := range fleetPlayerCaptains(db, fleet) {
		byID[c.ID] = c.TemplateID
	}
	for _, s := range fleet.Ships {
		if s.CaptainID != nil && byID[*s.CaptainID] == week.TemplateID {
			return true
		}
	}
	return false
}

// weekCaptainCommands : le capitaine de la semaine commande la flotte (c'est
// lui qui fait le duel).
func weekCaptainCommands(db *gorm.DB, fleet *domain.Fleet, playerID uuid.UUID) bool {
	week, _ := economy.WeekCaptainFor(playerID, time.Now())
	c := economy.FleetCaptain(fleet, fleetPlayerCaptains(db, fleet))
	return c != nil && week.TemplateID != "" && c.TemplateID == week.TemplateID
}

// countWeekSeaWin : victoire en mer (cible normale ou élite de niveau level,
// 0 = pas une élite).
func countWeekSeaWin(db *gorm.DB, fleet *domain.Fleet, playerID uuid.UUID, eliteLevel int) {
	if eliteLevel >= 2 {
		counters.Add(db, playerID, economy.CounterElite2Wins, 1)
	}
	if !weekCaptainAboard(db, fleet, playerID) {
		return
	}
	counters.Add(db, playerID, economy.CounterWeekCptSeaWins, 1)
	if eliteLevel >= 1 {
		counters.Add(db, playerID, economy.CounterWeekCptEliteWins, 1)
	}
	if eliteLevel >= 2 {
		counters.Add(db, playerID, economy.CounterWeekCptElite2Wins, 1)
	}
}
