package engine

// Suites d'un combat pour une flotte de joueur : moral, XP du capitaine,
// matelots sauvés des navires coulés. Appelé depuis executePveCombat et
// executePvpCombat (chemin base de données : la mémoire est rechargée après).

import (
	"fmt"
	"math"
	"math/rand"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// combatSide : une flotte de joueur engagée dans un combat.
type combatSide struct {
	fleet     *domain.Fleet
	captain   *domain.Captain
	destroyed []uuid.UUID
	won, lost bool
	winXP     int // XP du capitaine en cas de victoire
}

// loadPlayerCaptains charge les capitaines d'un joueur (vide si erreur).
func loadPlayerCaptains(db *gorm.DB, playerID uuid.UUID) []domain.Captain {
	var caps []domain.Captain
	if playerID == uuid.Nil {
		return caps
	}
	_ = db.Where("player_id = ?", playerID).Find(&caps).Error
	return caps
}

// fleetPlayerCaptains : capitaines du propriétaire d'une flotte (préchargés si
// possible, sinon lus en base).
func fleetPlayerCaptains(db *gorm.DB, fleet *domain.Fleet) []domain.Captain {
	if len(fleet.Island.Player.Captains) > 0 {
		return fleet.Island.Player.Captains
	}
	var island domain.Island
	if err := db.Select("id", "player_id").First(&island, "id = ?", fleet.IslandID).Error; err != nil {
		return nil
	}
	return loadPlayerCaptains(db, island.PlayerID)
}

// applyCombatOutcome : à appeler APRÈS le combat, AVANT de couler les navires
// (on lit les matelots à bord). Ne sauvegarde pas la flotte : l'appelant le fait.
func applyCombatOutcome(db *gorm.DB, side combatSide) {
	eff := economy.ComputeCaptainEffects(side.captain)

	// 1. Moral de croisière
	economy.ApplyCombatMorale(side.fleet, side.won, side.lost, eff)

	// 2. Matelots sauvés des navires coulés (ils rentrent à l'île)
	if eff.CrewSavePct > 0 && len(side.destroyed) > 0 {
		saved := map[domain.UnitType]int{}
		for _, id := range side.destroyed {
			for _, s := range side.fleet.Ships {
				if s.ID != id {
					continue
				}
				saved[domain.Warrior] += int(math.Floor(float64(s.MilitiaWarriors) * eff.CrewSavePct))
				saved[domain.Archer] += int(math.Floor(float64(s.MilitiaArchers) * eff.CrewSavePct))
				saved[domain.Gunner] += int(math.Floor(float64(s.MilitiaGunners) * eff.CrewSavePct))
			}
		}
		total := saved[domain.Warrior] + saved[domain.Archer] + saved[domain.Gunner]
		if total > 0 {
			var island domain.Island
			if err := db.First(&island, "id = ?", side.fleet.IslandID).Error; err == nil {
				if island.Crew == nil {
					island.Crew = map[domain.UnitType]int{}
				}
				for k, v := range saved {
					island.Crew[k] += v
				}
				_ = island.BeforeSave(db)
				db.Model(&domain.Island{}).Where("id = ?", island.ID).Update("crew", island.CrewJSON)
				fmt.Printf("[CAPTAIN] crew saved fleet=%s total=%d\n", side.fleet.ID, total)
			}
		}
	}

	// 3. XP du capitaine
	if side.captain != nil {
		xp := economy.CaptainXPDefeat
		if side.won {
			xp = side.winXP
		}
		grantCaptainXP(db, side.captain.ID, xp)
		// Les capitaines seconds gagnent la moitié (arrondie à l'inférieur).
		for _, sec := range side.captain.Seconds {
			grantCaptainXP(db, sec.ID, int(math.Floor(float64(xp)*economy.SecondShare)))
		}
	}
}

// grantCaptainXP ajoute de l'XP à un capitaine directement en base.
func grantCaptainXP(db *gorm.DB, captainID uuid.UUID, xp int) {
	if xp <= 0 {
		return
	}
	var c domain.Captain
	if err := db.First(&c, "id = ?", captainID).Error; err != nil {
		return
	}
	levels := economy.AddCaptainXP(&c, xp)
	db.Model(&domain.Captain{}).Where("id = ?", c.ID).Updates(map[string]interface{}{"level": c.Level, "xp": c.XP})
	if levels > 0 {
		fmt.Printf("[CAPTAIN] %s level up -> %d (+%d xp)\n", c.Name, c.Level, xp)
	}
}

// applyLootBonus : butin des victoires augmenté par le capitaine, plus une
// chance de ticket bonus. Les tickets ne sont pas multipliés.
// techLoot : bonus de butin des technos (Commerce de contrebande, 11/12/2026).
func applyLootBonus(loot map[domain.ResourceType]float64, captain *domain.Captain, techLoot float64) {
	eff := economy.ComputeCaptainEffects(captain)
	if bonus := eff.LootPct + techLoot; bonus > 0 {
		for res, amount := range loot {
			if res == domain.CaptainTicket {
				continue
			}
			loot[res] = math.Floor(amount * (1 + bonus))
		}
	}
	if eff.TicketChance > 0 && rand.Float64() < eff.TicketChance {
		loot[domain.CaptainTicket] += 1
	}
}

// applyFleetLosses : navires coulés (selon l'intensité en cas de défaite),
// milice perdue et capitaine blessé. À appeler juste après le combat, avant
// applyCombatOutcome et la destruction des navires (res.ShipsDestroyedA est
// remplacé par les navires réellement coulés).
func applyFleetLosses(db *gorm.DB, fleet *domain.Fleet, captain *domain.Captain, res *economy.CombatResult, rules economy.LossRules) {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	rules.CrewKeep = islandTechMods(db, fleet.IslandID).CrewLossReduction
	losses := economy.ResolveFleetLosses(res, fleet, rng, rules)
	res.MilitiaLostA = losses.MilitiaLost
	res.CaptainInjuredA = nil
	persistHullDamage(db, fleet, res, losses.Sunk)
	if !losses.Defeat {
		return
	}
	sunk := map[uuid.UUID]bool{}
	for _, id := range losses.Sunk {
		sunk[id] = true
	}
	for _, s := range fleet.Ships {
		if sunk[s.ID] {
			continue
		}
		db.Model(&domain.Ship{}).Where("id = ?", s.ID).Updates(map[string]interface{}{
			"militia_warriors": s.MilitiaWarriors, "militia_archers": s.MilitiaArchers, "militia_gunners": s.MilitiaGunners,
		})
	}
	if captain != nil {
		var buildings []domain.Building
		db.Where("island_id = ?", fleet.IslandID).Find(&buildings)
		until := time.Now().Add(economy.CaptainInjuryDuration(captain.Rarity, economy.InfirmaryLevel(buildings)))
		if err := db.Model(&domain.Captain{}).Where("id = ?", captain.ID).Update("injured_until", until).Error; err == nil {
			captain.InjuredUntil = &until
			res.CaptainInjuredA = &captain.ID
			res.CaptainInjuredUntilA = &until
			res.CaptainInjuredNameA = captain.Name
			fmt.Printf("[CAPTAIN] %s blessé jusqu'à %s (défaite)\n", captain.Name, until.Format(time.RFC3339))
		}
		// Capitaines seconds : blessés seulement si leur propre navire a coulé.
		sunkCaptains := map[uuid.UUID]bool{}
		for _, s := range fleet.Ships {
			if sunk[s.ID] && s.CaptainID != nil {
				sunkCaptains[*s.CaptainID] = true
			}
		}
		for _, sec := range captain.Seconds {
			if !sunkCaptains[sec.ID] && (sec.AssignedShipID == nil || !sunk[*sec.AssignedShipID]) {
				continue
			}
			secUntil := time.Now().Add(economy.CaptainInjuryDuration(sec.Rarity, economy.InfirmaryLevel(buildings)))
			if err := db.Model(&domain.Captain{}).Where("id = ?", sec.ID).Update("injured_until", secUntil).Error; err == nil {
				fmt.Printf("[CAPTAIN] second %s blessé jusqu'à %s (navire coulé)\n", sec.Name, secUntil.Format(time.RFC3339))
			}
		}
	}
	fmt.Printf("[DEFEAT] fleet=%s intensity=%.2f sunk=%d/%d militia_lost=%d\n",
		fleet.ID, res.EnemyHealthLeftA, len(losses.Sunk), len(fleet.Ships), losses.MilitiaLost)
}

// persistHullDamage : les dégâts du combat restent sur la coque des navires
// qui rentrent (audit du 11/12/2026). Réparation gratuite au port
// (economy.PortRepairPctPerMinute) ou immédiate et payante (/ships/repair).
func persistHullDamage(db *gorm.DB, fleet *domain.Fleet, res *economy.CombatResult, sunk []uuid.UUID) {
	for _, s := range economy.ApplyHullDamage(fleet, res, sunk) {
		db.Model(&domain.Ship{}).Where("id = ?", s.ID).Update("health", s.Health)
	}
}
