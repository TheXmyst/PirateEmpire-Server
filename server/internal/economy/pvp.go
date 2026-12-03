package economy

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

// PvP Constants
const (
	PvpSearchRadius  = 500           // Search radius in map units
	PvpPeaceDuration = 4 * time.Hour // Shield duration after defeat
)

// PvpTarget represents an attackable player
type PvpTarget struct {
	PlayerID    uuid.UUID  `json:"player_id"`
	IslandID    uuid.UUID  `json:"island_id"`
	PlayerName  string     `json:"player_name"`
	IslandName  string     `json:"island_name"`
	X           int        `json:"x"`
	Y           int        `json:"y"`
	Distance    float64    `json:"distance"`
	ResourceEst string     `json:"resource_est"` // Low/Medium/High estimate (simulating spy report)
	TownHallLvl int        `json:"town_hall_lvl"`
	IsFleet     bool       `json:"is_fleet"`
	FleetID     *uuid.UUID `json:"fleet_id,omitempty"`
	Speed       float64    `json:"speed,omitempty"`
	TargetX     *float64   `json:"target_x,omitempty"`
	TargetY     *float64   `json:"target_y,omitempty"`
	// Protected : protection débutant ou bouclier de paix (visible, pas attaquable).
	Protected bool `json:"protected,omitempty"`
	// GuildID : guilde du propriétaire (pour repérer les alliés).
	GuildID *uuid.UUID `json:"-"`
}

// Nombre maximum d'îles et de flottes renvoyées (les plus proches d'abord).
const (
	SeaViewMaxIslands = 150
	SeaViewMaxFleets  = 150
)

// GetPvpTargets renvoie ce qu'un joueur voit en mer : toutes les îles des
// autres joueurs de sa mer, et leurs flottes au large, des plus proches aux
// plus lointaines. Voir et pouvoir attaquer sont séparés : un joueur protégé
// (protection débutant ou bouclier de paix) est affiché avec Protected=true,
// et l'attaque reste refusée par PvpTargetBlockReason. Avant, les joueurs
// protégés ou à plus de 500 de l'île étaient invisibles, sauf pour un admin :
// deux joueurs ne voyaient donc pas la même mer.
func GetPvpTargets(playerID, seaID uuid.UUID, x, y int) ([]PvpTarget, error) {
	db := repository.GetDB()
	now := time.Now()

	query := db.Preload("Player").Preload("Buildings").Where("player_id != ?", playerID)
	if seaID != uuid.Nil {
		query = query.Where("sea_id = ?", seaID)
	}
	var islands []domain.Island
	if err := query.Find(&islands).Error; err != nil {
		fmt.Printf("[PVP] sea view: DB error: %v\n", err)
		return nil, err
	}

	dist := func(ax, ay float64) float64 {
		return math.Round(math.Hypot(ax-float64(x), ay-float64(y))*10) / 10
	}

	byID := make(map[uuid.UUID]*domain.Island, len(islands))
	var targets []PvpTarget
	for i := range islands {
		island := &islands[i]
		byID[island.ID] = island
		th := TownHallLevel(island)

		totalRes := 0.0
		for _, amount := range island.Resources {
			totalRes += amount
		}
		est := "Faible"
		if totalRes > 50000 {
			est = "Élevée"
		} else if totalRes > 10000 {
			est = "Moyenne"
		}

		targets = append(targets, PvpTarget{
			PlayerID:    island.PlayerID,
			IslandID:    island.ID,
			PlayerName:  island.Player.Username,
			IslandName:  island.Name,
			X:           island.X,
			Y:           island.Y,
			Distance:    dist(float64(island.X), float64(island.Y)),
			ResourceEst: est,
			TownHallLvl: th,
			Protected:   PvpTargetBlockReason(nil, island, now) != "",
			GuildID:     island.Player.GuildID,
		})
	}
	sort.SliceStable(targets, func(i, j int) bool { return targets[i].Distance < targets[j].Distance })
	if len(targets) > SeaViewMaxIslands {
		targets = targets[:SeaViewMaxIslands]
	}

	// Flottes au large des îles trouvées ci-dessus.
	if len(byID) == 0 {
		return targets, nil
	}
	ids := make([]uuid.UUID, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	fleetStates := []domain.FleetState{
		domain.FleetStateMoving,
		domain.FleetStateReturning,
		domain.FleetStateStationed,
		domain.FleetStateChasingPvE,
		domain.FleetStateChasingPvP,
		domain.FleetStateSeaStationed,
		domain.FleetStateTravelingToAttack,
		domain.FleetStateReturningFromAttack,
	}
	var activeFleets []domain.Fleet
	if err := db.Preload("Ships").Where("island_id IN ? AND state IN ?", ids, fleetStates).Find(&activeFleets).Error; err != nil {
		fmt.Printf("[PVP] sea view: fleets DB error: %v\n", err)
		return targets, nil
	}
	var fleets []PvpTarget
	for i := range activeFleets {
		fleet := &activeFleets[i]
		island := byID[fleet.IslandID]
		if island == nil || len(fleet.Ships) == 0 {
			continue
		}
		s := fleet.Ships[0]
		t := PvpTarget{
			PlayerID:    island.PlayerID,
			IslandID:    island.ID,
			PlayerName:  island.Player.Username,
			IslandName:  island.Name,
			X:           int(s.X),
			Y:           int(s.Y),
			Distance:    dist(s.X, s.Y),
			TownHallLvl: TownHallLevel(island),
			IsFleet:     true,
			FleetID:     &fleet.ID,
			Speed:       ComputeTravelSpeed(fleet, false),
			Protected:   PvpTargetBlockReason(nil, island, now) != "",
			GuildID:     island.Player.GuildID,
		}
		if fleet.TargetX != nil && fleet.TargetY != nil {
			tx, ty := float64(*fleet.TargetX), float64(*fleet.TargetY)
			t.TargetX, t.TargetY = &tx, &ty
		}
		fleets = append(fleets, t)
	}
	sort.SliceStable(fleets, func(i, j int) bool { return fleets[i].Distance < fleets[j].Distance })
	if len(fleets) > SeaViewMaxFleets {
		fleets = fleets[:SeaViewMaxFleets]
	}
	return append(targets, fleets...), nil
}

// GetBuildingLevel returns the level of a specific building type on an island
// (dernier niveau terminé : 0 pendant le premier chantier).
func GetBuildingLevel(island *domain.Island, buildingType string) int {
	for _, b := range island.Buildings {
		if b.Type == buildingType {
			return b.Level
		}
	}
	return 0 // Should not happen if data integrity is kept (TH is mandatory)
}
