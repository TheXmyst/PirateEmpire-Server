package api

import (
	"fmt"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// injuredCaptainBlock : un capitaine blessé ne prend pas la mer. Renvoie le
// message d'erreur si un navire de la flotte a un capitaine blessé, "" sinon.
func injuredCaptainBlock(db *gorm.DB, fleet *domain.Fleet) string {
	if fleet == nil || len(fleet.Ships) == 0 {
		return ""
	}
	var shipIDs, capIDs []uuid.UUID
	for _, s := range fleet.Ships {
		shipIDs = append(shipIDs, s.ID)
		if s.CaptainID != nil {
			capIDs = append(capIDs, *s.CaptainID)
		}
	}
	now := time.Now()
	q := db.Model(&domain.Captain{}).Where("injured_until > ?", now)
	if len(capIDs) > 0 {
		q = q.Where("id IN ? OR assigned_ship_id IN ?", capIDs, shipIDs)
	} else {
		q = q.Where("assigned_ship_id IN ?", shipIDs)
	}
	var c domain.Captain
	if err := q.First(&c).Error; err != nil {
		return ""
	}
	left := time.Until(*c.InjuredUntil).Round(time.Minute)
	if left < time.Minute {
		left = time.Minute
	}
	return fmt.Sprintf("%s est blessé (encore %s). Attends sa guérison à l'Infirmerie ou retire-le du navire.",
		c.Name, humanLeft(left))
}

func humanLeft(d time.Duration) string {
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%d h %02d", h, m)
	case h > 0:
		return fmt.Sprintf("%d h", h)
	default:
		return fmt.Sprintf("%d min", m)
	}
}
