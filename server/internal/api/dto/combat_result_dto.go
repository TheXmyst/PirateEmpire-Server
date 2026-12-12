package dto

// CombatResultDTO represents combat result with string UUIDs for API responses
type CombatResultDTO struct {
	FleetAID          string           `json:"fleet_a_id"`
	FleetBID          string           `json:"fleet_b_id"`
	Winner            string           `json:"winner"`
	Rounds            []CombatRoundDTO `json:"rounds"`
	ShipsDestroyedA   []string         `json:"ships_destroyed_a"`
	ShipsDestroyedB   []string         `json:"ships_destroyed_b"`
	CaptainInjuredA   *string          `json:"captain_injured_a,omitempty"`
	CaptainInjuredB   *string          `json:"captain_injured_b,omitempty"`
	Applied           []string         `json:"applied,omitempty"`
	// Duel des capitaines avant la bataille (nil : pas de duel).
	Duel *DuelReportDTO `json:"duel,omitempty"`
	// Navires engagés et créature d'élite : pour rejouer le combat en animation.
	Ships       []CombatShipDTO `json:"ships,omitempty"`
	EnemySprite string          `json:"enemy_sprite,omitempty"`
}

// CombatShipDTO : un navire au début du combat (Side "a" ou "b").
type CombatShipDTO struct {
	ID    string  `json:"id"`
	Side  string  `json:"side"`
	Type  string  `json:"type"`
	Name  string  `json:"name"`
	HP    float64 `json:"hp"`
	MaxHP float64 `json:"max_hp"`
}

// DuelStatsDTO : stats de duel d'un capitaine (Crit en %).
type DuelStatsDTO struct {
	HP   int     `json:"hp"`
	Atk  int     `json:"atk"`
	Def  int     `json:"def"`
	Spd  int     `json:"spd"`
	Crit float64 `json:"crit"`
}

// DuelHitDTO : un coup du duel ("a" ou "b" attaque).
type DuelHitDTO struct {
	Attacker string `json:"attacker"`
	Damage   int    `json:"damage"`
	Crit     bool   `json:"crit,omitempty"`
	Dodged   bool   `json:"dodged,omitempty"`
	HPAfter  int    `json:"hp_after"`
}

// DuelRoundDTO : une manche du duel.
type DuelRoundDTO struct {
	Number int          `json:"number"`
	Hits   []DuelHitDTO `json:"hits"`
}

// DuelReportDTO : déroulé du duel des capitaines (score du point de vue de A).
type DuelReportDTO struct {
	NameA        string         `json:"name_a,omitempty"`
	NameB        string         `json:"name_b,omitempty"`
	StatsA       DuelStatsDTO   `json:"stats_a"`
	StatsB       DuelStatsDTO   `json:"stats_b"`
	HPLeftA      int            `json:"hp_left_a"`
	HPLeftB      int            `json:"hp_left_b"`
	Rounds       []DuelRoundDTO `json:"rounds,omitempty"`
	KO           string         `json:"ko,omitempty"`
	Score        float64        `json:"score"`
	DamageBonusA float64        `json:"damage_bonus_a"`
	DamageBonusB float64        `json:"damage_bonus_b"`
	Note         string         `json:"note,omitempty"`
}

// Mirror : le même duel vu de l'autre camp (A <-> B).
func (d *DuelReportDTO) Mirror() *DuelReportDTO {
	if d == nil {
		return nil
	}
	m := *d
	m.NameA, m.NameB = d.NameB, d.NameA
	m.StatsA, m.StatsB = d.StatsB, d.StatsA
	m.HPLeftA, m.HPLeftB = d.HPLeftB, d.HPLeftA
	m.DamageBonusA, m.DamageBonusB = d.DamageBonusB, d.DamageBonusA
	m.Score = 1 - d.Score
	swap := map[string]string{"a": "b", "b": "a"}
	m.KO = swap[d.KO]
	m.Rounds = make([]DuelRoundDTO, len(d.Rounds))
	for i, r := range d.Rounds {
		nr := DuelRoundDTO{Number: r.Number, Hits: make([]DuelHitDTO, len(r.Hits))}
		for j, h := range r.Hits {
			h.Attacker = swap[h.Attacker]
			nr.Hits[j] = h
		}
		m.Rounds[i] = nr
	}
	return &m
}

// CombatRoundDTO represents a single combat round with string UUIDs
type CombatRoundDTO struct {
	RoundNumber int              `json:"round_number"`
	Attacks     []CombatAttackDTO `json:"attacks"`
	ShipsAliveA int              `json:"ships_alive_a"`
	ShipsAliveB int              `json:"ships_alive_b"`
}

// CombatAttackDTO represents a single attack with string UUIDs
type CombatAttackDTO struct {
	AttackerID     string  `json:"attacker_id"`
	AttackerType   string  `json:"attacker_type"`
	TargetID       string  `json:"target_id"`
	TargetType     string  `json:"target_type"`
	BaseDamage     float64 `json:"base_damage"`
	EngagementMult float64 `json:"engagement_mult"`
	CaptainBonus   float64 `json:"captain_bonus"`
	RPSMultiplier  float64 `json:"rps_multiplier"`
	RandomFactor   float64 `json:"random_factor"`
	DamageDealt    float64 `json:"damage_dealt"`
	// Dégâts vraiment subis, tir esquivé, cible coulée (pour l'animation).
	DamageTaken     float64 `json:"damage_taken,omitempty"`
	Missed          bool    `json:"missed,omitempty"`
	TargetDestroyed bool    `json:"target_destroyed,omitempty"`
}
