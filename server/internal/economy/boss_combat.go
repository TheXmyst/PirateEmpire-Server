package economy

// Boss de l'événement quotidien (« Capitaine des brumes », configs/events.json).
//
// Le boss ne rend pas les coups : une attaque est un test de dégâts. On
// rejoue les 10 manches du combat naval normal (même formule de tir que
// executeAttack : type de navire, moral, capitaine, triangle d'équipage,
// aléa 0,9-1,1), mais seule la flotte du joueur tire. Rien n'est perdu :
// ni navire, ni milice, ni capitaine blessé.

import (
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

// Types d'équipage du triangle (guerrier > canonnier > archer > guerrier).
const (
	CrewWarrior = "warrior"
	CrewGunner  = "gunner"
	CrewArcher  = "archer"
)

// CrewBeating : le type d'équipage qui a l'avantage (x1,15) contre crew.
func CrewBeating(crew string) string {
	switch crew {
	case CrewGunner:
		return CrewWarrior
	case CrewArcher:
		return CrewGunner
	case CrewWarrior:
		return CrewArcher
	}
	return ""
}

// CrewNameFR : nom affiché d'un type d'équipage (au pluriel).
func CrewNameFR(crew string) string {
	switch crew {
	case CrewWarrior:
		return "guerriers"
	case CrewGunner:
		return "canonniers"
	case CrewArcher:
		return "archers"
	}
	return ""
}

// BossSetup : ce qui décrit le boss pour une attaque.
type BossSetup struct {
	Ship            string  // type de navire (pour l'affichage, ex. "manowar")
	Crew            string  // équipage du boss (warrior, gunner, archer ou "")
	Morale          int     // moral du boss
	DamageReduction float64 // réduction des dégâts subis (0 = aucune)
	// Captain : capitaine du boss (07/12/2026). S'il y en a un, l'attaque
	// commence par le duel des capitaines : le gagner donne jusqu'à +25 % de
	// dégâts. Le boss ne rend pas les coups : perdre le duel ne coûte rien.
	Captain *domain.Captain
}

// bossFleet : la flotte PNJ d'un seul navire qui représente le boss. Sa coque
// est « infinie » : c'est la barre de PV commune de l'événement qui compte.
func bossFleet(b BossSetup) (domain.Fleet, *domain.Ship) {
	morale := b.Morale
	ship := domain.Ship{
		ID:        uuid.New(),
		Name:      "Boss",
		Type:      b.Ship,
		Health:    1e12,
		MaxHealth: 1e12,
		State:     "Ready",
	}
	switch b.Crew {
	case CrewWarrior:
		ship.MilitiaWarriors = 100
	case CrewGunner:
		ship.MilitiaGunners = 100
	case CrewArcher:
		ship.MilitiaArchers = 100
	}
	f := domain.Fleet{
		ID:           uuid.New(),
		Name:         "Boss",
		Ships:        []domain.Ship{ship},
		MoraleCruise: &morale,
		// Du rhum à bord : sinon le boss aurait la pénalité de moral « sans rhum ».
		Cargo: map[domain.ResourceType]float64{domain.Rum: 1000},
	}
	return f, &f.Ships[0]
}

// SimulateBossAttack : une attaque de la flotte contre le boss. maxDamage
// limite les dégâts (PV restants du boss) : l'attaque s'arrête dès qu'il est
// à 0. Renvoie le déroulé (pour le rapport) et les dégâts infligés.
func SimulateBossAttack(fleet *domain.Fleet, captain *domain.Captain, b BossSetup, maxDamage float64, rng *rand.Rand) (CombatResult, float64) {
	result := CombatResult{
		Rounds:           make([]CombatRound, 0, MaxCombatRounds),
		ShipsDestroyedA:  []uuid.UUID{},
		ShipsDestroyedB:  []uuid.UUID{},
		Winner:           "draw",
		EnemyHealthLeftA: 1,
	}
	if fleet == nil || maxDamage <= 0 {
		return result, 0
	}
	if rng == nil {
		rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	result.FleetAID = fleet.ID.String()

	bf, bship := bossFleet(b)
	result.FleetBID = bf.ID.String()
	boss := &ShipCombatState{
		Ship:          bship,
		CurrentHealth: bship.Health,
		EffectiveDR:   b.DamageReduction,
	}
	eng := ComputeEngagementMorale(*fleet, bf, captain, nil)
	flagship, _, _ := SelectFlagshipShip(fleet)

	// Duel des capitaines (07/12/2026), avec son propre aléa pour ne pas
	// changer la suite des tirs.
	duelBonus := 0.0
	if b.Captain != nil {
		duel := RunCaptainDuel(captain, b.Captain, rand.New(rand.NewSource(rng.Int63())))
		result.Duel = &duel
		duelBonus = duel.DamageBonusA
	}

	ships := make([]*ShipCombatState, 0, len(fleet.Ships))
	for i := range fleet.Ships {
		s := &fleet.Ships[i]
		if s.State == "Destroyed" {
			continue
		}
		st, err := ComputeShipCombatStatsWithCaptain(s, captain)
		if err != nil {
			continue
		}
		ships = append(ships, &ShipCombatState{Ship: s, EffectiveSpeed: st.EffectiveSpeed, CombatStats: st, DuelBonus: duelBonus})
	}
	if len(ships) == 0 {
		return result, 0
	}
	// Navires pour l'animation ; le boss n'a pas de coque à lui (c'est la barre
	// de PV de l'événement qui compte), d'où HP = MaxHP = 0.
	for _, s := range ships {
		result.Ships = append(result.Ships, CombatShip{ID: s.Ship.ID, Side: "a", Type: s.Ship.Type, Name: s.Ship.Name, HP: s.Ship.Health, MaxHP: math.Max(s.Ship.Health, s.Ship.MaxHealth)})
	}
	result.Ships = append(result.Ships, CombatShip{ID: bship.ID, Side: "b", Type: bship.Type, Name: "Boss"})
	sort.Slice(ships, func(i, j int) bool {
		if ships[i].EffectiveSpeed != ships[j].EffectiveSpeed {
			return ships[i].EffectiveSpeed > ships[j].EffectiveSpeed
		}
		return ships[i].Ship.ID.String() < ships[j].Ship.ID.String()
	})

	total := 0.0
	for round := 1; round <= MaxCombatRounds && total < maxDamage; round++ {
		r := CombatRound{RoundNumber: round, Attacks: make([]CombatAttack, 0, len(ships)), ShipsAliveA: len(ships), ShipsAliveB: 1}
		for _, s := range ships {
			if total >= maxDamage {
				break
			}
			a := executeAttack(s, boss, flagship, nil, captain, nil, eng, true, rng)
			if total+a.DamageTaken > maxDamage {
				a.DamageTaken = maxDamage - total
			}
			total += a.DamageTaken
			a.TargetHealthBefore = maxDamage - (total - a.DamageTaken)
			a.TargetHealthAfter = maxDamage - total
			a.TargetDestroyed = a.TargetHealthAfter <= 0
			r.Attacks = append(r.Attacks, a)
		}
		if total >= maxDamage {
			r.ShipsAliveB = 0
		}
		result.Rounds = append(result.Rounds, r)
	}
	if total >= maxDamage {
		result.Winner = "fleet_a"
		result.EnemyHealthLeftA = 0
	}
	return result, total
}

// EstimateBossDamage : dégâts attendus d'une attaque (aléa fixé), pour le
// calcul des PV du boss et l'affichage avant l'attaque.
func EstimateBossDamage(fleet *domain.Fleet, captain *domain.Captain, b BossSetup) float64 {
	_, dmg := SimulateBossAttack(fleet, captain, b, 1e12, rand.New(rand.NewSource(42)))
	return dmg
}
