package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/counters"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
	"github.com/TheXmyst/Sea-Dogs/server/internal/ocean"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	CONTACT_RADIUS = 5.0
)

// isTravelState : états gérés par ce fichier (attaque, retour d'attaque,
// poursuites PvE/PvP).
func isTravelState(state domain.FleetState) bool {
	return state == domain.FleetStateTravelingToAttack ||
		state == domain.FleetStateReturningFromAttack ||
		state == domain.FleetStateChasingPvE ||
		state == domain.FleetStateChasingPvP
}

// processTravelFleets fait avancer les flottes en attaque/poursuite.
//
// On sépare deux choses très différentes :
//
//   - le DÉPLACEMENT (99,9 % des ticks) : quelques additions sur X/Y et un
//     peu de rhum en moins. Ça se fait en mémoire, et la flotte est juste
//     marquée "sale". Avant, chaque navire était écrit en base 10 fois par
//     seconde !
//
//   - les ÉVÉNEMENTS (arrivée, combat, pillage, dépôt du butin, poursuite
//     ratée) : rares mais critiques, car ils déplacent des ressources entre
//     joueurs. Ceux-là sont traités tout de suite, en base, avec le code de
//     combat existant (inchangé), via runWithDBLocked : sauvegarde de la
//     mémoire -> combat en base -> rechargement de la mémoire.
//
// Le verrou du monde doit être pris.
func (w *World) processTravelFleets() {
	type fleetRef struct{ island, fleet int }
	index := make(map[uuid.UUID]fleetRef)
	for i := range w.islands {
		for j := range w.islands[i].Fleets {
			index[w.islands[i].Fleets[j].ID] = fleetRef{i, j}
		}
	}
	var chaserSea uuid.UUID // mer de la flotte qui poursuit (voir plus bas)
	var chaserZone string
	findFleet := func(id uuid.UUID) *domain.Fleet {
		if ref, ok := index[id]; ok {
			target := &w.islands[ref.island].Fleets[ref.fleet]
			// Cible passée de l'autre côté d'un passage : elle n'est plus
			// sur la même carte, la poursuite s'arrête.
			if !ocean.SameWaters(chaserZone, chaserSea, target.Zone, w.islands[ref.island].SeaID) {
				return nil
			}
			return target
		}
		return nil
	}

	var events []uuid.UUID
	for i := range w.islands {
		island := &w.islands[i]
		caps := island.Player.Captains
		for j := range island.Fleets {
			f := &island.Fleets[j]
			// Dans l'océan, une flotte qui rentre passe par la porte de sa
			// mer : c'est la boucle de navigation (game_loop.go) qui s'en
			// charge, avec l'état Returning.
			if f.InOcean() && f.State == domain.FleetStateReturningFromAttack {
				f.State = domain.FleetStateReturning
				w.markDirty(island.ID, DirtyFleets)
				continue
			}
			chaserSea, chaserZone = island.SeaID, f.Zone
			var needsEvent bool
			switch f.State {
			case domain.FleetStateTravelingToAttack:
				needsEvent = stepTowardFixedTarget(f, f.TargetIslandID == nil, caps)
			case domain.FleetStateReturningFromAttack:
				needsEvent = stepTowardFixedTarget(f, false, caps)
			case domain.FleetStateChasingPvE:
				needsEvent = stepChasingPvE(f, island.PlayerID, caps)
			case domain.FleetStateChasingPvP:
				needsEvent = stepChasingPvP(f, findFleet, caps)
			default:
				continue
			}
			if needsEvent {
				events = append(events, f.ID)
			} else {
				w.markDirty(island.ID, DirtyFleets)
			}
		}
	}

	if len(events) == 0 {
		return
	}

	// Événements : une seule passe "base de données" pour tous ceux du tick.
	err := w.runWithDBLocked(func() error {
		for _, id := range events {
			var fleet domain.Fleet
			if err := w.db.Preload("Ships").Preload("Island.Player.Captains").First(&fleet, "id = ?", id).Error; err != nil {
				logger.Warn("[PVP_TRAVEL] Error loading fleet for event", "fleet_id", id, "error", err)
				continue
			}
			if !isTravelState(fleet.State) {
				continue // déjà traité par un événement précédent (ex : poursuite)
			}
			handleTravelFleetDB(w.db, &fleet)
		}
		return nil
	})
	if err != nil {
		logger.Error("[PVP_TRAVEL] events postponed", "error", err)
	}
}

// handleTravelFleetDB : l'ancien traitement, basé sur la base de données.
// N'est plus appelé que pour les événements.
func handleTravelFleetDB(db *gorm.DB, fleet *domain.Fleet) {
	switch fleet.State {
	case domain.FleetStateTravelingToAttack:
		handleTravelingToAttack(db, fleet)
	case domain.FleetStateReturningFromAttack:
		handleReturningFromAttack(db, fleet)
	case domain.FleetStateChasingPvE:
		handleChasingPvE(db, fleet)
	case domain.FleetStateChasingPvP:
		handleChasingPvP(db, fleet)
	}
}

// ProcessPvpTravelFleets : ancienne entrée 100 % base de données, gardée pour
// les outils/tests. Le moteur utilise processTravelFleets.
func ProcessPvpTravelFleets(db *gorm.DB) {
	var fleets []domain.Fleet
	states := []string{
		string(domain.FleetStateTravelingToAttack),
		string(domain.FleetStateReturningFromAttack),
		string(domain.FleetStateChasingPvE),
		string(domain.FleetStateChasingPvP),
	}
	if err := db.Preload("Ships").Preload("Island.Player.Captains").Where("state IN ?", states).Find(&fleets).Error; err != nil {
		logger.Warn("[PVP_TRAVEL] Error loading fleets", "error", err)
		return
	}
	for i := range fleets {
		handleTravelFleetDB(db, &fleets[i])
	}
}

// ---------------------------------------------------------------------------
// Déplacement en mémoire. Chaque fonction step* reproduit exactement les
// conditions de son équivalent handle* : si handle* ferait autre chose que
// "avancer", step* renvoie true (= événement à traiter en base).
// ---------------------------------------------------------------------------

// consumeTravelRum applique la pénalité de vitesse sans rhum et consomme le
// rhum d'un tick (0,1 s). Renvoie la vitesse par tick.
//
// captains = capitaines du joueur : celui du navire amiral modifie la vitesse
// (bonus de poursuite pendant une attaque) et la consommation de rhum.
func consumeTravelRum(fleet *domain.Fleet, captains []domain.Captain) float64 {
	eff := economy.ComputeCaptainEffects(economy.FleetCaptain(fleet, captains))
	pursuing := fleet.State != domain.FleetStateReturningFromAttack
	speed := economy.ComputeTravelSpeed(fleet, false) * 0.1     // isNPC=false, per tick (0.1s)
	speed *= cachedTechMods(fleet.IslandID).TravelSpeedFactor() // technos voiles et cartes (11/12/2026)
	speed *= economy.CaptainSpeedMultiplier(eff, economy.FleetMorale(fleet), pursuing)
	speed *= economy.OverloadSpeedFactor(fleet, eff.CargoPct)

	hasRum := fleet.Cargo != nil && fleet.Cargo[domain.Rum] > 0
	if !hasRum {
		speed *= 0.8
	}

	consPerTick := economy.FleetRumPerSecond(fleet) * 0.1 * (1 - eff.RumReductionPct)
	if fleet.Cargo == nil {
		fleet.Cargo = make(map[domain.ResourceType]float64)
	}
	if fleet.Cargo[domain.Rum] > 0 {
		fleet.Cargo[domain.Rum] -= consPerTick
		if fleet.Cargo[domain.Rum] < 0 {
			fleet.Cargo[domain.Rum] = 0
		}
	}
	return speed
}

// moveEachShipToward : chaque navire avance vers la cible (attaque / retour).
func moveEachShipToward(fleet *domain.Fleet, speed float64) {
	for i := range fleet.Ships {
		s := &fleet.Ships[i]
		dx := float64(*fleet.TargetX) - s.X
		dy := float64(*fleet.TargetY) - s.Y
		dist := math.Sqrt(dx*dx + dy*dy)
		if dist > 0 {
			s.X += (dx / dist) * speed
			s.Y += (dy / dist) * speed
		}
	}
}

// stepTowardFixedTarget : attaque d'île ou retour au port.
func stepTowardFixedTarget(fleet *domain.Fleet, invalidTarget bool, captains []domain.Captain) bool {
	if fleet.TargetX == nil || fleet.TargetY == nil || invalidTarget || len(fleet.Ships) == 0 {
		return true
	}
	ship := fleet.Ships[0]
	dx := float64(*fleet.TargetX) - ship.X
	dy := float64(*fleet.TargetY) - ship.Y
	if math.Sqrt(dx*dx+dy*dy) <= 5 {
		return true // arrivé : combat ou dépôt du butin
	}
	speed := consumeTravelRum(fleet, captains)
	moveFleetAround(fleet, float64(*fleet.TargetX), float64(*fleet.TargetY), speed)
	return false
}

// moveFleetAround : la flotte avance de speed vers (gx, gy) en contournant
// les îles (11/12/2026). Tous les navires suivent le premier.
func moveFleetAround(fleet *domain.Fleet, gx, gy, speed float64) {
	if len(fleet.Ships) == 0 {
		return
	}
	ux, uy, d := navDir(fleet, fleet.Ships[0].X, fleet.Ships[0].Y, gx, gy)
	m := math.Min(speed, d)
	for i := range fleet.Ships {
		fleet.Ships[i].X += ux * m
		fleet.Ships[i].Y += uy * m
	}
}

// stepChasingPvE : poursuite d'une cible PvE qui bouge.
func stepChasingPvE(fleet *domain.Fleet, playerID uuid.UUID, captains []domain.Captain) bool {
	if fleet.TargetPveID == nil {
		return true
	}
	target := economy.GetPveTargetByUUID(playerID, *fleet.TargetPveID)
	if target == nil {
		return true
	}
	tx := int(target.RealX)
	ty := int(target.RealY)
	fleet.TargetX = &tx
	fleet.TargetY = &ty
	if len(fleet.Ships) == 0 {
		return true
	}
	ship := fleet.Ships[0]
	dx := target.RealX - ship.X
	dy := target.RealY - ship.Y
	distance := math.Sqrt(dx*dx + dy*dy)
	if distance < 5.0 {
		return true // contact : combat
	}
	speed := consumeTravelRum(fleet, captains)
	moveFleetAround(fleet, target.RealX, target.RealY, speed)
	return false
}

// stepChasingPvP : interception de la flotte d'un autre joueur.
func stepChasingPvP(fleet *domain.Fleet, findFleet func(uuid.UUID) *domain.Fleet, captains []domain.Captain) bool {
	if fleet.ChasingFleetID == nil {
		return true
	}
	target := findFleet(*fleet.ChasingFleetID)
	if target == nil {
		return true
	}
	if target.State == domain.FleetStateIdle || target.State == domain.FleetStateStationed {
		return true // safe harbor
	}
	if fleet.InterceptStartedAt != nil && time.Since(*fleet.InterceptStartedAt) > 2*time.Minute {
		return true // timeout
	}
	if len(target.Ships) == 0 || len(fleet.Ships) == 0 {
		return true
	}
	targetShip := target.Ships[0]
	tx := int(targetShip.X)
	ty := int(targetShip.Y)
	fleet.TargetX = &tx
	fleet.TargetY = &ty

	ship := fleet.Ships[0]
	dx := targetShip.X - ship.X
	dy := targetShip.Y - ship.Y
	distance := math.Sqrt(dx*dx + dy*dy)
	if distance <= CONTACT_RADIUS {
		return true // contact : combat
	}
	speed := consumeTravelRum(fleet, captains)
	moveFleetAround(fleet, targetShip.X, targetShip.Y, math.Min(speed, distance))
	return false
}

// applyPvpMovement : déplacement d'une poursuite PvP (sans écrire en base).
func applyPvpMovement(fleet *domain.Fleet, dx, dy, distance float64, captains []domain.Captain) {
	speed := consumeTravelRum(fleet, captains)
	if distance > 0 {
		ratio := speed / distance
		if ratio > 1 {
			ratio = 1
		}
		for i := range fleet.Ships {
			fleet.Ships[i].X += dx * ratio
			fleet.Ships[i].Y += dy * ratio
		}
	}
}

// handleChasingPvE handles tracking of moving PvE targets
func handleChasingPvE(db *gorm.DB, fleet *domain.Fleet) {
	if fleet.TargetPveID == nil {
		fmt.Printf("[PVE_TRACK] abort fleet=%s reason=no_target_id\n", fleet.Name)
		returnHome(db, fleet)
		return
	}

	// Load PvE Target
	target := economy.GetPveTargetByUUID(fleet.IslandID, *fleet.TargetPveID) // Use Fleet IslandID as PlayerID proxy if needed?
	// Wait, GetPveTargetByUUID needs PlayerID. Fleet.IslandID is Island UUID.
	// We loaded fleet.Island.Player.Captains but not fleet.Island.Player?
	// Actually ProcessPvpTravelFleets preloads Island.Player.Captains, so Island.PlayerID is available.
	// We need to pass the PlayerID to GetPveTargetByUUID.
	// The fleets query preloads Island.Player...

	// Refetch PlayerID if missing (safety)
	var playerID uuid.UUID
	if fleet.Island.PlayerID != uuid.Nil {
		playerID = fleet.Island.PlayerID
	} else {
		// Fallback lookup
		var island domain.Island
		if err := db.Select("player_id").First(&island, "id = ?", fleet.IslandID).Error; err == nil {
			playerID = island.PlayerID
		}
	}

	// Try to get target
	target = economy.GetPveTargetByUUID(playerID, *fleet.TargetPveID)

	if target == nil {
		// Cibles partagées : un autre joueur l'a sans doute coulée avant nous
		// (premier arrivé, premier servi). Le client prévient le joueur grâce
		// à la liste « sunk » de /pve/targets.
		fmt.Printf("[PVE_TRACK] abort fleet=%s reason=target_lost_or_sunk\n", fleet.Name)
		returnHome(db, fleet)
		return
	}

	// Update Fleet Target Coords to match Moving Target (Tracking)
	tx := int(target.RealX)
	ty := int(target.RealY)
	fleet.TargetX = &tx
	fleet.TargetY = &ty

	// Get Fleet Position
	if len(fleet.Ships) == 0 {
		returnHome(db, fleet)
		return
	}
	ship := fleet.Ships[0]

	// Calculate Distance
	dx := target.RealX - ship.X
	dy := target.RealY - ship.Y
	distance := math.Sqrt(dx*dx + dy*dy)

	// Check Engage Radius (5.0)
	if distance < 5.0 {
		fmt.Printf("[PVE_TRACK] engage fleet=%s target=%s dist=%.2f\n", fleet.Name, target.Name, distance)

		if target.Boss {
			handleBossArrival(db, fleet, playerID, target)
			return
		}

		// Trigger Combat
		combatResult, loot, err := executePveCombat(db, fleet, target)
		if err != nil {
			logger.Error("[PVE_TRACK] Combat error", "error", err)
			returnHome(db, fleet)
			return
		}

		countDuelWon(db, playerID, fleet, combatResult.Duel)

		// Victoire PvE : comptée pour les quêtes et la réputation.
		if combatResult.Winner == "fleet_a" {
			if _, err := RecordPvEVictory(db, playerID, target.Tier); err != nil {
				logger.Error("[PVE_TRACK] record victory failed", "error", err)
			}
			eliteLevel := 0
			if e, ok := economy.GetPveElite(target.Elite); ok {
				eliteLevel = e.Level
			}
			countWeekSeaWin(db, fleet, playerID, eliteLevel)
		}

		// Handle Loot
		if combatResult.Winner == "fleet_a" && len(loot) > 0 {
			fleet.AttackLoot = loot
			lootJSON, _ := json.Marshal(loot)
			fleet.AttackLootJSON = lootJSON

			if fleet.Cargo == nil {
				fleet.Cargo = make(map[domain.ResourceType]float64)
			}
			for res, amount := range loot {
				fleet.Cargo[res] += amount
			}
		}

		// Élite battue : Larmes, fragments du capitaine de la semaine, parfois
		// un Cœur (dans le Sac, pas dans la cale).
		var drop *economy.EliteDrop
		if e, ok := economy.GetPveElite(target.Elite); ok {
			combatResult.EnemySprite = e.Sprite
		}
		if e, ok := economy.GetPveElite(target.Elite); ok && combatResult.Winner == "fleet_a" {
			week, _ := economy.WeekCaptainFor(playerID, time.Now())
			d := economy.RollEliteDrop(e, week, economy.PveRewardFactor(fleet, target.Tier), rand.New(rand.NewSource(time.Now().UnixNano())))
			counters.Add(db, playerID, economy.DailyCounterEliteWins, 1)
			if e.Level >= 3 {
				counters.Add(db, playerID, economy.DailyCounterElite3Wins, 1)
			}
			if err := grantEliteDrop(db, playerID, &d); err != nil {
				logger.Error("[PVE_TRACK] elite drop failed", "error", err)
			} else {
				drop = &d
			}
		}
		setCombatReport(db, fleet, "pve", target.Name, combatResult, loot, drop)

		// La cible ne disparaît que si elle a été vaincue.
		if combatResult.Winner == "fleet_a" {
			economy.ConsumePveTargetBy(playerID, target.ID.String(), fleet.Island.Player.Username)
		}

		// Return Home
		returnHome(db, fleet)
		return
	}

	// Move Fleet (normalement fait en mémoire par stepChasingPvE)
	speed := consumeTravelRum(fleet, fleet.Island.Player.Captains)
	if distance > 0 {
		for i := range fleet.Ships {
			s := &fleet.Ships[i]
			s.X += (dx / distance) * speed
			s.Y += (dy / distance) * speed
			db.Save(s)
		}
	}

	db.Save(fleet)
}

func returnHome(db *gorm.DB, fleet *domain.Fleet) {
	if fleetWiped(fleet) {
		db.Save(fleet)
		return
	}
	if fleet.FreeNav {
		// In FreeNav mode, we don't auto-return. We stay at sea.
		fleet.State = domain.FleetStateSeaStationed
		fleet.TargetX = nil
		fleet.TargetY = nil
		fleet.TargetPveID = nil
		fleet.TargetIslandID = nil
		fmt.Printf("[NAV_FREE] Combat end: fleet=%s staying SeaStationed (FreeNav)\n", fleet.ID)
		db.Save(fleet)
		return
	}

	fleet.State = domain.FleetStateReturningFromAttack
	fleet.TargetPveID = nil
	fleet.TargetIslandID = nil

	var homeIsland domain.Island
	if err := db.Where("id = ?", fleet.IslandID).First(&homeIsland).Error; err == nil {
		fleet.TargetX = &homeIsland.X
		fleet.TargetY = &homeIsland.Y
	}
	db.Save(fleet)
}

// executePveCombat triggers PvE combat
func executePveCombat(db *gorm.DB, attackerFleet *domain.Fleet, target *economy.PveTarget) (*economy.CombatResult, map[domain.ResourceType]float64, error) {
	// Generate NPC Fleet from Target
	npcFleet := economy.NpcFleetForTarget(target)

	// Captain
	// We need to use the target.Captain
	// But ExecuteNavalCombat expects *domain.Captain
	// We can use target.Captain directly

	// Capitaine du navire amiral de l'attaquant
	attackerCaptain := economy.FleetCaptain(attackerFleet, fleetPlayerCaptains(db, attackerFleet))

	// Engage
	engResult := economy.ComputeEngagementMorale(*attackerFleet, npcFleet, attackerCaptain, &target.Captain)

	// Execute
	attackerTech := islandTechMods(db, attackerFleet.IslandID)
	combatRes, err := economy.ExecuteNavalCombatWithTech(attackerFleet, &npcFleet, attackerCaptain, &target.Captain, engResult, time.Now().UnixNano(), attackerTech, economy.NewTechModifiers())
	if err != nil {
		return nil, nil, err
	}

	// Butin du palier (configs/pve.json) + chance de ticket de gacha, réduits
	// si la flotte est bien trop forte pour le palier (strong_fleet).
	loot := make(map[domain.ResourceType]float64)
	_, isElite := economy.GetPveElite(target.Elite)
	if combatRes.Winner == "fleet_a" && !isElite { // élites : ni ressources ni ticket (leur butin : handleChasingPvE)
		factor := 1.0
		if !target.Wreck {
			factor = economy.PveRewardFactor(attackerFleet, target.Tier)
		}
		loot = economy.PveLoot(target.Tier)
		economy.ScaleLoot(loot, factor)
		if rand.Float64() < economy.GetPveTier(target.Tier).TicketChance*factor {
			loot[domain.CaptainTicket] = 1
		}
		applyLootBonus(loot, attackerCaptain, attackerTech.LootBonus)
	}

	// Navires coulés (règles du PvE : aucun en victoire), milice perdue,
	// capitaine blessé
	applyFleetLosses(db, attackerFleet, attackerCaptain, &combatRes, economy.PveLossRules())

	// Moral, XP du capitaine, matelots sauvés (avant de couler les navires)
	applyCombatOutcome(db, combatSide{
		fleet:     attackerFleet,
		captain:   attackerCaptain,
		destroyed: combatRes.ShipsDestroyedA,
		won:       combatRes.Winner == "fleet_a",
		lost:      combatRes.Winner == "fleet_b",
		winXP:     economy.CaptainXPPvEVictory[target.Tier],
	})

	// Destroy Attacker Ships (if any)
	for _, id := range combatRes.ShipsDestroyedA {
		economy.DestroyShipHard(db, id)
	}
	dropDestroyedShips(attackerFleet, combatRes.ShipsDestroyedA)

	// Butin limité à la place libre de la cale (navires restants + bonus de
	// cargaison du capitaine) ; le surplus reste sur l'épave.
	if len(loot) > 0 {
		free := economy.LootRoom(attackerFleet, economy.ComputeCaptainEffects(attackerCaptain).CargoPct)
		combatRes.LootLeftA = economy.CapLootToHold(loot, free)
	}

	return &combatRes, loot, nil
}

// executePvpCombat triggers the PvP combat logic (simplified version)
// Returns combat result and loot
func executePvpCombat(db *gorm.DB, attackerFleet *domain.Fleet, targetIslandID uuid.UUID, chased *domain.Fleet) (*economy.CombatResult, map[domain.ResourceType]float64, error) {
	// Load target island with buildings
	var targetIsland domain.Island
	if err := db.Preload("Buildings").Preload("Player").First(&targetIsland, "id = ?", targetIslandID).Error; err != nil {
		return nil, nil, fmt.Errorf("target island not found: %v", err)
	}

	// Load attacker island
	var attackerIsland domain.Island
	if err := db.First(&attackerIsland, "id = ?", attackerFleet.IslandID).Error; err != nil {
		return nil, nil, fmt.Errorf("attacker island not found: %v", err)
	}

	// Défenseurs : toutes les flottes au port + la garnison de milice
	// (economy.BuildIslandDefense). Pour une interception en mer, seule la
	// flotte poursuivie se défend.
	defenderCaps := loadPlayerCaptains(db, targetIsland.PlayerID)
	var def economy.IslandDefense
	if chased != nil {
		def = economy.IslandDefense{Fleet: *chased, Fleets: []domain.Fleet{*chased}}
		def.Captain = economy.FleetCaptain(&def.Fleet, defenderCaps)
	} else {
		var homeFleets []domain.Fleet
		db.Preload("Ships").Where("island_id = ?", targetIsland.ID).Find(&homeFleets)
		def = economy.BuildIslandDefense(&targetIsland, homeFleets, defenderCaps, time.Now())
	}
	defenderFleet := def.Fleet
	defenderCaptain := def.Captain

	// Capitaine du navire amiral de l'attaquant
	attackerCaptain := economy.FleetCaptain(attackerFleet, fleetPlayerCaptains(db, attackerFleet))

	// Compute engagement
	engResult := economy.ComputeEngagementMorale(*attackerFleet, defenderFleet, attackerCaptain, defenderCaptain)

	// Execute combat
	combatRes, err := economy.ExecuteNavalCombatWithTech(attackerFleet, &defenderFleet, attackerCaptain, defenderCaptain, engResult, time.Now().UnixNano(),
		islandTechMods(db, attackerFleet.IslandID), economy.PlayerTechMods(&targetIsland.Player))
	if err != nil {
		return nil, nil, err
	}

	// Garnison : les hommes des unités détruites quittent la réserve de l'île.
	garrisonLost := 0
	for k, n := range def.GarrisonLosses(combatRes.ShipsDestroyedB) {
		if targetIsland.Crew == nil {
			targetIsland.Crew = map[domain.UnitType]int{}
		}
		if n > targetIsland.Crew[k] {
			n = targetIsland.Crew[k]
		}
		targetIsland.Crew[k] -= n
		garrisonLost += n
	}
	if garrisonLost > 0 {
		_ = targetIsland.BeforeSave(db)
		db.Model(&domain.Island{}).Where("id = ?", targetIsland.ID).Update("crew", targetIsland.CrewJSON)
	}

	// Calculate loot if attacker won
	loot := make(map[domain.ResourceType]float64)
	if combatRes.Winner == "fleet_a" {
		defenderTH := economy.TownHallLevel(&targetIsland)

		// Deserialize target island resources
		if len(targetIsland.ResourcesJSON) > 0 {
			json.Unmarshal(targetIsland.ResourcesJSON, &targetIsland.Resources)
		}

		// Butin : 25 % au-dessus de la réserve (+ bonus du capitaine),
		// plafonné par la cale libre (+ bonus de cargaison du capitaine)
		attEff := economy.ComputeCaptainEffects(attackerCaptain)
		freeCargo := economy.LootRoom(attackerFleet, attEff.CargoPct)
		// Pillage juste (11/12/2026) : taux réduit si le défenseur a bien
		// moins d'HdV, réserve = max(2 000 x HdV, 8 h de production).
		attackerTH := defenderTH
		var homeIsl domain.Island
		if db.Preload("Buildings").Select("id").First(&homeIsl, "id = ?", attackerFleet.IslandID).Error == nil {
			attackerTH = economy.TownHallLevel(&homeIsl)
		}
		attTech := islandTechMods(db, attackerFleet.IslandID)
		loot = economy.ComputeFairPvpLoot(economy.PvpLootInput{
			Defender: targetIsland.Resources, DefenderTH: defenderTH, AttackerTH: attackerTH,
			DefenderProduction: economy.IslandProductionPerHour(targetIsland.Buildings),
			FreeCargo:          freeCargo, LootBonus: attEff.LootPct + attTech.LootBonus,
		})
		for res, stolen := range loot {
			targetIsland.Resources[res] -= stolen
		}

		// Apply peace shield to defender
		shieldEnd := time.Now().Add(4 * time.Hour)
		targetIsland.ProtectedUntil = &shieldEnd

		// Save target island
		resJSON, _ := json.Marshal(targetIsland.Resources)
		targetIsland.ResourcesJSON = resJSON
		db.Save(&targetIsland)
	}

	// Navires coulés, milice perdue, capitaine blessé (attaquant)
	applyFleetLosses(db, attackerFleet, attackerCaptain, &combatRes, economy.PvpLossRules)

	// Moral, XP des capitaines, matelots sauvés (avant de couler les navires)
	applyCombatOutcome(db, combatSide{
		fleet:     attackerFleet,
		captain:   attackerCaptain,
		destroyed: combatRes.ShipsDestroyedA,
		won:       combatRes.Winner == "fleet_a",
		lost:      combatRes.Winner == "fleet_b",
		winXP:     economy.CaptainXPPvPVictory,
	})
	// Défenseurs : moral et XP de chaque flotte engagée (leurs navires ne
	// coulent pas en défense, comme avant).
	for i := range def.Fleets {
		f := &def.Fleets[i]
		persistHullDamage(db, f, &combatRes, nil)
		applyCombatOutcome(db, combatSide{
			fleet:   f,
			captain: economy.FleetCaptain(f, defenderCaps),
			won:     combatRes.Winner == "fleet_b",
			lost:    combatRes.Winner == "fleet_a",
			winXP:   economy.CaptainXPPvPVictory,
		})
		db.Model(&domain.Fleet{}).Where("id = ?", f.ID).Update("morale_cruise", economy.FleetMorale(f))
	}

	// Destroy ships (attacker only in this simplified version)
	for _, id := range combatRes.ShipsDestroyedA {
		economy.DestroyShipHard(db, id)
	}
	dropDestroyedShips(attackerFleet, combatRes.ShipsDestroyedA)

	// Le joueur attaqué reçoit son rapport dans sa messagerie.
	sendDefenseReport(db, targetIsland.PlayerID, islandOwnerName(db, attackerFleet.IslandID), &combatRes, loot, garrisonLost)

	return &combatRes, loot, nil
}

// pvpArrivalBlockReason renvoie pourquoi la cible d'un raid ne peut plus être
// attaquée à l'arrivée de la flotte, ou "" si le combat peut avoir lieu.
func pvpArrivalBlockReason(db *gorm.DB, fleet *domain.Fleet) string {
	var target domain.Island
	if err := db.Preload("Player").Preload("Buildings").First(&target, "id = ?", *fleet.TargetIslandID).Error; err != nil {
		return "" // Cible introuvable : executePvpCombat gère l'erreur
	}
	var home domain.Island
	if err := db.Preload("Player").First(&home, "id = ?", fleet.IslandID).Error; err != nil {
		return ""
	}
	return economy.PvpTargetBlockReason(&home.Player, &target, time.Now())
}

// handleTravelingToAttack checks if fleet arrived at target and triggers combat
func handleTravelingToAttack(db *gorm.DB, fleet *domain.Fleet) {
	if fleet.TargetX == nil || fleet.TargetY == nil || fleet.TargetIslandID == nil {
		logger.Warn("[PVP_TRAVEL] Fleet has invalid target, resetting to Idle", "fleet_id", fleet.ID)
		fleet.State = domain.FleetStateIdle
		db.Save(fleet)
		return
	}

	// Get fleet's current position (use first ship's position)
	if len(fleet.Ships) == 0 {
		logger.Warn("[PVP_TRAVEL] Fleet has no ships, resetting to Idle", "fleet_id", fleet.ID)
		fleet.State = "Idle"
		db.Save(fleet)
		return
	}

	// Calculate distance to target (Float Precision!)
	ship := fleet.Ships[0]
	// distance := economy.CalculateDistance(int(ship.X), int(ship.Y), *fleet.TargetX, *fleet.TargetY)

	dx := float64(*fleet.TargetX) - ship.X
	dy := float64(*fleet.TargetY) - ship.Y
	distance := math.Sqrt(dx*dx + dy*dy)

	// Debug Log (Throttled)
	if time.Now().UnixNano()/int64(time.Millisecond)%5000 < 100 { // ~5s interval
		fmt.Printf("[PVP_TRAVEL] Fleet %s dist=%.4f target=(%d,%d) ship=(%.2f,%.2f)\n", fleet.Name, distance, *fleet.TargetX, *fleet.TargetY, ship.X, ship.Y)
	}

	// Move ships toward target if not arrived
	if distance > 5 {
		// (Le moteur fait normalement ce déplacement en mémoire, voir
		// stepTowardFixedTarget. Ce chemin ne sert plus qu'à l'entrée base.)
		speed := consumeTravelRum(fleet, fleet.Island.Player.Captains)
		moveEachShipToward(fleet, speed)
		for i := range fleet.Ships {
			db.Save(&fleet.Ships[i])
		}
		db.Save(fleet)
		return
	}

	// Check if arrived (distance < 5 units)
	if distance < 5 {
		logger.Info("[PVP] Fleet arrived at target, triggering combat", "fleet_id", fleet.ID)

		// Protections revérifiées à l'arrivée (bouclier de paix posé entre-temps,
		// etc.). Si la cible est protégée, la flotte rentre sans combattre.
		if reason := pvpArrivalBlockReason(db, fleet); reason != "" {
			logger.Info("[PVP_TRAVEL] Target protected on arrival, fleet returns home", "fleet_id", fleet.ID, "reason", reason)
			fleet.TargetIslandID = nil
			fleet.State = domain.FleetStateReturningFromAttack
			var homeIsland domain.Island
			if err := db.Where("id = ?", fleet.IslandID).First(&homeIsland).Error; err == nil {
				fleet.TargetX = &homeIsland.X
				fleet.TargetY = &homeIsland.Y
			}
			db.Save(fleet)
			return
		}

		// Trigger combat
		combatResult, loot, err := executePvpCombat(db, fleet, *fleet.TargetIslandID, nil)
		if err != nil {
			logger.Error("[PVP_TRAVEL] Combat error", "error", err)
			fleet.State = domain.FleetStateIdle
			db.Save(fleet)
			return
		}

		// Store loot in fleet
		if combatResult.Winner == "fleet_a" && len(loot) > 0 {
			// 1. Keep AttackLoot for "Battle Report" UI
			fleet.AttackLoot = loot
			lootJSON, _ := json.Marshal(loot)
			fleet.AttackLootJSON = lootJSON

			// 2. Add to Cargo for physical transport
			if fleet.Cargo == nil {
				fleet.Cargo = make(map[domain.ResourceType]float64)
			}
			for res, amount := range loot {
				fleet.Cargo[res] += amount
			}
		}

		setCombatReport(db, fleet, "pvp", islandOwnerName(db, *fleet.TargetIslandID), combatResult, loot)

		// Set returning state or SeaStationed if FreeNav
		if fleetWiped(fleet) {
			// plus de navires : rien à ramener
		} else if fleet.FreeNav {
			fleet.State = domain.FleetStateSeaStationed
			fleet.TargetX = nil
			fleet.TargetY = nil
			fmt.Printf("[NAV_FREE] PvP Combat end: fleet=%s staying SeaStationed (FreeNav)\n", fleet.ID)
		} else {
			fleet.State = domain.FleetStateReturningFromAttack
			// Set target to home island
			var homeIsland domain.Island
			if err := db.Where("id = ?", fleet.IslandID).First(&homeIsland).Error; err == nil {
				fleet.TargetX = &homeIsland.X
				fleet.TargetY = &homeIsland.Y
			}
		}

		fleet.TargetIslandID = nil
		db.Save(fleet)
		logger.Info("[PVP_TRAVEL] Combat finished", "fleet_id", fleet.ID, "free_nav", fleet.FreeNav)
	} else {
		// Continue moving (no log spam)
	}
}

// handleReturningFromAttack checks if fleet arrived home and deposits loot
func handleReturningFromAttack(db *gorm.DB, fleet *domain.Fleet) {
	if fleet.TargetX == nil || fleet.TargetY == nil {
		logger.Warn("[PVP_TRAVEL] Fleet has invalid return target, resetting to Idle", "fleet_id", fleet.ID)
		fleet.State = domain.FleetStateIdle
		db.Save(fleet)
		return
	}

	// Get fleet's current position
	if len(fleet.Ships) == 0 {
		logger.Warn("[PVP_TRAVEL] Fleet has no ships, resetting to Idle", "fleet_id", fleet.ID)
		fleet.State = "Idle"
		db.Save(fleet)
		return
	}

	// Calculate distance to home (Float Precision!)
	ship := fleet.Ships[0]
	// distance := economy.CalculateDistance(int(ship.X), int(ship.Y), *fleet.TargetX, *fleet.TargetY)

	dx := float64(*fleet.TargetX) - ship.X
	dy := float64(*fleet.TargetY) - ship.Y
	distance := math.Sqrt(dx*dx + dy*dy)

	// Debug Log (Throttled)
	if time.Now().UnixNano()/int64(time.Millisecond)%5000 < 100 {
		fmt.Printf("[PVP_TRAVEL] Fleet %s (returning) dist=%.4f\n", fleet.Name, distance)
	}

	// Move ships toward home if not arrived
	if distance > 5 {
		// (Le moteur fait normalement ce déplacement en mémoire, voir
		// stepTowardFixedTarget. Ce chemin ne sert plus qu'à l'entrée base.)
		speed := consumeTravelRum(fleet, fleet.Island.Player.Captains)
		moveEachShipToward(fleet, speed)
		for i := range fleet.Ships {
			db.Save(&fleet.Ships[i])
		}
		db.Save(fleet)
		return
	}

	// Check if arrived home (distance < 5 units)
	if distance < 5 {
		logger.Info("[PVP_TRAVEL] Fleet arrived home, depositing loot", "fleet_id", fleet.ID)

		// Deposit loot (From Cargo now, covering both Loot and any other stock)
		depositedLog := ""
		keptRum := 0.0
		if len(fleet.Cargo) > 0 {
			var island domain.Island
			if err := db.Where("id = ?", fleet.IslandID).First(&island).Error; err == nil {
				// Deserialize resources if needed
				if island.Resources == nil {
					island.Resources = make(map[domain.ResourceType]float64)
				}

				// Add all Cargo to island (sauf la réserve de rhum, qui
				// reste à bord pour la prochaine sortie)
				for resType, amount := range fleet.Cargo {
					if resType == domain.Rum {
						amount = economy.FleetRumToUnload(amount, fleet)
						keptRum = fleet.Cargo[resType] - amount
					}
					if amount > 0 {
						island.Resources[resType] += amount
						depositedLog += fmt.Sprintf("%.0f %s, ", amount, resType)
					}
				}

				// Serialize resources
				resJSON, _ := json.Marshal(island.Resources)
				island.ResourcesJSON = resJSON

				db.Save(&island)
			}
		}

		// Fallback: If Cargo was empty but AttackLoot existed (migration case?), deposit AttackLoot
		// This handles in-flight fleets during update
		if len(fleet.Cargo) == 0 && len(fleet.AttackLoot) > 0 {
			var island domain.Island
			if err := db.Where("id = ?", fleet.IslandID).First(&island).Error; err == nil {
				// Deserialize resources if needed
				if island.Resources == nil {
					island.Resources = make(map[domain.ResourceType]float64)
				}
				for resType, amount := range fleet.AttackLoot {
					island.Resources[resType] += amount
					depositedLog += fmt.Sprintf("%.0f %s (legacy), ", amount, resType)
				}
				resJSON, _ := json.Marshal(island.Resources)
				island.ResourcesJSON = resJSON
				db.Save(&island)
			}
		}

		// Reset fleet
		fleet.State = domain.FleetStateIdle
		fleet.TargetX = nil
		fleet.TargetY = nil
		fleet.AttackLoot = nil
		fleet.AttackLootJSON = nil
		// Cale vidée après le dépôt. Une map vide (et pas nil) : avec nil, le
		// hook BeforeSave ne réécrivait pas la colonne, la cargaison restait en
		// base et le butin était compté deux fois (île + flotte).
		fleet.Cargo = map[domain.ResourceType]float64{}
		if keptRum > 0 {
			fleet.Cargo[domain.Rum] = keptRum
		}

		db.Save(fleet)
		logger.Info("[PVP_TRAVEL] Fleet reset to Idle", "fleet_id", fleet.ID)
	} else {
		// Continue moving (no log spam)
	}
}

// handleChasingPvP handles real-time pursuit of another player's fleet
func handleChasingPvP(db *gorm.DB, fleet *domain.Fleet) {
	if fleet.ChasingFleetID == nil {
		failIntercept(db, fleet, "no_target_id", false)
		return
	}

	// 1. Load Target Fleet
	var target domain.Fleet
	if err := db.Preload("Ships").First(&target, "id = ?", *fleet.ChasingFleetID).Error; err != nil {
		failIntercept(db, fleet, "target_lost", false)
		return
	}

	// 1b. La cible a franchi un passage (mer <-> océan) : plus sur la même
	// carte, elle s'est échappée.
	var targetIsland domain.Island
	if err := db.Select("id", "sea_id").First(&targetIsland, "id = ?", target.IslandID).Error; err != nil ||
		!ocean.SameWaters(fleet.Zone, fleet.Island.SeaID, target.Zone, targetIsland.SeaID) {
		failIntercept(db, fleet, "other_waters", true)
		return
	}

	// 2. Safe Harbor Check (Is the target at its island?)
	// If target is Docked or Idle at island, it's safe.
	if target.State == domain.FleetStateIdle || target.State == domain.FleetStateStationed {
		failIntercept(db, fleet, "safe_harbor", true)
		return
	}

	// 3. Timeout Check (2 minutes)
	if fleet.InterceptStartedAt != nil && time.Since(*fleet.InterceptStartedAt) > 2*time.Minute {
		failIntercept(db, fleet, "timeout", true)
		return
	}

	// 4. Update Destination (Real-time Tracking)
	if len(target.Ships) == 0 {
		failIntercept(db, fleet, "target_no_ships", false)
		return
	}
	targetShip := target.Ships[0]
	tx := int(targetShip.X)
	ty := int(targetShip.Y)
	fleet.TargetX = &tx
	fleet.TargetY = &ty

	// 5. Calculate Distance
	if len(fleet.Ships) == 0 {
		returnHome(db, fleet)
		return
	}
	ship := fleet.Ships[0]
	dx := targetShip.X - ship.X
	dy := targetShip.Y - ship.Y
	distance := math.Sqrt(dx*dx + dy*dy)

	// 6. Contact Detection
	if distance <= CONTACT_RADIUS {
		fmt.Printf("[PVP_INTERCEPT] contact! trigger combat attacker=%s target=%s dist=%.2f\n", fleet.ID, target.ID, distance)

		// CLEAR CHASE FIELDS on both sides first to avoid infinite loops if combat logic fails
		targetID := target.ID
		db.Model(&domain.Fleet{}).Where("id = ?", targetID).Update("chased_by_fleet_id", nil)
		fleet.ChasingFleetID = nil
		fleet.InterceptStartedAt = nil
		fleet.InterceptTargetPlayerID = nil

		// Load target island ID for loot/shield logic (ExecutePvpCombat requires it)
		// Trigger combat using existing SSOT path
		combatRes, loot, err := executePvpCombat(db, fleet, target.IslandID, &target)
		if err != nil {
			fmt.Printf("[PVP_INTERCEPT] combat error: %v\n", err)
			returnHome(db, fleet)
			return
		}

		// Apply results (similar to handleTravelingToAttack)
		if combatRes.Winner == "fleet_a" && len(loot) > 0 {
			fleet.AttackLoot = loot
			lootJSON, _ := json.Marshal(loot)
			fleet.AttackLootJSON = lootJSON

			if fleet.Cargo == nil {
				fleet.Cargo = make(map[domain.ResourceType]float64)
			}
			for res, amount := range loot {
				fleet.Cargo[res] += amount
			}
		}

		setCombatReport(db, fleet, "pvp", islandOwnerName(db, target.IslandID), combatRes, loot)

		if fleetWiped(fleet) {
			// plus de navires : rien à ramener
		} else if fleet.FreeNav {
			fleet.State = domain.FleetStateSeaStationed
			fleet.TargetX = nil
			fleet.TargetY = nil
		} else {
			fleet.State = domain.FleetStateReturningFromAttack
			// Set target to home island
			var homeIsland domain.Island
			if err := db.Where("id = ?", fleet.IslandID).First(&homeIsland).Error; err == nil {
				fleet.TargetX = &homeIsland.X
				fleet.TargetY = &homeIsland.Y
			}
		}
		db.Save(fleet)
		return
	}

	// 7. Movement & Rhum Consumption (Logic shared with TravelingToAttack helper)
	handlePvpMovement(db, fleet, dx, dy, distance)
}

// handlePvpMovement : déplacement + sauvegarde (entrée base uniquement).
func handlePvpMovement(db *gorm.DB, fleet *domain.Fleet, dx, dy, distance float64) {
	applyPvpMovement(fleet, dx, dy, distance, fleet.Island.Player.Captains)
	for i := range fleet.Ships {
		db.Save(&fleet.Ships[i])
	}
	db.Save(fleet)
}

// failIntercept handles interception failure cases (timeout, safe harbor)
func failIntercept(db *gorm.DB, fleet *domain.Fleet, reason string, applyCooldown bool) {
	fmt.Printf("[PVP_INTERCEPT] fail reason=%s attacker_fleet=%s\n", reason, fleet.ID)

	targetFleetID := fleet.ChasingFleetID
	targetPlayerID := fleet.InterceptTargetPlayerID

	// 1. Clear fields on attacker
	if fleet.FreeNav {
		fleet.State = domain.FleetStateSeaStationed
		fleet.TargetX = nil
		fleet.TargetY = nil
	} else {
		returnHome(db, fleet)
	}
	fleet.ChasingFleetID = nil
	fleet.InterceptStartedAt = nil
	fleet.InterceptTargetPlayerID = nil
	db.Save(fleet)

	// 2. Clear fields on target if known
	if targetFleetID != nil {
		db.Model(&domain.Fleet{}).Where("id = ?", *targetFleetID).Update("chased_by_fleet_id", nil)
	}

	// 3. Apply Cooldown if applicable
	if applyCooldown && targetPlayerID != nil {
		blockedUntil := time.Now().Add(10 * time.Minute)

		// Get attacker player ID from island
		var island domain.Island
		if err := db.Select("player_id").First(&island, "id = ?", fleet.IslandID).Error; err == nil {
			// Upsert cooldown
			var cooldown domain.PvPInterceptCooldown
			if err := db.Where("attacker_player_id = ? AND target_player_id = ?", island.PlayerID, *targetPlayerID).First(&cooldown).Error; err == nil {
				db.Model(&cooldown).Update("blocked_until", blockedUntil)
			} else {
				db.Create(&domain.PvPInterceptCooldown{
					AttackerPlayerID: island.PlayerID,
					TargetPlayerID:   *targetPlayerID,
					BlockedUntil:     blockedUntil,
				})
			}
			fmt.Printf("[PVP_INTERCEPT] cooldown applied: attacker=%s target=%s until=%v\n", island.PlayerID, *targetPlayerID, blockedUntil)
		}
	}
}

// dropDestroyedShips retire de la flotte en mémoire les navires coulés.
// Sans ça, le db.Save(fleet) qui suit (retour au port) réinsère les navires
// que DestroyShipHard vient d'effacer : ils « ressuscitaient » après chaque
// défaite.
func dropDestroyedShips(fleet *domain.Fleet, destroyed []uuid.UUID) {
	if fleet == nil || len(destroyed) == 0 {
		return
	}
	gone := make(map[uuid.UUID]bool, len(destroyed))
	for _, id := range destroyed {
		gone[id] = true
	}
	kept := fleet.Ships[:0]
	for _, sh := range fleet.Ships {
		if !gone[sh.ID] {
			kept = append(kept, sh)
		}
	}
	fleet.Ships = kept
}
