// Package profile : avatars des joueurs (portrait d'un capitaine débloqué).
package profile

import (
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// AvatarsFor renvoie l'avatar (template_id) de chaque joueur donné : celui
// qu'il a choisi, sinon son premier capitaine obtenu. Un joueur sans
// capitaine n'est pas dans la map (le client dessine son initiale).
// Deux requêtes au plus, quel que soit le nombre de joueurs.
func AvatarsFor(db *gorm.DB, ids []uuid.UUID) map[uuid.UUID]string {
	out := make(map[uuid.UUID]string, len(ids))
	if len(ids) == 0 {
		return out
	}
	var ps []domain.Player
	db.Select("id, avatar").Where("id IN ?", ids).Find(&ps)
	var missing []uuid.UUID
	for _, p := range ps {
		if p.Avatar != "" {
			out[p.ID] = p.Avatar
		} else {
			missing = append(missing, p.ID)
		}
	}
	if len(missing) == 0 {
		return out
	}
	var caps []domain.Captain
	db.Select("player_id, template_id, created_at").Where("player_id IN ? AND template_id <> ''", missing).
		Order("created_at ASC").Find(&caps)
	for _, c := range caps {
		if _, ok := out[c.PlayerID]; !ok {
			out[c.PlayerID] = c.TemplateID
		}
	}
	return out
}

// Owns : le joueur a-t-il débloqué ce capitaine ?
func Owns(db *gorm.DB, playerID uuid.UUID, templateID string) bool {
	var n int64
	db.Model(&domain.Captain{}).Where("player_id = ? AND template_id = ?", playerID, templateID).Count(&n)
	return n > 0
}
