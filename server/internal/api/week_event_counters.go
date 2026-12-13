package api

import (
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/counters"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// countWeekCaptain : +1 au compteur si templateID est le capitaine de la
// semaine du joueur (événement « Capitaine de la semaine »).
func countWeekCaptain(db *gorm.DB, playerID uuid.UUID, templateID, counter string) {
	if templateID == "" {
		return
	}
	if week, _ := economy.WeekCaptainFor(playerID, time.Now()); week.TemplateID == templateID {
		counters.Add(db, playerID, counter, 1)
	}
}
