// Package activity : retient quand chaque joueur a utilisé le jeu pour la
// dernière fois (table player_activities), sans écrire en base à chaque
// requête : Touch note en mémoire, Flush écrit (au plus une fois par heure et
// par joueur), appelé par le moteur.
package activity

import (
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// writeEvery : un joueur n'est réécrit en base qu'une fois par heure.
const writeEvery = time.Hour

var (
	mu      sync.Mutex
	seen    = map[uuid.UUID]time.Time{} // dernier passage
	written = map[uuid.UUID]time.Time{} // dernier passage écrit en base
)

// Touch : le joueur vient d'utiliser le jeu.
func Touch(playerID uuid.UUID) {
	if playerID == uuid.Nil {
		return
	}
	now := time.Now().UTC()
	mu.Lock()
	seen[playerID] = now
	mu.Unlock()
}

// Flush écrit les passages récents qui ne sont pas encore en base.
func Flush(db *gorm.DB) error {
	mu.Lock()
	var rows []domain.PlayerActivity
	for id, at := range seen {
		if w, ok := written[id]; ok && at.Sub(w) < writeEvery {
			continue
		}
		rows = append(rows, domain.PlayerActivity{PlayerID: id, LastSeenAt: at})
	}
	mu.Unlock()
	if len(rows) == 0 {
		return nil
	}
	err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "player_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"last_seen_at"}),
	}).Create(&rows).Error
	if err != nil {
		return err
	}
	mu.Lock()
	for _, r := range rows {
		written[r.PlayerID] = r.LastSeenAt
	}
	mu.Unlock()
	return nil
}

// ActiveSince : joueurs passés depuis since (base + mémoire).
func ActiveSince(db *gorm.DB, since time.Time) []uuid.UUID {
	set := map[uuid.UUID]bool{}
	var rows []domain.PlayerActivity
	db.Where("last_seen_at >= ?", since).Find(&rows)
	for _, r := range rows {
		set[r.PlayerID] = true
	}
	mu.Lock()
	for id, at := range seen {
		if !at.Before(since) {
			set[id] = true
		}
	}
	mu.Unlock()
	out := make([]uuid.UUID, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out
}

// LastSeen : dernier passage connu en mémoire (zéro si aucun depuis le
// démarrage du serveur).
func LastSeen(playerID uuid.UUID) time.Time {
	mu.Lock()
	defer mu.Unlock()
	return seen[playerID]
}
