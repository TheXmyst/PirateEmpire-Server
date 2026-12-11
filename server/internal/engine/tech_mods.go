package engine

import (
	"sync"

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

// techCache : technos de chaque île, mises à jour à chaque tick de l'île
// (tickIsland). Sert aux flottes en attaque, qui avancent hors de leur île.
var techCache sync.Map // uuid.UUID (île) -> economy.TechModifiers

// cachedTechMods : technos d'une île (aucune si l'île n'a pas encore tourné).
func cachedTechMods(islandID uuid.UUID) economy.TechModifiers {
	if v, ok := techCache.Load(islandID); ok {
		return v.(economy.TechModifiers)
	}
	return economy.ComputeTechModifiers(nil)
}
