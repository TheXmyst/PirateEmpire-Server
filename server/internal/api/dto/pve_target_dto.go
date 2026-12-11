package dto

import "time"

// PveTargetDTO represents a PVE target for API responses with string UUIDs
type PveTargetDTO struct {
	ID           string      `json:"id"`
	LegacyID     string      `json:"legacy_id,omitempty"`
	X            int         `json:"x"`
	Y            int         `json:"y"`
	Tier         int         `json:"tier"`
	Name         string      `json:"name"`
	RealX        float64     `json:"real_x"`
	RealY        float64     `json:"real_y"`
	TargetX      float64     `json:"target_x"`
	TargetY      float64     `json:"target_y"`
	Speed        float64     `json:"speed"`
	NextChangeAt time.Time   `json:"next_change_at,omitempty"`
	Wreck        bool        `json:"wreck,omitempty"` // Navire perdu du tutoriel
	Ships        []string    `json:"ships,omitempty"` // composition (types de navires)
	Captain      *CaptainDTO `json:"captain,omitempty"`

	// Boss de l'événement quotidien (internal/events) : IsBoss + son état.
	IsBoss bool `json:"is_boss,omitempty"`
	// Ennemi d'élite (11/12/2026) : id, niveau (1 à 3) et dessin (« kraken »).
	Elite       string       `json:"elite,omitempty"`
	EliteLevel  int          `json:"elite_level,omitempty"`
	EliteSprite string       `json:"elite_sprite,omitempty"`
	Boss        *BossInfoDTO `json:"boss,omitempty"`
}

// BossInfoDTO : l'état du boss vu par un joueur (barre de PV, essais).
type BossInfoDTO struct {
	HP           float64   `json:"hp"`
	HPMax        float64   `json:"hp_max"`
	EndsAt       time.Time `json:"ends_at"`
	AttemptsUsed int       `json:"attempts_used"` // attaques déjà portées
	InFlight     int       `json:"in_flight"`     // flottes en route vers le boss
	AttemptsMax  int       `json:"attempts_max"`
	Crew         string    `json:"crew"`      // équipage du boss aujourd'hui
	WeakTo       string    `json:"weak_to"`   // type d'équipage avantagé (x1,15)
	Tiers        []int     `json:"tiers"`     // paliers en % (25, 50, 75, 100)
	MyDamage     float64   `json:"my_damage"` // mes dégâts de la journée
	Rank         int       `json:"rank"`      // ma place au classement (0 = pas encore)
	Players      int       `json:"players"`   // joueurs qui ont attaqué
}
