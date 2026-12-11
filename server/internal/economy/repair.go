package economy

// Usure et réparation des navires (audit du 11/12/2026).
//
// Avant, la coque revenait à 100 % après chaque combat et la réparation
// n'existait pas : une flotte qui gagne enchaînait les PvE sans rien payer.
// Maintenant :
//   - les dégâts restent sur la coque après le combat (ApplyHullDamage) ;
//   - au port, la coque se répare seule de PortRepairPctPerMinute par minute ;
//   - on peut tout réparer d'un coup en payant RepairShare du coût du navire
//     pour 100 % de dégâts (ShipRepairCost), réduit par les technos.

import (
	"math"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

const (
	// PortRepairPctPerMinute : réparation gratuite au port (1 % de la coque
	// par minute : 100 min pour une coque à zéro).
	PortRepairPctPerMinute = 0.01
	// MinHullAfterCombat : un navire qui rentre (pas coulé) garde au moins
	// 10 % de sa coque.
	MinHullAfterCombat = 0.10
	// DefaultRepairShare : part du coût pour réparer 100 % de la coque si
	// ships.json ne la donne pas.
	DefaultRepairShare = 0.15
)

// ApplyHullDamage reporte les dégâts du combat sur les navires d'une flotte
// (ceux qui n'ont pas coulé). Renvoie les navires modifiés.
func ApplyHullDamage(fleet *domain.Fleet, res *CombatResult, sunk []uuid.UUID) []*domain.Ship {
	if fleet == nil || res == nil || res.HullAfter == nil {
		return nil
	}
	gone := map[uuid.UUID]bool{}
	for _, id := range sunk {
		gone[id] = true
	}
	var changed []*domain.Ship
	for i := range fleet.Ships {
		s := &fleet.Ships[i]
		hull, ok := res.HullAfter[s.ID]
		if !ok || gone[s.ID] || s.MaxHealth <= 0 {
			continue
		}
		hull = math.Max(hull, s.MaxHealth*MinHullAfterCombat)
		hull = math.Min(hull, s.MaxHealth)
		if math.Abs(hull-s.Health) < 0.5 {
			continue
		}
		s.Health = math.Round(hull)
		changed = append(changed, s)
	}
	return changed
}

// HullDamageShare : part de la coque à réparer (0-1).
func HullDamageShare(s *domain.Ship) float64 {
	if s == nil || s.MaxHealth <= 0 {
		return 0
	}
	return math.Max(0, math.Min(1, 1-s.Health/s.MaxHealth))
}

// ShipRepairCost : prix d'une réparation complète et immédiate du navire.
// Coût = part de la coque abîmée x RepairShare x coût de construction,
// réparti selon repair_cost_factor (bois, pierre, or), réduit par les
// technos de réparation (Charpentier de bord, Contrats, Cale sèche).
func ShipRepairCost(s *domain.Ship, tech TechModifiers) map[domain.ResourceType]float64 {
	out := map[domain.ResourceType]float64{}
	dmg := HullDamageShare(s)
	if dmg <= 0 {
		return out
	}
	cfg, err := GetShipStats(s.Type)
	if err != nil {
		return out
	}
	share := cfg.RepairShare
	if share <= 0 {
		share = DefaultRepairShare
	}
	total := 0.0
	for _, v := range cfg.Cost {
		total += v
	}
	factors := cfg.RepairCostFactor
	if len(factors) == 0 {
		factors = map[domain.ResourceType]float64{domain.Wood: 1, domain.Gold: 0.5}
	}
	sumF := 0.0
	for _, f := range factors {
		sumF += f
	}
	if sumF <= 0 {
		return out
	}
	budget := total * share * dmg
	for r, f := range factors {
		v := budget * f / sumF
		v *= 1 - math.Min(0.5, tech.RepairCostMultiplier[r])
		if v = math.Ceil(v); v > 0 {
			out[r] = v
		}
	}
	return out
}

// PortRepair : réparation gratuite d'un navire au port pendant seconds.
// Renvoie true si la coque a changé.
func PortRepair(s *domain.Ship, seconds float64) bool {
	if s == nil || s.MaxHealth <= 0 || s.Health >= s.MaxHealth || seconds <= 0 {
		return false
	}
	if s.State == "UnderConstruction" || s.State == "Destroyed" || s.State == "Sunk" {
		return false
	}
	s.Health = math.Min(s.MaxHealth, s.Health+s.MaxHealth*PortRepairPctPerMinute*seconds/60)
	return true
}
