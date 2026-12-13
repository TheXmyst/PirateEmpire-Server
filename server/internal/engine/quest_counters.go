package engine

import (
	"github.com/TheXmyst/Sea-Dogs/server/internal/counters"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// countDuelWon : un duel de capitaines gagné compte pour les quêtes
// (score > 0,5 du point de vue du joueur).
func countDuelWon(db *gorm.DB, playerID uuid.UUID, fleet *domain.Fleet, duel *economy.DuelResult) {
	if duel == nil || duel.Score <= 0.5 {
		return
	}
	counters.Add(db, playerID, economy.QuestCounterDuelsWon, 1)
	if weekCaptainCommands(db, fleet, playerID) {
		counters.Add(db, playerID, economy.CounterWeekCptDuelsWon, 1)
	}
}
