package economy

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/gamedata"
	"github.com/google/uuid"
)

const (
	MaxCombatRounds = 12 // manches max (12 depuis le 11/12/2026)
)

// CombatResult represents the final result of a naval combat
type CombatResult struct {
	FleetAID        string        `json:"fleet_a_id"`
	FleetBID        string        `json:"fleet_b_id"`
	Winner          string        `json:"winner"`                      // "fleet_a", "fleet_b", or "draw"
	Rounds          []CombatRound `json:"rounds"`                      // All combat rounds
	ShipsDestroyedA []uuid.UUID   `json:"ships_destroyed_a"`           // Ships destroyed from Fleet A
	ShipsDestroyedB []uuid.UUID   `json:"ships_destroyed_b"`           // Ships destroyed from Fleet B
	CaptainInjuredA *uuid.UUID    `json:"captain_injured_a,omitempty"` // Captain injured from Fleet A (if flagship destroyed)
	CaptainInjuredB *uuid.UUID    `json:"captain_injured_b,omitempty"` // Captain injured from Fleet B (if flagship destroyed)
	Applied         []string      `json:"applied,omitempty"`           // Debug notes

	// HullAfter : coque de chaque navire à la fin (PV de la coque, sans les
	// bonus du capitaine et des technos). Les dégâts restent sur les navires
	// des joueurs depuis le 11/12/2026 (voir ApplyHullDamage).
	HullAfter map[uuid.UUID]float64 `json:"hull_after,omitempty"`

	// Duel des capitaines joué avant la bataille (nil : pas de duel).
	Duel *DuelResult `json:"duel,omitempty"`

	// Ships : les navires engagés au début du combat (les deux camps). Sert au
	// client pour rejouer le combat en animation (12/12/2026).
	Ships []CombatShip `json:"ships,omitempty"`
	// EnemySprite : élite PvE (« megalodon », « leviathan », « kraken ») : le
	// client dessine la créature au lieu des navires ennemis.
	EnemySprite string `json:"enemy_sprite,omitempty"`

	// EnemyHealthLeftA : part (0-1) de la coque de la flotte B encore debout à
	// la fin. Sert à mesurer l'intensité d'une défaite de A.
	EnemyHealthLeftA float64 `json:"enemy_health_left_a"`

	// Rempli après le combat (engine.applyFleetLosses) pour le rapport.
	MilitiaLostA         int        `json:"militia_lost_a,omitempty"`
	CaptainInjuredUntilA *time.Time `json:"captain_injured_until_a,omitempty"`
	CaptainInjuredNameA  string     `json:"captain_injured_name_a,omitempty"`
	LootLeftA            float64    `json:"loot_left_a,omitempty"` // butin laissé faute de place dans la cale
}

// CombatShip : un navire au début du combat (Side "a" ou "b"). HP = coque de
// départ, MaxHP = coque pleine (bonus du capitaine et des technos compris).
type CombatShip struct {
	ID    uuid.UUID `json:"id"`
	Side  string    `json:"side"`
	Type  string    `json:"type"`
	Name  string    `json:"name"`
	HP    float64   `json:"hp"`
	MaxHP float64   `json:"max_hp"`
}

// combatRoster : la liste des navires engagés, pour l'animation du combat.
func combatRoster(shipsA, shipsB []*ShipCombatState) []CombatShip {
	out := make([]CombatShip, 0, len(shipsA)+len(shipsB))
	add := func(side string, list []*ShipCombatState) {
		for _, st := range list {
			max := st.Ship.MaxHealth + math.Max(0, st.BonusHP)
			if max < st.StartHealth {
				max = st.StartHealth
			}
			out = append(out, CombatShip{ID: st.Ship.ID, Side: side, Type: st.Ship.Type, Name: st.Ship.Name, HP: st.StartHealth, MaxHP: max})
		}
	}
	add("a", shipsA)
	add("b", shipsB)
	return out
}

// CombatRound represents a single round of combat
type CombatRound struct {
	RoundNumber int            `json:"round_number"`
	Attacks     []CombatAttack `json:"attacks"`       // All attacks in this round
	ShipsAliveA int            `json:"ships_alive_a"` // Ships alive in Fleet A after this round
	ShipsAliveB int            `json:"ships_alive_b"` // Ships alive in Fleet B after this round
}

// CombatAttack represents a single attack in a round
type CombatAttack struct {
	AttackerID         uuid.UUID `json:"attacker_id"`
	AttackerType       string    `json:"attacker_type"`
	TargetID           uuid.UUID `json:"target_id"`
	TargetType         string    `json:"target_type"`
	BaseDamage         float64   `json:"base_damage"`
	EngagementMult     float64   `json:"engagement_mult"`
	CaptainBonus       float64   `json:"captain_bonus"`
	RPSMultiplier      float64   `json:"rps_multiplier"`
	RandomFactor       float64   `json:"random_factor"`
	DamageDealt        float64   `json:"damage_dealt"`
	DamageTaken        float64   `json:"damage_taken"`
	TargetHealthBefore float64   `json:"target_health_before"`
	TargetHealthAfter  float64   `json:"target_health_after"`
	TargetDestroyed    bool      `json:"target_destroyed"`
	Missed             bool      `json:"missed,omitempty"`  // tir esquivé
	Applied            []string  `json:"applied,omitempty"` // Debug notes
}

// ShipCombatState represents a ship's state during combat (runtime only, not persisted)
type ShipCombatState struct {
	Ship           *domain.Ship
	CurrentHealth  float64
	EffectiveSpeed float64
	EffectiveDR    float64
	IsDestroyed    bool
	CombatStats    ShipCombatStats // Pre-computed combat stats
	// DuelBonus : dégâts en plus gagnés par le duel des capitaines (0.10 = +10 %).
	DuelBonus float64
	// Tech : technologies du propriétaire (technos Combat).
	Tech TechModifiers
	// StartHealth : PV au début du combat ; BonusHP : PV en plus (capitaine,
	// technos) qui ne restent pas sur la coque après le combat.
	StartHealth float64
	BonusHP     float64
}

// ExecuteNavalCombat executes a complete naval combat between two fleets
// This is the main entry point for combat simulation
// Returns CombatResult with all rounds, destroyed ships, and injuries
func ExecuteNavalCombat(
	fleetA, fleetB *domain.Fleet,
	captA, captB *domain.Captain,
	engagementResult EngagementResult,
	seed int64, // Deterministic RNG seed
) (CombatResult, error) {
	return ExecuteNavalCombatWithTech(fleetA, fleetB, captA, captB, engagementResult, seed, NewTechModifiers(), NewTechModifiers())
}

// ExecuteNavalCombatWithTech : combat avec les technologies de chaque camp
// (technos Combat : PV, dégâts, entraînements, tactiques).
func ExecuteNavalCombatWithTech(
	fleetA, fleetB *domain.Fleet,
	captA, captB *domain.Captain,
	engagementResult EngagementResult,
	seed int64,
	techA, techB TechModifiers,
) (CombatResult, error) {
	result := CombatResult{
		FleetAID:        fleetA.ID.String(),
		FleetBID:        fleetB.ID.String(),
		Rounds:          make([]CombatRound, 0, MaxCombatRounds),
		ShipsDestroyedA: make([]uuid.UUID, 0),
		ShipsDestroyedB: make([]uuid.UUID, 0),
		Applied:         make([]string, 0),
	}

	// Initialize deterministic RNG
	rng := rand.New(rand.NewSource(seed))

	// Get flagship ships
	flagshipA, _, _ := SelectFlagshipShip(fleetA)
	flagshipB, _, _ := SelectFlagshipShip(fleetB)

	// Initialize combat states for all ships
	shipsA := make([]*ShipCombatState, 0, len(fleetA.Ships))
	for i := range fleetA.Ships {
		ship := &fleetA.Ships[i]
		// Only include ships that are not destroyed
		if ship.State != "Destroyed" {
			// Le capitaine de la flotte agit sur tous ses navires
			combatStats, err := ComputeShipCombatStatsWithCaptain(ship, captA)
			if err != nil {
				return result, fmt.Errorf("failed to compute combat stats for ship %s: %w", ship.ID, err)
			}
			shipsA = append(shipsA, newShipState(ship, combatStats, techA))
		}
	}

	shipsB := make([]*ShipCombatState, 0, len(fleetB.Ships))
	for i := range fleetB.Ships {
		ship := &fleetB.Ships[i]
		// Only include ships that are not destroyed
		if ship.State != "Destroyed" {
			// Le capitaine de la flotte agit sur tous ses navires
			combatStats, err := ComputeShipCombatStatsWithCaptain(ship, captB)
			if err != nil {
				return result, fmt.Errorf("failed to compute combat stats for ship %s: %w", ship.ID, err)
			}
			shipsB = append(shipsB, newShipState(ship, combatStats, techB))
		}
	}

	// Check if we have ships to fight
	if len(shipsA) == 0 || len(shipsB) == 0 {
		if len(shipsA) == 0 && len(shipsB) == 0 {
			result.Winner = "draw"
			result.Applied = append(result.Applied, "Both fleets have no ships")
		} else if len(shipsA) == 0 {
			result.Winner = "fleet_b"
			result.Applied = append(result.Applied, "Fleet A has no ships")
		} else {
			result.Winner = "fleet_a"
			result.Applied = append(result.Applied, "Fleet B has no ships")
		}
		return result, nil
	}

	result.Ships = combatRoster(shipsA, shipsB)

	// Duel des capitaines avant la bataille (choix de Kevin, 07/12) : le
	// gagnant donne à toute sa flotte un bonus de dégâts selon sa marge.
	// Aléa à part pour ne pas changer celui de la bataille.
	duel := RunCaptainDuel(captA, captB, rand.New(rand.NewSource(seed^0x5eaD06)))
	result.Duel = &duel
	for _, s := range shipsA {
		s.DuelBonus = duel.DamageBonusA
	}
	for _, s := range shipsB {
		s.DuelBonus = duel.DamageBonusB
	}
	if duel.DamageBonusA > 0 || duel.DamageBonusB > 0 {
		result.Applied = append(result.Applied, fmt.Sprintf("Captain duel: score A %.0f%%, damage bonus A +%.0f%% / B +%.0f%%",
			duel.Score*100, duel.DamageBonusA*100, duel.DamageBonusB*100))
	}

	// Execute rounds
	for round := 1; round <= MaxCombatRounds; round++ {
		roundResult := executeCombatRound(
			shipsA, shipsB,
			flagshipA, flagshipB,
			captA, captB,
			engagementResult,
			round,
			rng,
		)

		result.Rounds = append(result.Rounds, roundResult)

		// Collect destroyed ships
		for _, attack := range roundResult.Attacks {
			if attack.TargetDestroyed {
				// Determine which fleet the destroyed ship belongs to
				found := false
				for _, shipState := range shipsA {
					if shipState.Ship.ID == attack.TargetID {
						result.ShipsDestroyedA = append(result.ShipsDestroyedA, attack.TargetID)
						found = true
						break
					}
				}
				if !found {
					for _, shipState := range shipsB {
						if shipState.Ship.ID == attack.TargetID {
							result.ShipsDestroyedB = append(result.ShipsDestroyedB, attack.TargetID)
							break
						}
					}
				}
			}
		}

		// Check win condition
		aliveA := countAliveShips(shipsA)
		aliveB := countAliveShips(shipsB)

		if aliveA == 0 && aliveB == 0 {
			result.Winner = "draw"
			result.Applied = append(result.Applied, fmt.Sprintf("Round %d: Both fleets destroyed", round))
			break
		} else if aliveA == 0 {
			result.Winner = "fleet_b"
			result.Applied = append(result.Applied, fmt.Sprintf("Round %d: Fleet A destroyed", round))
			break
		} else if aliveB == 0 {
			result.Winner = "fleet_a"
			result.Applied = append(result.Applied, fmt.Sprintf("Round %d: Fleet B destroyed", round))
			break
		}
	}

	// Temps écoulé : gagne la flotte qui garde la plus grande part de sa
	// coque (avant le 11/12/2026 : le plus de navires, ce qui avantageait
	// les nuées de petits navires).
	if result.Winner == "" {
		shareA, shareB := hullShare(shipsA), hullShare(shipsB)
		switch {
		case shareA > shareB+0.005:
			result.Winner = "fleet_a"
		case shareB > shareA+0.005:
			result.Winner = "fleet_b"
		default:
			result.Winner = "draw"
		}
		result.Applied = append(result.Applied, fmt.Sprintf("Max rounds reached: hull A %.0f%% / B %.0f%% -> %s", shareA*100, shareB*100, result.Winner))
	}

	// Intensité d'une défaite de A : ce qui reste de la flotte B.
	result.EnemyHealthLeftA = hullShare(shipsB)
	result.HullAfter = make(map[uuid.UUID]float64, len(shipsA)+len(shipsB))
	for _, list := range [][]*ShipCombatState{shipsA, shipsB} {
		for _, st := range list {
			hull := 0.0
			if !st.IsDestroyed {
				hull = math.Min(st.Ship.MaxHealth, st.CurrentHealth-math.Max(0, st.BonusHP))
			}
			result.HullAfter[st.Ship.ID] = math.Max(0, hull)
		}
	}

	// Check for captain injuries (if flagship destroyed)
	if flagshipA != nil && captA != nil {
		for _, shipID := range result.ShipsDestroyedA {
			if shipID == flagshipA.ID {
				result.CaptainInjuredA = &captA.ID
				result.Applied = append(result.Applied, fmt.Sprintf("Fleet A flagship destroyed: Captain %s injured", captA.ID))
				break
			}
		}
	}
	if flagshipB != nil && captB != nil {
		for _, shipID := range result.ShipsDestroyedB {
			if shipID == flagshipB.ID {
				result.CaptainInjuredB = &captB.ID
				result.Applied = append(result.Applied, fmt.Sprintf("Fleet B flagship destroyed: Captain %s injured", captB.ID))
				break
			}
		}
	}

	return result, nil
}

// executeCombatRound joue une manche. Depuis l'audit du 11/12/2026, le tir
// est simultané : chaque navire vivant au début de la manche tire, les dégâts
// sont additionnés puis appliqués ensemble. Avant, l'ordre de tir (vitesse
// puis identifiant du navire) décidait d'un combat à flottes égales 9 fois
// sur 10.
func executeCombatRound(
	shipsA, shipsB []*ShipCombatState,
	flagshipA, flagshipB *domain.Ship,
	captA, captB *domain.Captain,
	engagementResult EngagementResult,
	roundNumber int,
	rng *rand.Rand,
) CombatRound {
	round := CombatRound{
		RoundNumber: roundNumber,
		Attacks:     make([]CombatAttack, 0, len(shipsA)+len(shipsB)),
	}

	// Ordre fixe pour l'aléa : A puis B, chacun trié par identifiant.
	order := func(ships []*ShipCombatState) []*ShipCombatState {
		out := make([]*ShipCombatState, 0, len(ships))
		for _, sh := range ships {
			if !sh.IsDestroyed {
				out = append(out, sh)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Ship.ID.String() < out[j].Ship.ID.String() })
		return out
	}
	attackersA, attackersB := order(shipsA), order(shipsB)
	pending := map[*ShipCombatState]float64{}

	fire := func(attackers, enemies []*ShipCombatState, isA bool) {
		for _, attacker := range attackers {
			target := selectTarget(enemies, pending)
			if target == nil {
				return
			}
			attack := executeAttack(attacker, target, flagshipA, flagshipB, captA, captB, engagementResult, isA, rng)
			// Santé avant/après vue depuis le tir (les dégâts tombent en fin de manche).
			attack.TargetHealthBefore = target.CurrentHealth - pending[target]
			pending[target] += attack.DamageTaken
			attack.TargetHealthAfter = math.Max(0, target.CurrentHealth-pending[target])
			attack.TargetDestroyed = attack.TargetHealthAfter <= 0 && attack.TargetHealthBefore > 0
			round.Attacks = append(round.Attacks, attack)
		}
	}
	fire(attackersA, shipsB, true)
	fire(attackersB, shipsA, false)

	for target, dmg := range pending {
		target.CurrentHealth -= dmg
		if target.CurrentHealth <= 0 {
			target.CurrentHealth = 0
			target.IsDestroyed = true
		}
	}

	round.ShipsAliveA = countAliveShips(shipsA)
	round.ShipsAliveB = countAliveShips(shipsB)
	return round
}

// selectTarget : le navire ennemi vivant le plus abîmé (dégâts déjà promis
// dans la manche compris), puis le plus petit identifiant.
func selectTarget(targets []*ShipCombatState, pending map[*ShipCombatState]float64) *ShipCombatState {
	var best *ShipCombatState
	bestHP := 0.0
	for _, t := range targets {
		if t.IsDestroyed {
			continue
		}
		hp := t.CurrentHealth - pending[t]
		if hp <= 0 {
			continue
		}
		if best == nil || hp < bestHP || (hp == bestHP && t.Ship.ID.String() < best.Ship.ID.String()) {
			best, bestHP = t, hp
		}
	}
	if best == nil {
		// Tout est déjà condamné : on tire quand même sur le plus abîmé.
		for _, t := range targets {
			if t.IsDestroyed {
				continue
			}
			if best == nil || t.CurrentHealth < best.CurrentHealth {
				best = t
			}
		}
	}
	return best
}

// Réglages du combat (audit du 11/12/2026).
const (
	minHitChance      = 0.50 // jamais moins d'une chance sur deux de toucher
	speedHitFactor    = 0.10 // +10 points de précision par point de vitesse d'écart
	crewFloorFactor   = 0.60 // un navire sans équipage tire à 60 %
	dominantCrewShare = 0.50 // le type majoritaire doit faire la moitié de l'équipage
)

// HitChance : chance qu'un tir touche (esquive de la cible corrigée par
// l'écart de vitesse).
func HitChance(attackerSpeed, targetSpeed, targetEvasion float64) float64 {
	return math.Max(minHitChance, math.Min(1, 1-targetEvasion+speedHitFactor*(attackerSpeed-targetSpeed)))
}

// CrewFactor : part de la puissance de feu selon l'équipage embarqué
// (60 % à vide, 100 % plein). Les navires PNJ et la garnison tirent à 100 %.
func CrewFactor(ship *domain.Ship) float64 {
	if ship == nil || ship.FleetID == nil || ship.Type == gamedata.GarrisonShipType {
		return 1
	}
	capacity := float64(MilitiaCapacityFor(ship.Type))
	if capacity <= 0 {
		return 1
	}
	crew := float64(ship.MilitiaWarriors + ship.MilitiaArchers + ship.MilitiaGunners)
	return crewFloorFactor + (1-crewFloorFactor)*math.Min(1, crew/capacity)
}

// MilitiaCapacityFor : matelots max d'un navire (50 par rang).
func MilitiaCapacityFor(shipType string) int {
	switch shipType {
	case "sloop":
		return 50
	case "brigantine":
		return 100
	case "frigate":
		return 150
	case "galleon":
		return 200
	case "manowar":
		return 250
	}
	return 50
}

// executeAttack : un tir. Dégâts = puissance de feu x équipage x moral x
// capitaine x technos x RPS x aléa (0,9-1,1), réduits par l'armure de la
// cible ; le tir peut être esquivé.
func executeAttack(
	attacker, target *ShipCombatState,
	flagshipA, flagshipB *domain.Ship,
	captA, captB *domain.Captain,
	engagementResult EngagementResult,
	isAttackerInFleetA bool,
	rng *rand.Rand,
) CombatAttack {
	attack := CombatAttack{
		AttackerID:         attacker.Ship.ID,
		AttackerType:       attacker.Ship.Type,
		TargetID:           target.Ship.ID,
		TargetType:         target.Ship.Type,
		TargetHealthBefore: target.CurrentHealth,
		TargetHealthAfter:  target.CurrentHealth,
		Applied:            make([]string, 0),
	}

	baseStats, err := gamedata.GetShipBaseStats(attacker.Ship.Type)
	if err != nil {
		attack.Applied = append(attack.Applied, fmt.Sprintf("ERROR: failed to get base stats: %v", err))
		return attack
	}
	attack.BaseDamage = baseStats.Firepower * CrewFactor(attacker.Ship)

	if isAttackerInFleetA {
		attack.EngagementMult = engagementResult.AtkMultA
	} else {
		attack.EngagementMult = engagementResult.AtkMultB
	}
	if attack.EngagementMult == 0 {
		attack.EngagementMult = 1
	}

	attackerCaptain, flagship := captB, flagshipB
	if isAttackerInFleetA {
		attackerCaptain, flagship = captA, flagshipA
	}
	eff := ComputeCaptainEffects(attackerCaptain)
	attackerDominant := GetDominantCrewType(attacker.Ship)
	targetDominant := GetDominantCrewType(target.Ship)

	captainBonus := 1.0 + eff.FleetDamagePct + eff.CrewTypeDamagePct[attackerDominant]
	if flagship != nil && attacker.Ship.ID == flagship.ID {
		captainBonus += eff.FlagshipDamagePct
	}
	if target.Ship.FleetID == nil {
		captainBonus += eff.VsNpcDamagePct // navire PNJ (généré à la volée)
	}
	captainBonus += attacker.DuelBonus // duel des capitaines gagné
	// Technos Combat (Armes en fer, Poudre noire, Entraînements...).
	captainBonus += attacker.Tech.CrewStatsMultiplier["damage"] + attacker.Tech.UnitTypeBonus[crewUnitType(attackerDominant)]
	attack.CaptainBonus = captainBonus
	if captainBonus != 1.0 {
		attack.Applied = append(attack.Applied, fmt.Sprintf("Bonus: x%.2f", captainBonus))
	}

	attack.RPSMultiplier = computeRPSMultiplierByType(attackerDominant, targetDominant)
	if attack.RPSMultiplier > 1.0 {
		attack.RPSMultiplier += eff.RPSAdvantageBonus + attacker.Tech.TriangleBonus
	} else if attack.RPSMultiplier < 1.0 {
		attack.RPSMultiplier = math.Min(1, attack.RPSMultiplier+attacker.Tech.TriangleMalus)
	}
	if attack.RPSMultiplier != 1.0 {
		attack.Applied = append(attack.Applied, fmt.Sprintf("RPS: attacker=%s defender=%s mult=%.2fx", attackerDominant, targetDominant, attack.RPSMultiplier))
	}

	attack.RandomFactor = 0.9 + rng.Float64()*0.2
	attack.DamageDealt = attack.BaseDamage * attack.EngagementMult * captainBonus * attack.RPSMultiplier * attack.RandomFactor

	// Précision : l'esquive de la cible, corrigée par l'écart de vitesse.
	targetStats, _ := gamedata.GetShipBaseStats(target.Ship.Type)
	hit := HitChance(attacker.EffectiveSpeed, target.EffectiveSpeed, targetStats.Evasion)
	if rng.Float64() >= hit {
		attack.DamageDealt = 0
		attack.DamageTaken = 0
		attack.Missed = true
		attack.Applied = append(attack.Applied, fmt.Sprintf("Miss (hit chance %.0f%%)", hit*100))
		return attack
	}

	var targetDefMult float64
	if isAttackerInFleetA {
		targetDefMult = engagementResult.DefMultB
	} else {
		targetDefMult = engagementResult.DefMultA
	}
	if targetDefMult <= 0 {
		targetDefMult = 1
	}
	attack.DamageTaken = attack.DamageDealt * (1.0 - target.EffectiveDR) / targetDefMult
	if attack.DamageTaken < 0.1 {
		attack.DamageTaken = 0.1
	}
	attack.TargetHealthAfter = math.Max(0, target.CurrentHealth-attack.DamageTaken)
	attack.TargetDestroyed = attack.TargetHealthAfter <= 0
	attack.Applied = append(attack.Applied, fmt.Sprintf("Damage: %.1f taken", attack.DamageTaken))
	return attack
}

// crewUnitType : type d'équipage du combat -> type d'unité des technos.
func crewUnitType(crew string) domain.UnitType {
	switch crew {
	case "warrior":
		return domain.Warrior
	case "archer":
		return domain.Archer
	case "gunner":
		return domain.Gunner
	}
	return ""
}

// computeRPSMultiplierByType computes the Rock/Paper/Scissors multiplier based on crew type strings
// Returns: 1.15 (advantage), 0.85 (disadvantage), or 1.0 (neutral)
// If either type is "none", returns 1.0 (neutral)
func computeRPSMultiplierByType(attackerType, targetType string) float64 {
	// If either side has no dominant crew type, return neutral
	if attackerType == "none" || targetType == "none" {
		return 1.0
	}

	// RPS rules:
	// Warrior > Gunner
	// Gunner > Archer
	// Archer > Warrior

	if attackerType == "warrior" {
		if targetType == "gunner" {
			return 1.15 // Advantage
		} else if targetType == "archer" {
			return 0.85 // Disadvantage
		}
	} else if attackerType == "gunner" {
		if targetType == "archer" {
			return 1.15 // Advantage
		} else if targetType == "warrior" {
			return 0.85 // Disadvantage
		}
	} else if attackerType == "archer" {
		if targetType == "warrior" {
			return 1.15 // Advantage
		} else if targetType == "gunner" {
			return 0.85 // Disadvantage
		}
	}

	return 1.0 // Same type = neutral
}

// GetDominantCrewType : type d'équipage majoritaire ("warrior", "archer",
// "gunner") ou "none". Depuis le 11/12/2026, il faut que ce type fasse au
// moins la moitié de l'équipage (avant, un seul matelot suffisait), et une
// égalité donne "none".
func GetDominantCrewType(ship *domain.Ship) string {
	counts := []struct {
		name string
		n    int
	}{{"warrior", ship.MilitiaWarriors}, {"archer", ship.MilitiaArchers}, {"gunner", ship.MilitiaGunners}}
	total, best, second := 0, -1, -1
	for i, c := range counts {
		if c.n > 0 {
			total += c.n
		}
		if best < 0 || c.n > counts[best].n {
			best, second = i, best
		} else if second < 0 || c.n > counts[second].n {
			second = i
		}
	}
	if total <= 0 || counts[best].n <= 0 {
		return "none"
	}
	if second >= 0 && counts[second].n == counts[best].n {
		return "none"
	}
	if float64(counts[best].n) < dominantCrewShare*float64(total) {
		return "none"
	}
	return counts[best].name
}

// newShipState : état de combat d'un navire (PV du capitaine et des technos
// compris). StartHealth sert à mesurer la coque restante.
func newShipState(ship *domain.Ship, st ShipCombatStats, tech TechModifiers) *ShipCombatState {
	bonusHP := (st.EffectiveHP - st.BaseHP) + st.BaseHP*tech.CrewStatsMultiplier["hp"]
	hp := ship.Health + bonusHP
	return &ShipCombatState{
		Ship:           ship,
		CurrentHealth:  hp,
		StartHealth:    hp,
		BonusHP:        bonusHP,
		EffectiveSpeed: st.EffectiveSpeed,
		EffectiveDR:    st.EffectiveDamageReduction,
		CombatStats:    st,
		Tech:           tech,
	}
}

// hullShare : part de la coque (PV de départ) encore debout.
func hullShare(ships []*ShipCombatState) float64 {
	var start, left float64
	for _, s := range ships {
		start += s.StartHealth
		if !s.IsDestroyed && s.CurrentHealth > 0 {
			left += s.CurrentHealth
		}
	}
	if start <= 0 {
		return 0
	}
	return left / start
}

// countAliveShips counts the number of alive ships in a fleet
func countAliveShips(ships []*ShipCombatState) int {
	count := 0
	for _, ship := range ships {
		if !ship.IsDestroyed {
			count++
		}
	}
	return count
}

// GetBaseDamage returns the base damage for a ship type
func GetBaseDamage(shipType string) (float64, error) {
	baseStats, err := gamedata.GetShipBaseStats(shipType)
	if err != nil {
		return 0, err
	}
	// Base damage is proportional to HP
	return baseStats.HP * 0.1, nil
}

// GetCaptainInjuryDuration returns the injury duration for a captain based on rarity
func GetCaptainInjuryDuration(rarity domain.CaptainRarity) time.Duration {
	switch rarity {
	case domain.RarityCommon:
		return 30 * time.Minute
	case domain.RarityUncommon:
		return time.Hour
	case domain.RarityRare:
		return 2 * time.Hour
	case domain.RarityEpic:
		return 210 * time.Minute
	case domain.RarityLegendary:
		return 5 * time.Hour
	case domain.RarityUltra:
		return 8 * time.Hour
	case domain.RarityLR:
		return 10 * time.Hour
	default:
		return 30 * time.Minute // Default to common
	}
}
