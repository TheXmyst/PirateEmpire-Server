package dto

import "time"

// FleetCombatReportDTO : dernier combat d'une flotte, affiché au joueur
// (fenêtre « Résultat du combat ») quand il en découvre un nouveau.
type FleetCombatReportDTO struct {
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`  // "pve" ou "pvp"
	Enemy string    `json:"enemy"` // nom de la cible (ou de l'attaquant en défense)
	// Side : "defense" quand c'est notre île qui a été attaquée (le rapport
	// est alors vu de notre côté : A = nous, B = l'attaquant).
	Side   string             `json:"side,omitempty"`
	Result *CombatResultDTO   `json:"result"`
	Loot   map[string]float64 `json:"loot,omitempty"`

	MilitiaLost         int        `json:"militia_lost,omitempty"`
	LootLeft            float64    `json:"loot_left,omitempty"` // butin laissé faute de place
	CaptainName         string     `json:"captain_name,omitempty"`
	CaptainInjuredUntil *time.Time `json:"captain_injured_until,omitempty"`

	// Élite battue (11/12/2026) : objets mis dans le Sac (id -> quantité) et
	// fragments du capitaine de la semaine.
	Items      map[string]int    `json:"items,omitempty"`
	ItemNames  map[string]string `json:"item_names,omitempty"` // id -> nom affiché
	Shards     int               `json:"shards,omitempty"`
	ShardsName string            `json:"shards_name,omitempty"`

	// Boss : attaque contre le boss de l'événement (Kind "boss").
	Boss *BossReportDTO `json:"boss,omitempty"`
}

// BossReportDTO : résultat d'une attaque contre le boss.
type BossReportDTO struct {
	Damage       float64 `json:"damage"` // dégâts de cette attaque
	HP           float64 `json:"hp"`     // PV restants après l'attaque
	HPMax        float64 `json:"hp_max"`
	MyDamage     float64 `json:"my_damage"` // total de mes dégâts aujourd'hui
	AttemptsUsed int     `json:"attempts_used"`
	AttemptsMax  int     `json:"attempts_max"`
	Killed       bool    `json:"killed"` // le boss est tombé sur cette attaque
	Crew         string  `json:"crew"`
	WeakTo       string  `json:"weak_to"`
	Note         string  `json:"note,omitempty"` // ex. « l'événement était terminé »
}
