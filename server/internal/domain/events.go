package domain

import (
	"time"

	"github.com/google/uuid"
)

// EventInstance : une apparition d'un événement (ex. le boss de midi).
// Voir internal/events et configs/events.json.
type EventInstance struct {
	ID        uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	EventID   string     `json:"event_id" gorm:"index"` // "world_boss"
	Day       string     `json:"day" gorm:"index"`      // jour (heure de Paris) AAAA-MM-JJ
	Manual    bool       `json:"manual"`                // lancé par un admin (ne compte pas pour l'auto-ajustement)
	StartsAt  time.Time  `json:"starts_at"`
	EndsAt    time.Time  `json:"ends_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`  // fin réelle (boss tué ou temps écoulé)
	Status    string     `json:"status" gorm:"index"` // "active" ou "ended"
	X         float64    `json:"x"`
	Y         float64    `json:"y"`
	HPMax     float64    `json:"hp_max"`
	HP        float64    `json:"hp"`
	Factor    float64    `json:"factor"` // facteur de PV utilisé
	Crew      string     `json:"crew"`   // équipage du boss (tournante du triangle)
	Killed    bool       `json:"killed"`
	Rewarded  bool       `json:"rewarded"` // récompenses et classement envoyés
	CreatedAt time.Time  `json:"created_at"`
}

// EventAttempt : une attaque d'un joueur contre un boss.
type EventAttempt struct {
	ID         uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	InstanceID uuid.UUID `json:"instance_id" gorm:"type:uuid;index"`
	PlayerID   uuid.UUID `json:"player_id" gorm:"type:uuid;index"`
	PlayerName string    `json:"player_name"`
	FleetID    uuid.UUID `json:"fleet_id" gorm:"type:uuid"`
	Damage     float64   `json:"damage"`
	CreatedAt  time.Time `json:"created_at"`
}

// PlayerActivity : dernière fois qu'un joueur a utilisé le jeu (sert à
// savoir combien de joueurs sont actifs pour calibrer le boss).
type PlayerActivity struct {
	PlayerID   uuid.UUID `json:"player_id" gorm:"type:uuid;primaryKey"`
	LastSeenAt time.Time `json:"last_seen_at" gorm:"index"`
}
