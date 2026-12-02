package dto

import "time"

// FleetCombatReportDTO : dernier combat d'une flotte, affiché au joueur
// (fenêtre « Résultat du combat ») quand il en découvre un nouveau.
type FleetCombatReportDTO struct {
	At     time.Time          `json:"at"`
	Kind   string             `json:"kind"`  // "pve" ou "pvp"
	Enemy  string             `json:"enemy"` // nom de la cible (ou de l'attaquant en défense)
	// Side : "defense" quand c'est notre île qui a été attaquée (le rapport
	// est alors vu de notre côté : A = nous, B = l'attaquant).
	Side   string             `json:"side,omitempty"`
	Result *CombatResultDTO   `json:"result"`
	Loot   map[string]float64 `json:"loot,omitempty"`

	MilitiaLost         int        `json:"militia_lost,omitempty"`
	LootLeft            float64    `json:"loot_left,omitempty"` // butin laissé faute de place
	CaptainName         string     `json:"captain_name,omitempty"`
	CaptainInjuredUntil *time.Time `json:"captain_injured_until,omitempty"`
}
