package economy

import (
	"math"
	"encoding/json"
	"fmt"
	"os"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/gamedata"
)

type ShipConfig struct {
	Name          string  `json:"name"`
	MaxHealth     float64 `json:"max_health"`
	CargoCapacity float64 `json:"cargo_capacity"`
	// HarvestPower : force de récolte du navire sur un spot (s'additionne dans la flotte).
	HarvestPower          float64                         `json:"harvest_power"`
	BaseSpeed             float64                         `json:"base_speed"`
	BuildTime             int                             `json:"build_time"` // Seconds
	Cost                  map[domain.ResourceType]float64 `json:"cost"`
	RepairCostFactor      map[domain.ResourceType]float64 `json:"repair_cost_factor"`
	RequiredShipyardLevel int                             `json:"required_shipyard_level"`
	RequiredTechID        string                          `json:"required_tech"`

	// Combat et entretien (audit du 11/12/2026) : une seule source pour le
	// moteur de combat (gamedata.GetShipBaseStats) et le client.
	Role        string  `json:"role,omitempty"`
	Firepower   float64 `json:"firepower"`    // dégâts par manche
	Armor       float64 `json:"armor"`        // part des dégâts absorbée (0-0,9)
	Evasion     float64 `json:"evasion"`      // chance d'esquive de base
	RumPerHour  float64 `json:"rum_per_hour"` // rhum bu par heure en mer
	RepairShare float64 `json:"repair_share"` // part du coût pour réparer 100 % de la coque
}

var ShipInfos map[string]ShipConfig

func LoadShipConfig(path string) error {
	file, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var data struct {
		Ships map[string]ShipConfig `json:"ships"`
	}
	if err := json.Unmarshal(file, &data); err != nil {
		return err
	}
	if len(data.Ships) == 0 {
		return fmt.Errorf("invalid ship config format")
	}
	ShipInfos = data.Ships
	registerCombatStats(data.Ships)
	return nil
}

func GetShipStats(shipType string) (ShipConfig, error) {
	if config, ok := ShipInfos[shipType]; ok {
		return config, nil
	}
	return ShipConfig{}, fmt.Errorf("ship type not found: %s", shipType)
}

func CalculateShipBuildTime(shipType string, mods TechModifiers) int {
	config, err := GetShipStats(shipType)
	if err != nil {
		return 3600 // Fallback
	}

	// Apply Build Reduction (Logistics)
	reduction := mods.BuildTimeReduction
	if reduction > 0.9 {
		reduction = 0.9
	}

	finalTime := float64(config.BuildTime) * (1.0 - reduction)
	return int(finalTime)
}

// FleetUnlockTech returns the technology that unlocks fleet n (1-3).
// Fleet 1 is always open (empty id); Fleet 2 needs "Amirauté" (nav_fleet_1),
// Fleet 3 needs "Grande Armada" (nav_fleet_2). The client mirrors this rule
// in client/internal/game/fleet_unlock.go.
func FleetUnlockTech(n int) (id, name string) {
	switch n {
	case 2:
		return "nav_fleet_1", "Amirauté"
	case 3:
		return "nav_fleet_2", "Grande Armada"
	}
	return "", ""
}

// GetMaxFleets returns how many fleets the player can use, from their techs.
func GetMaxFleets(unlockedTechs []string) int {
	has := make(map[string]bool, len(unlockedTechs))
	for _, t := range unlockedTechs {
		has[t] = true
	}
	max := 1
	for n := 2; n <= 3; n++ {
		if id, _ := FleetUnlockTech(n); has[id] {
			max = n
		}
	}
	return max
}

// GetMaxShipsPerFleet returns the maximum number of ships a single fleet can hold
// based on unlocked technologies.
func GetMaxShipsPerFleet(mods TechModifiers) int {
	capacity := 3 + mods.FleetSizeBonus
	return capacity
}

// CalculateFleetSpeed calculates the effective speed of a fleet based on its ship composition.
// Returns a weighted average speed multiplier that should be applied to the global base speed (5.0).
// Formula: fleetSpeed = globalBase * (sum(shipCount * shipTypeMultiplier) / totalShips)
func CalculateFleetSpeed(fleet *domain.Fleet) float64 {
	if fleet == nil || len(fleet.Ships) == 0 {
		return 5.0 // Default fallback
	}

	totalWeightedSpeed := 0.0
	totalShips := 0

	for _, ship := range fleet.Ships {
		config, err := GetShipStats(ship.Type)
		if err != nil {
			// Fallback to 1.0 multiplier if ship type not found
			totalWeightedSpeed += 1.0
		} else {
			totalWeightedSpeed += config.BaseSpeed
		}
		totalShips++
	}

	if totalShips == 0 {
		return 5.0
	}

	// Calculate average multiplier
	avgMultiplier := totalWeightedSpeed / float64(totalShips)

	// Base speed score (without global multiplier)
	return 5.0 * avgMultiplier
}

// ComputeTravelSpeed calculates the final travel speed (units/sec) for a fleet
// applying the correct global multiplier based on whether it is an NPC or Player fleet.
func ComputeTravelSpeed(fleet *domain.Fleet, isNPC bool) float64 {
	baseSpeed := CalculateFleetSpeed(fleet)
	if isNPC {
		return baseSpeed * NpcTravelSpeedMultiplier
	}
	return baseSpeed * PlayerTravelSpeedMultiplier
}

// ComputeRumConsumption calculates the rum consumption rate per second for a fleet
// applying the correct global multiplier (Player only).
func ComputeRumConsumption(shipCount int, isNPC bool) float64 {
	baseCons := 0.02 * float64(shipCount)
	if isNPC {
		return 0 // NPCs don't consume rum
	}
	return baseCons * PlayerRumConsumptionMultiplier
}

// FleetRumPerSecond : rhum bu par seconde en mer par une flotte, selon le
// type de ses navires (rum_per_hour de configs/ships.json : 20 pour un sloop,
// 150 pour un vaisseau de guerre). Avant le 11/12/2026 : 72/h pour tous.
func FleetRumPerSecond(f *domain.Fleet) float64 {
	if f == nil {
		return 0
	}
	perHour := 0.0
	for _, s := range f.Ships {
		perHour += ShipRumPerHour(s.Type)
	}
	return perHour / 3600 * PlayerRumConsumptionMultiplier
}

// ShipRumPerHour : rhum bu par heure en mer par un navire.
func ShipRumPerHour(shipType string) float64 {
	if c, ok := ShipInfos[shipType]; ok && c.RumPerHour > 0 {
		return c.RumPerHour
	}
	if st, err := gamedata.GetShipBaseStats(shipType); err == nil && st.RumConsumption > 0 {
		return st.RumConsumption
	}
	return 72
}

// FleetRumReserveCap : rhum gardé à bord au retour (RumReserveHours de mer).
func FleetRumReserveCap(f *domain.Fleet) float64 {
	return FleetRumPerSecond(f) * 3600 * RumReserveHours
}

// FleetRumToUnload : rhum de la cale à décharger au port (au-delà de la réserve).
func FleetRumToUnload(inCargo float64, f *domain.Fleet) float64 {
	return math.Max(0, inCargo-FleetRumReserveCap(f))
}

// RumReserveHours : le rhum qu'une flotte garde à bord en rentrant au port,
// en heures de mer. Au-delà (rhum récolté sur un spot, par exemple), le
// surplus est déchargé sur l'île comme le reste de la cargaison.
const RumReserveHours = 4.0

// RumReserveCap : quantité de rhum gardée à bord au retour pour shipCount navires.
func RumReserveCap(shipCount int) float64 {
	return ComputeRumConsumption(shipCount, false) * 3600 * RumReserveHours
}

// RumToUnload : part du rhum de la cale à décharger au port (ce qui dépasse
// la réserve de RumReserveHours heures).
func RumToUnload(inCargo float64, shipCount int) float64 {
	extra := inCargo - RumReserveCap(shipCount)
	if extra < 0 {
		return 0
	}
	return extra
}

// registerCombatStats donne au moteur de combat les stats lues dans
// configs/ships.json (avant le 11/12/2026, elles étaient recopiées en dur
// dans gamedata et ne collaient plus : vitesse de la frégate 1,1 au combat
// contre 0,9 en mer).
func registerCombatStats(ships map[string]ShipConfig) {
	stats := make(map[string]gamedata.ShipBaseStats, len(ships))
	for id, c := range ships {
		stats[id] = gamedata.ShipBaseStats{
			HP:              c.MaxHealth,
			Speed:           c.BaseSpeed,
			DamageReduction: c.Armor,
			RumConsumption:  c.RumPerHour,
			Firepower:       c.Firepower,
			Evasion:         c.Evasion,
		}
	}
	gamedata.RegisterShipStats(stats)
}
