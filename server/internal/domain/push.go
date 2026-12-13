package domain

import (
	"time"

	"github.com/google/uuid"
)

// PushDevice : un téléphone qui reçoit les notifications d'un joueur
// (appli Android, jeton Firebase). Un joueur peut en avoir plusieurs ; un
// jeton n'appartient qu'à un joueur (le dernier connecté sur ce téléphone).
type PushDevice struct {
	Token     string    `json:"-" gorm:"primaryKey;size:512"`
	PlayerID  uuid.UUID `json:"-" gorm:"type:uuid;index"`
	Platform  string    `json:"platform" gorm:"size:16"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PushSettings : ce que le joueur veut recevoir (menu Réglages >
// Notifications). Pas de ligne = tout activé sauf la nuit calme.
type PushSettings struct {
	PlayerID   uuid.UUID `json:"-" gorm:"type:uuid;primaryKey"`
	Builds     bool      `json:"builds"`      // bâtiment, recherche, navire terminé
	Fleets     bool      `json:"fleets"`      // flotte rentrée au port
	PvP        bool      `json:"pvp"`         // flotte ennemie en approche, île attaquée
	Social     bool      `json:"social"`      // demandes d'ami, invitations de guilde
	Messages   bool      `json:"messages"`    // messages privés, cadeaux, annonces
	Daily      bool      `json:"daily"`       // rappel de la récompense du jour (19 h)
	QuietNight bool      `json:"quiet_night"` // rien de 23 h à 8 h (sauf attaque)
	// LastReminderDay : dernier jour (heure de Paris) où le rappel est parti.
	LastReminderDay string `json:"-" gorm:"size:10;default:''"`
	// LastWeekCaptainDay : lundi (heure de Paris) de la dernière annonce du
	// capitaine de la semaine.
	LastWeekCaptainDay string `json:"-" gorm:"size:10;default:''"`
}

// DefaultPushSettings : réglages d'un joueur qui n'a rien touché.
func DefaultPushSettings(id uuid.UUID) PushSettings {
	return PushSettings{PlayerID: id, Builds: true, Fleets: true, PvP: true, Social: true, Messages: true, Daily: true}
}
