package engine

import (
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// islandTechMods : technologies du propriétaire d'une île (technos Combat,
// butin, réparation...).
func islandTechMods(db *gorm.DB, islandID uuid.UUID) economy.TechModifiers {
	var isl domain.Island
	if err := db.Preload("Player").Select("id", "player_id").First(&isl, "id = ?", islandID).Error; err != nil {
		return economy.ComputeTechModifiers(nil)
	}
	return economy.PlayerTechMods(&isl.Player)
}
