// Package counters : compteurs d'événements des joueurs pour les quêtes
// (table player_counters). Un compteur n'échoue jamais une action de jeu :
// une erreur est seulement journalisée.
//
// Ce paquet ne dépend que de domain, pour pouvoir être appelé depuis le
// moteur (combats), les événements (boss) et l'API sans cycle d'import.
package counters

import (
	"fmt"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Hook : appelé après chaque Add réussi (quêtes du jour, pass…).
type Hook func(db *gorm.DB, playerID uuid.UUID, name string, n float64)

var (
	hooksMu sync.RWMutex
	hooks   []Hook
)

// OnAdd enregistre une fonction appelée après chaque ajout.
func OnAdd(h Hook) {
	hooksMu.Lock()
	hooks = append(hooks, h)
	hooksMu.Unlock()
}

// Notify prévient les hooks sans rien écrire (compteurs gardés ailleurs,
// comme les vieilles colonnes quest_* de players).
func Notify(db *gorm.DB, playerID uuid.UUID, name string, n float64) {
	hooksMu.RLock()
	hs := append([]Hook(nil), hooks...)
	hooksMu.RUnlock()
	for _, h := range hs {
		h(db, playerID, name, n)
	}
}

// Add ajoute n au compteur name du joueur.
func Add(db *gorm.DB, playerID uuid.UUID, name string, n float64) {
	if db == nil || n <= 0 || playerID == uuid.Nil || name == "" {
		return
	}
	row := domain.PlayerCounter{PlayerID: playerID, Counter: name, Value: n}
	err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "player_id"}, {Name: "counter"}},
		DoUpdates: clause.Assignments(map[string]interface{}{"value": gorm.Expr("value + ?", n)}),
	}).Create(&row).Error
	if err != nil {
		fmt.Printf("[COUNTERS] %s not updated for %s: %v\n", name, playerID, err)
		return
	}
	Notify(db, playerID, name, n)
}

// Max garde la plus grande valeur vue (ex. flottes en mer en même temps).
func Max(db *gorm.DB, playerID uuid.UUID, name string, v float64) {
	if db == nil || v <= 0 || playerID == uuid.Nil || name == "" {
		return
	}
	row := domain.PlayerCounter{PlayerID: playerID, Counter: name, Value: v}
	err := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "player_id"}, {Name: "counter"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"value": gorm.Expr("CASE WHEN value < ? THEN ? ELSE value END", v, v),
		}),
	}).Create(&row).Error
	if err != nil {
		fmt.Printf("[COUNTERS] max %s not updated for %s: %v\n", name, playerID, err)
	}
}

// Load renvoie tous les compteurs du joueur (vide si la table manque).
func Load(db *gorm.DB, playerID uuid.UUID) map[string]float64 {
	out := map[string]float64{}
	var rows []domain.PlayerCounter
	if err := db.Where("player_id = ?", playerID).Find(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		out[r.Counter] = r.Value
	}
	return out
}
