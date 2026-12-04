package economy

import (
	"fmt"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/gamedata"
	"github.com/google/uuid"
)

// PveTargetCacheEntry represents a cached PVE target entry
type PveTargetCacheEntry struct {
	Targets   []PveTarget
	ExpiresAt time.Time
	PlayerID  uuid.UUID
	IslandX   int
	IslandY   int
}

// PveTarget represents a PVE target (NPC fleet) on the world map
type PveTarget struct {
	ID       uuid.UUID `json:"id"`                  // Stable ID (UUID) - Canonical SSOT
	LegacyID string    `json:"legacy_id,omitempty"` // Legacy ID: "npc-<playerID>-<slotIndex>"
	X        int       `json:"x"`                   // Position X on world map (Legacy/Int)
	Y        int       `json:"y"`                   // Position Y on world map (Legacy/Int)
	Tier     int       `json:"tier"`                // Palier 1 à 4 (difficulté, configs/pve.json)
	Name     string    `json:"name"`                // Display name (e.g., "Corsaires égarés")
	Ships    []string  `json:"ships,omitempty"`     // composition de la flotte (types de navires)

	// Movement Simulation (New)
	RealX        float64        `json:"real_x"`                   // High-precision X
	RealY        float64        `json:"real_y"`                   // High-precision Y
	TargetX      float64        `json:"target_x"`                 // Destination X
	TargetY      float64        `json:"target_y"`                 // Destination Y
	Speed        float64        `json:"speed"`                    // Movement speed (units/sec)
	NextChangeAt time.Time      `json:"next_change_at,omitempty"` // Next trajectory change
	Captain      domain.Captain `json:"captain"`                  // Representative Captain

	// Wreck : le « Navire perdu » du tutoriel (immobile, sans équipage,
	// toujours battu). Voir EnsureTutorialWreck.
	Wreck bool `json:"wreck,omitempty"`

	// Boss : le boss de l'événement quotidien (commun à tous, immobile, ne
	// rend pas les coups). Voir internal/events.
	Boss bool `json:"boss,omitempty"`
}

// BossTargetLookup : renvoie le boss de l'événement en cours s'il a cet id
// (branché par le paquet events). Les cibles PvE classiques sont propres à
// chaque joueur ; le boss, lui, est le même pour tout le monde.
var BossTargetLookup func(id uuid.UUID) *PveTarget

var (
	pveTargetCache = make(map[uuid.UUID]*PveTargetCacheEntry)
	pveCacheMutex  sync.RWMutex
	cacheTTL       = 10 * time.Minute
)

// GetPveTargets returns 3 PVE targets for a player's island
// Uses cache if available and not expired, otherwise generates new targets
func GetPveTargets(playerID uuid.UUID, islandX, islandY int) []PveTarget {
	pveCacheMutex.RLock()
	entry, exists := pveTargetCache[playerID]
	pveCacheMutex.RUnlock()

	// Check if cache is valid
	if exists && time.Now().Before(entry.ExpiresAt) && entry.IslandX == islandX && entry.IslandY == islandY {
		return entry.Targets
	}

	// Generate new targets
	targets := generatePveTargets(playerID, islandX, islandY)

	// Update cache
	pveCacheMutex.Lock()
	pveTargetCache[playerID] = &PveTargetCacheEntry{
		Targets:   targets,
		ExpiresAt: time.Now().Add(cacheTTL),
		PlayerID:  playerID,
		IslandX:   islandX,
		IslandY:   islandY,
	}
	pveCacheMutex.Unlock()

	return targets
}

// GetPveTargetByID returns a target by ID (Legacy or UUID)
func GetPveTargetByID(playerID uuid.UUID, targetID string) *PveTarget {
	pveCacheMutex.RLock()
	defer pveCacheMutex.RUnlock()

	entry, exists := pveTargetCache[playerID]
	if !exists {
		return nil
	}

	for i := range entry.Targets {
		if entry.Targets[i].LegacyID == targetID || entry.Targets[i].ID.String() == targetID {
			return &entry.Targets[i]
		}
	}

	return nil
}

// GetPveTargetByUUID returns a target by UUID from cache
func GetPveTargetByUUID(playerID uuid.UUID, targetUUID uuid.UUID) *PveTarget {
	pveCacheMutex.RLock()
	defer pveCacheMutex.RUnlock()

	entry, exists := pveTargetCache[playerID]
	if exists {
		for i := range entry.Targets {
			if entry.Targets[i].ID == targetUUID {
				return &entry.Targets[i]
			}
		}
	}

	if BossTargetLookup != nil {
		return BossTargetLookup(targetUUID)
	}
	return nil
}

// ConsumePveTarget removes a target from cache (when engaged)
func ConsumePveTarget(playerID uuid.UUID, targetID string) {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()

	entry, exists := pveTargetCache[playerID]
	if !exists {
		return
	}

	// Remove the target from the list
	newTargets := make([]PveTarget, 0, len(entry.Targets))
	for _, t := range entry.Targets {
		if t.LegacyID != targetID && t.ID.String() != targetID {
			newTargets = append(newTargets, t)
		}
	}

	entry.Targets = newTargets
	// Cache expires immediately if all targets consumed, or keep remaining ones
	if len(newTargets) == 0 {
		delete(pveTargetCache, playerID)
	}
}

// generatePveTargets generates targets around the player's island with initial movement vectors
// (TargetsPerTier cibles par palier, paliers et compositions dans configs/pve.json).
func generatePveTargets(playerID uuid.UUID, islandX, islandY int) []PveTarget {
	cfg := GetPveConfig()
	targets := make([]PveTarget, 0, cfg.TargetsPerTier*len(cfg.Tiers))
	rng := rand.New(rand.NewSource(time.Now().UnixNano() + int64(playerID[0])))

	count := 0
	for tier := 1; tier <= len(cfg.Tiers); tier++ {
		tc := cfg.Tiers[tier-1]
		for j := 0; j < cfg.TargetsPerTier; j++ {
			// Random position 200-500 from island
			angle := rng.Float64() * 2.0 * math.Pi
			radius := 200.0 + rng.Float64()*300.0
			x := math.Max(-1000, math.Min(1000, float64(islandX)+radius*math.Cos(angle)))
			y := math.Max(-1000, math.Min(1000, float64(islandY)+radius*math.Sin(angle)))

			// 1. Random initial destination
			tx := -1000.0 + rng.Float64()*2000.0
			ty := -1000.0 + rng.Float64()*2000.0

			// 2. Vitesse : celle de la composition du palier (x1 pour les PNJ)
			dummyFleet := domain.Fleet{}
			for _, st := range tc.Ships {
				dummyFleet.Ships = append(dummyFleet.Ships, domain.Ship{Type: st})
			}
			baseSpeed := ComputeTravelSpeed(&dummyFleet, true)

			// 3. Capitaine représentatif du palier
			captain := domain.Captain{
				ID:         uuid.New(),
				Name:       fmt.Sprintf("Capitaine %s", tc.Names[rng.Intn(len(tc.Names))]),
				Level:      tc.CaptainLevelMin + rng.Intn(tc.CaptainLevelMax-tc.CaptainLevelMin+1),
				TemplateID: "npc_captain",
			}
			skills := []string{"wind_favorable_speed_bonus", "wind_never_unfavorable", "nav_morale_decay_reduction"}
			captain.SkillID = skills[rng.Intn(len(skills))]

			// Deterministic UUID for the target
			targetUUID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("npc-%s-%d", playerID.String(), count)))

			targets = append(targets, PveTarget{
				LegacyID:     fmt.Sprintf("npc-%s-%d", playerID.String(), count),
				ID:           targetUUID, // UUID for DB referencing
				X:            int(x),
				Y:            int(y),
				RealX:        x,
				RealY:        y,
				TargetX:      tx,
				TargetY:      ty,
				Speed:        baseSpeed,
				Tier:         tier,
				Name:         tc.Names[rng.Intn(len(tc.Names))],
				Ships:        append([]string(nil), tc.Ships...),
				Captain:      captain,
				NextChangeAt: time.Now().Add(time.Duration(30+rng.Intn(60)) * time.Second),
			})
			count++
		}
	}

	return targets
}

// TutorialWreckName : nom affiché de la cible du tutoriel.
const TutorialWreckName = "Navire perdu"

// TutorialWreckHull : coque du Navire perdu (part de la santé max).
const TutorialWreckHull = 0.3

// EnsureTutorialWreck transforme une cible de tier 1 du joueur en « Navire
// perdu » : immobile, tout près de son île, sans équipage. À appeler après
// GetPveTargets tant que le joueur n'a pas fini le tutoriel.
func EnsureTutorialWreck(playerID uuid.UUID) {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()
	entry, ok := pveTargetCache[playerID]
	if !ok {
		return
	}
	for _, t := range entry.Targets {
		if t.Wreck {
			return
		}
	}
	for i := range entry.Targets {
		t := &entry.Targets[i]
		if t.Tier != 1 {
			continue
		}
		t.Wreck = true
		t.Name = TutorialWreckName
		t.RealX, t.RealY = float64(entry.IslandX)+140, float64(entry.IslandY)+60
		t.X, t.Y = int(t.RealX), int(t.RealY)
		t.TargetX, t.TargetY = t.RealX, t.RealY
		t.Speed = 0
		t.NextChangeAt = time.Time{}
		t.Captain.Name = "Capitaine sans équipage"
		t.Captain.Level = 1
		t.Captain.SkillID = ""
		return
	}
}

// NpcFleetForTarget : la flotte PNJ d'une cible (le Navire perdu du tuto est
// un sloop très abîmé, sans équipage et sans moral).
func NpcFleetForTarget(t *PveTarget) domain.Fleet {
	f := GenerateNpcFleet(t.Tier, t.ID.String())
	if !t.Wreck {
		return f
	}
	for i := range f.Ships {
		s := &f.Ships[i]
		s.Health = s.MaxHealth * TutorialWreckHull
		s.MilitiaWarriors, s.MilitiaArchers, s.MilitiaGunners = 0, 0, 0
	}
	morale := 5
	f.MoraleCruise = &morale
	return f
}

// GenerateNpcFleet : la flotte PNJ d'un palier (composition fixe, coque et
// moral lus dans configs/pve.json). Un palier inconnu donne le palier 1.
// Returns a domain.Fleet with ships but no player/island association
func GenerateNpcFleet(tier int, targetID string) domain.Fleet {
	tc := GetPveTier(tier)

	fleet := domain.Fleet{
		ID:    uuid.New(),
		Name:  fmt.Sprintf("NPC Fleet %s", targetID),
		Ships: make([]domain.Ship, 0, len(tc.Ships)),
	}

	for i, shipType := range tc.Ships {
		baseStats, err := gamedata.GetShipBaseStats(shipType)
		if err != nil {
			continue
		}
		ship := domain.Ship{
			ID:        uuid.New(),
			Name:      fmt.Sprintf("NPC %s %d", shipType, i+1),
			Type:      shipType,
			Health:    baseStats.HP * tc.HullFactor,
			MaxHealth: baseStats.HP,
			State:     "Ready",
			// No PlayerID, IslandID, FleetID for NPC ships (runtime only)
		}

		// Équipage : 1 matelot pour 10 PV, réparti à parts égales
		crewSize := int(baseStats.HP / 10)
		ship.MilitiaWarriors = crewSize / 3
		ship.MilitiaArchers = crewSize / 3
		ship.MilitiaGunners = crewSize / 3
		ship.MilitiaWarriors += crewSize - 3*(crewSize/3)

		fleet.Ships = append(fleet.Ships, ship)
	}

	if len(fleet.Ships) > 0 {
		fleet.FlagshipShipID = &fleet.Ships[0].ID
	}
	morale := tc.Morale
	fleet.MoraleCruise = &morale
	return fleet
}

// UpdatePveTargetSimulation updates PVE target positions (Random Walk)
// It iterates through the global cache and moves all active targets, applying speed modifiers.
func UpdatePveTargetSimulation(delta float64, islands []domain.Island) {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()

	now := time.Now()

	for playerID, entry := range pveTargetCache {
		// Skip expired entries
		if now.After(entry.ExpiresAt) {
			continue
		}

		// NPCs do NOT benefit from player technologies.
		techMultiplier := 1.0

		for i := range entry.Targets {
			t := &entry.Targets[i]
			if t.Wreck {
				continue // le Navire perdu du tuto attend sans bouger
			}

			// Direction vector
			dx := t.TargetX - t.RealX
			dy := t.TargetY - t.RealY
			dist := math.Sqrt(dx*dx + dy*dy)

			// 1. Destination Update (Random Walk)
			reached := dist < 5.0
			timeout := !t.NextChangeAt.IsZero() && now.After(t.NextChangeAt)

			if reached || timeout {
				seed := int64(playerID[0]) + int64(i)*1337
				rng := rand.New(rand.NewSource(now.UnixNano()/(1000*1000*100) + seed))

				t.TargetX = -1000.0 + rng.Float64()*2000.0
				t.TargetY = -1000.0 + rng.Float64()*2000.0
				t.NextChangeAt = now.Add(time.Duration(30+rng.Intn(90)) * time.Second)

				// Recalculate vector
				dx = t.TargetX - t.RealX
				dy = t.TargetY - t.RealY
				dist = math.Sqrt(dx*dx + dy*dy)
			}

			if dist > 0 {
				// 2. Calculate Wind Multiplier
				angleRad := math.Atan2(dy, dx)
				angleDeg := angleRad * (180 / math.Pi)
				if angleDeg < 0 {
					angleDeg += 360
				}

				windMultiplier := 1.0
				if GlobalWeather != nil {
					windMultiplier = GlobalWeather.GetWindFactor(angleDeg)
				}

				// 3. Captain (vent + vitesse)
				capEff := ComputeCaptainEffects(&t.Captain)
				windMultiplier = ApplyWindWithCaptain(capEff, windMultiplier)
				captainMultiplier := CaptainSpeedMultiplier(capEff, DefaultFleetMorale, false)

				// 4. Combine all modifiers: base * tech * captain * wind
				effectiveSpeed := t.Speed * techMultiplier * captainMultiplier * windMultiplier

				// 5. Execute Move
				move := effectiveSpeed * delta
				if move > dist {
					move = dist
				}

				ratio := move / dist
				t.RealX += dx * ratio
				t.RealY += dy * ratio

				// Sync legacy fields
				t.X = int(t.RealX)
				t.Y = int(t.RealY)
			}
		}
	}
}
