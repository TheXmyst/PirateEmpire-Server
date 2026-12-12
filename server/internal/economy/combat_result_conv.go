package economy

import (
	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
)

// ToDTO converts a CombatResult to a CombatResultDTO with string UUIDs
func (cr *CombatResult) ToDTO() *dto.CombatResultDTO {
	if cr == nil {
		return nil
	}

	// Convert ships destroyed
	shipsDestroyedA := make([]string, len(cr.ShipsDestroyedA))
	for i, shipID := range cr.ShipsDestroyedA {
		shipsDestroyedA[i] = shipID.String()
	}

	shipsDestroyedB := make([]string, len(cr.ShipsDestroyedB))
	for i, shipID := range cr.ShipsDestroyedB {
		shipsDestroyedB[i] = shipID.String()
	}

	// Convert captains injured
	var captainInjuredA, captainInjuredB *string
	if cr.CaptainInjuredA != nil {
		captainID := cr.CaptainInjuredA.String()
		captainInjuredA = &captainID
	}
	if cr.CaptainInjuredB != nil {
		captainID := cr.CaptainInjuredB.String()
		captainInjuredB = &captainID
	}

	// Convert rounds
	roundDTOs := make([]dto.CombatRoundDTO, len(cr.Rounds))
	for i, round := range cr.Rounds {
		attackDTOs := make([]dto.CombatAttackDTO, len(round.Attacks))
		for j, attack := range round.Attacks {
			attackDTOs[j] = dto.CombatAttackDTO{
				AttackerID:     attack.AttackerID.String(),
				AttackerType:   attack.AttackerType,
				TargetID:       attack.TargetID.String(),
				TargetType:     attack.TargetType,
				BaseDamage:     attack.BaseDamage,
				EngagementMult: attack.EngagementMult,
				CaptainBonus:   attack.CaptainBonus,
				RPSMultiplier:  attack.RPSMultiplier,
				RandomFactor:   attack.RandomFactor,
				DamageDealt:    attack.DamageDealt,

				DamageTaken:     attack.DamageTaken,
				Missed:          attack.Missed,
				TargetDestroyed: attack.TargetDestroyed,
			}
		}
		roundDTOs[i] = dto.CombatRoundDTO{
			RoundNumber: round.RoundNumber,
			Attacks:     attackDTOs,
			ShipsAliveA: round.ShipsAliveA,
			ShipsAliveB: round.ShipsAliveB,
		}
	}

	return &dto.CombatResultDTO{
		FleetAID:        cr.FleetAID,
		FleetBID:        cr.FleetBID,
		Winner:          cr.Winner,
		Rounds:          roundDTOs,
		ShipsDestroyedA: shipsDestroyedA,
		ShipsDestroyedB: shipsDestroyedB,
		CaptainInjuredA: captainInjuredA,
		CaptainInjuredB: captainInjuredB,
		Applied:         cr.Applied,
		Duel:            duelToDTO(cr.Duel),
		Ships:           shipsToDTO(cr.Ships),
		EnemySprite:     cr.EnemySprite,
	}
}

// shipsToDTO : navires engagés (animation du combat).
func shipsToDTO(ships []CombatShip) []dto.CombatShipDTO {
	if len(ships) == 0 {
		return nil
	}
	out := make([]dto.CombatShipDTO, len(ships))
	for i, s := range ships {
		out[i] = dto.CombatShipDTO{ID: s.ID.String(), Side: s.Side, Type: s.Type, Name: s.Name, HP: s.HP, MaxHP: s.MaxHP}
	}
	return out
}

// duelToDTO : déroulé du duel pour le rapport.
func duelToDTO(d *DuelResult) *dto.DuelReportDTO {
	if d == nil {
		return nil
	}
	st := func(s StatBlock) dto.DuelStatsDTO {
		return dto.DuelStatsDTO{HP: s.HP, Atk: s.Atk, Def: s.Def, Spd: s.Spd, Crit: s.Crit}
	}
	out := &dto.DuelReportDTO{
		NameA: d.NameA, NameB: d.NameB, StatsA: st(d.StatsA), StatsB: st(d.StatsB),
		HPLeftA: d.HPLeftA, HPLeftB: d.HPLeftB, KO: d.KO, Score: d.Score,
		DamageBonusA: d.DamageBonusA, DamageBonusB: d.DamageBonusB, Note: d.Note,
	}
	for _, r := range d.Rounds {
		dr := dto.DuelRoundDTO{Number: r.Number}
		for _, h := range r.Hits {
			dr.Hits = append(dr.Hits, dto.DuelHitDTO{Attacker: h.Attacker, Damage: h.Damage, Crit: h.Crit, Dodged: h.Dodged, HPAfter: h.HPAfter})
		}
		out.Rounds = append(out.Rounds, dr)
	}
	return out
}
