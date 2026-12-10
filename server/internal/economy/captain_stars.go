package economy

import (
	"fmt"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// Max stars per rarity (0..MaxStars)
const (
	MaxStarsCommon    = 5
	MaxStarsRare      = 5
	MaxStarsLegendary = 5
	MaxStarsUltra     = 5
)

// Hard cap for naval bonuses (safety limit) : un LR à 5 étoiles jaunes et
// 10 demi-étoiles rouges = 3 % x 5,5 = 16,5 % de PV (10/12/2026).
const (
	MaxNavalHPBonusPct            = 0.165
	MaxNavalSpeedBonusPct         = 0.0825
	MaxNavalDamageReductionPct    = 0.0825
	MaxRumConsumptionReductionPct = 0.0825
)

// navalHPPerStar : PV de flotte par étoile selon la rareté ; vitesse,
// réduction de dégâts et rhum = la moitié.
var navalHPPerStar = map[domain.CaptainRarity]float64{
	domain.RarityCommon: 0.01, domain.RarityUncommon: 0.0125, domain.RarityRare: 0.015,
	domain.RarityEpic: 0.0175, domain.RarityLegendary: 0.02, domain.RarityUltra: 0.025,
	domain.RarityLR: 0.03,
}

// GetMaxStars returns the maximum stars for a given rarity
func GetMaxStars(rarity domain.CaptainRarity) int {
	switch rarity {
	case domain.RarityCommon:
		return MaxStarsCommon
	case domain.RarityRare:
		return MaxStarsRare
	case domain.RarityLegendary:
		return MaxStarsLegendary
	case domain.RarityUltra:
		return MaxStarsUltra
	case domain.RarityUncommon, domain.RarityEpic, domain.RarityLR:
		return 5 // raretés obtenues par montée : on garde les 5 étoiles
	default:
		return 0
	}
}

// GetStarUpgradeCost returns the shard cost to upgrade from currentStars to currentStars+1
// Stars is 0-based: 0 = no stars, MaxStars = fully upgraded
// "max reached" means currentStars == MaxStars
func GetStarUpgradeCost(rarity domain.CaptainRarity, currentStars int) (int, error) {
	maxStars := GetMaxStars(rarity)
	if currentStars >= maxStars {
		return 0, fmt.Errorf("captain already at max stars (%d)", maxStars)
	}
	if currentStars < 0 {
		return 0, fmt.Errorf("invalid star count: %d", currentStars)
	}

	// Target star level (1-based for cost calculation)
	targetStar := currentStars + 1
	// Base cost per rarity
	var base int
	switch rarity {
	case domain.RarityCommon:
		base = 10
	case domain.RarityRare:
		base = 20
	case domain.RarityLegendary:
		base = 40
	case domain.RarityUltra:
		base = 60
	default:
		return 0, fmt.Errorf("unknown rarity: %s", rarity)
	}

	// Cost scales linearly by target star (1-based)
	return base * targetStar, nil
}

// NavalBonusDTO represents computed naval bonuses from stars
type NavalBonusDTO struct {
	NavalHPBonusPct            float64 `json:"naval_hp_bonus_pct"`
	NavalSpeedBonusPct         float64 `json:"naval_speed_bonus_pct"`
	NavalDamageReductionPct    float64 `json:"naval_damage_reduction_pct"`
	RumConsumptionReductionPct float64 `json:"rum_consumption_reduction_pct"`
}

// ComputeNavalBonuses calculates naval bonuses from captain stars
// Fixed per-star increments (linear scaling)
// Stars value represents "number of stars acquired" (0-based, clamped to [0..MaxStars])
func ComputeNavalBonuses(captain domain.Captain) NavalBonusDTO {
	stars := captain.Stars
	if stars < 0 {
		stars = 0
	}
	maxStars := GetMaxStars(captain.Rarity)
	if stars > maxStars {
		stars = maxStars
	}

	var bonus NavalBonusDTO

	hp, ok := navalHPPerStar[captain.Rarity]
	if !ok {
		return NavalBonusDTO{} // rareté inconnue : aucun bonus
	}
	// Étoiles jaunes + demi-étoiles de couleur (après une montée de rareté),
	// chacune vaut half_star_naval_share d'une étoile.
	n := float64(stars) + GetAscensionConfig().HalfStarNavalShare*float64(ClampedAscStars(&captain))
	bonus.NavalHPBonusPct = n * hp
	bonus.NavalSpeedBonusPct = n * hp / 2
	bonus.NavalDamageReductionPct = n * hp / 2
	bonus.RumConsumptionReductionPct = n * hp / 2

	// Apply hard caps (safety)
	if bonus.NavalHPBonusPct > MaxNavalHPBonusPct {
		bonus.NavalHPBonusPct = MaxNavalHPBonusPct
	}
	if bonus.NavalSpeedBonusPct > MaxNavalSpeedBonusPct {
		bonus.NavalSpeedBonusPct = MaxNavalSpeedBonusPct
	}
	if bonus.NavalDamageReductionPct > MaxNavalDamageReductionPct {
		bonus.NavalDamageReductionPct = MaxNavalDamageReductionPct
	}
	if bonus.RumConsumptionReductionPct > MaxRumConsumptionReductionPct {
		bonus.RumConsumptionReductionPct = MaxRumConsumptionReductionPct
	}

	return bonus
}

