package economy

import (
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"math"
)

// ComputeFleetPayload calculates the total capacity, used space, and free space of a fleet.
// This is the Single Source of Truth for cargo constraints.
func ComputeFleetPayload(f *domain.Fleet) (capacity, used, free float64) {
	// 1. Calculate Capacity (Sum of Ship Holds)
	capacity = 0.0
	for _, s := range f.Ships {
		cap := ShipCargoCapacity(s.Type)
		capacity += cap
	}

	// 2. Calculate Used Space (le rhum de réserve ne compte pas, cf. CargoUsed)
	used = CargoUsed(f)

	// 3. Calculate Free Space
	free = capacity - used
	if free < 0 {
		free = 0
	}

	return capacity, used, free
}

// CargoUsed : place occupée dans la cale. Le rhum de réserve (jusqu'à
// RumReserveHours heures de consommation) est rangé à part, dans la soute à
// rhum, et ne prend pas de place (choix de Kevin, 06/12/2026).
func CargoUsed(f *domain.Fleet) float64 {
	used := 0.0
	for res, amount := range f.Cargo {
		if res == domain.CaptainTicket {
			continue
		}
		used += amount
	}
	if f.Cargo != nil {
		reserve := math.Min(f.Cargo[domain.Rum], RumReserveCap(len(f.Ships)))
		used -= reserve
	}
	if used < 0 {
		used = 0
	}
	return used
}

// FillPayload remplit les champs d'affichage de la cale (capacité réelle de
// configs/ships.json, place utilisée hors rhum de réserve, place libre).
func FillPayload(f *domain.Fleet) {
	capacity, used, free := ComputeFleetPayload(f)
	f.CargoCapacity = capacity
	f.CargoUsed = used
	f.CargoFree = free
}

// CalculateRumConsumptionPerMinute returns the amount of Rum consumed per minute by the fleet.
// It considers ship count, ship tiers, and captain bonuses.
func CalculateRumConsumptionPerMinute(f *domain.Fleet, captain *domain.Captain) float64 {
	// Base Formula:
	// 1 Unit/Min per Ship
	// + 0.5 Units/Min per Tier Level (Pseudo-tier based on max HP or hull size)

	baseConsumption := 0.0

	for _, s := range f.Ships {
		hullFactor := 1.0
		switch s.Type {
		case "sloop":
			hullFactor = 1.0 // Tier 1
		case "brigantine":
			hullFactor = 2.0 // Tier 2
		case "frigate":
			hullFactor = 3.0 // Tier 3
		case "galleon":
			hullFactor = 4.0 // Tier 4
		case "manowar":
			hullFactor = 5.0 // Tier 5
		}

		// 1 per ship + 0.5 per tier
		// Sloop: 1 + 0.5 = 1.5/min
		// Manowar: 1 + 2.5 = 3.5/min
		shipCons := 1.0 + (hullFactor * 0.5)
		baseConsumption += shipCons
	}

	// Apply Bonuses (SSOT via CaptainRumConsumptionReductionPct)
	multiplier := 1.0
	if captain != nil {
		reduction := CaptainRumConsumptionReductionPct(captain)
		multiplier -= reduction
	}

	if multiplier < 0.1 {
		multiplier = 0.1
	} // Cap reduction at 90%

	return baseConsumption * multiplier
}

// CapLootToHold réduit le butin à la place libre de la cale, au prorata de
// chaque ressource (arrondi vers le bas). Les tickets ne prennent pas de
// place. Renvoie la quantité laissée sur place.
func CapLootToHold(loot map[domain.ResourceType]float64, free float64) float64 {
	if free < 0 {
		free = 0
	}
	total := 0.0
	for res, v := range loot {
		if res != domain.CaptainTicket {
			total += v
		}
	}
	if total <= free {
		return 0
	}
	ratio := free / total
	kept := 0.0
	for res, v := range loot {
		if res == domain.CaptainTicket {
			continue
		}
		n := math.Floor(v * ratio)
		if n <= 0 {
			delete(loot, res)
			continue
		}
		loot[res] = n
		kept += n
	}
	return total - kept
}

// Surcharge de la cale (idée de Kevin, 30/11/2026) : au moment d'attaquer, le
// joueur accepte de charger jusqu'à 100, 125 ou 150 % de sa cale. Au-delà de
// 100 %, la flotte est ralentie : 0 % de malus à 100 %, 80 % à 150 %.
const (
	MaxOverloadMalus = 0.80
	MaxLoadPct       = 150
)

// NormalizeLoadPct ramène un réglage de chargement à 100, 125 ou 150.
func NormalizeLoadPct(v int) int {
	switch {
	case v >= 150:
		return 150
	case v >= 125:
		return 125
	default:
		return 100
	}
}

// LootRoom : place disponible pour du butin selon le chargement choisi.
// cargoPct = bonus de cargaison du capitaine.
func LootRoom(f *domain.Fleet, cargoPct float64) float64 {
	capacity, used, _ := ComputeFleetPayload(f)
	room := capacity*(1+cargoPct)*float64(NormalizeLoadPct(f.LoadPct))/100 - used
	if room < 0 {
		return 0
	}
	return room
}

// OverloadSpeedFactor : multiplicateur de vitesse d'une flotte surchargée
// (1 = pas de malus, 0,2 = cale à 150 %).
func OverloadSpeedFactor(f *domain.Fleet, cargoPct float64) float64 {
	capacity, used, _ := ComputeFleetPayload(f)
	capacity *= 1 + cargoPct
	if capacity <= 0 || used <= capacity {
		return 1
	}
	over := (used/capacity - 1) / (float64(MaxLoadPct)/100 - 1)
	if over > 1 {
		over = 1
	}
	return 1 - MaxOverloadMalus*over
}
