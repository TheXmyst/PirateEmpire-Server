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

// PveTargetCacheEntry : les cibles PvE d'un joueur. Depuis le 02/12/2026
// (anti-farm), elles ne sont plus toutes régénérées toutes les 10 min : une
// cible battue laisse sa place vide (Respawns) et une nouvelle cible du même
// palier réapparaît après respawn_minutes (configs/pve.json).
type PveTargetCacheEntry struct {
	Targets   []PveTarget
	ExpiresAt time.Time // dernière demande + 10 min : au-delà, les cibles ne bougent plus
	PlayerID  uuid.UUID
	IslandX   int
	IslandY   int
	Respawns  []PveRespawn
	nextGen   int
}

// PveRespawn : une place libérée par une cible battue.
type PveRespawn struct {
	Tier int
	At   time.Time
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
}

var (
	pveTargetCache = make(map[uuid.UUID]*PveTargetCacheEntry)
	pveCacheMutex  sync.RWMutex
	cacheTTL       = 10 * time.Minute
)

// GetPveTargets : les cibles PvE du joueur. Elles sont créées à la première
// demande (ou si l'île a bougé), puis gardées ; les places libérées par des
// cibles battues sont remplies quand leur délai de réapparition est passé.
func GetPveTargets(playerID uuid.UUID, islandX, islandY int) []PveTarget {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()
	now := time.Now()
	entry, exists := pveTargetCache[playerID]
	if !exists || entry.IslandX != islandX || entry.IslandY != islandY {
		entry = &PveTargetCacheEntry{
			Targets:  generatePveTargets(playerID, islandX, islandY),
			PlayerID: playerID,
			IslandX:  islandX,
			IslandY:  islandY,
		}
		pveTargetCache[playerID] = entry
	}
	entry.ExpiresAt = now.Add(cacheTTL)
	refillPveTargets(entry, now)
	return append([]PveTarget(nil), entry.Targets...)
}

// refillPveTargets : fait réapparaître les cibles dont le délai est passé.
func refillPveTargets(entry *PveTargetCacheEntry, now time.Time) {
	if len(entry.Respawns) == 0 {
		return
	}
	rng := rand.New(rand.NewSource(now.UnixNano() + int64(entry.PlayerID[0])))
	kept := entry.Respawns[:0]
	for _, r := range entry.Respawns {
		if now.Before(r.At) || r.Tier < 1 || r.Tier > PveTierCount() {
			if r.Tier >= 1 && r.Tier <= PveTierCount() {
				kept = append(kept, r)
			}
			continue
		}
		entry.nextGen++
		entry.Targets = append(entry.Targets, newPveTarget(rng, entry.PlayerID, r.Tier, fmt.Sprintf("r%d", entry.nextGen), entry.IslandX, entry.IslandY))
	}
	entry.Respawns = kept
}

// PveNextRespawn : prochaine réapparition d'une cible de ce palier (zéro si
// aucune place n'est libre).
func PveNextRespawn(playerID uuid.UUID, tier int) time.Time {
	pveCacheMutex.RLock()
	defer pveCacheMutex.RUnlock()
	var next time.Time
	if entry, ok := pveTargetCache[playerID]; ok {
		for _, r := range entry.Respawns {
			if r.Tier == tier && (next.IsZero() || r.At.Before(next)) {
				next = r.At
			}
		}
	}
	return next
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
	if !exists {
		return nil
	}

	for i := range entry.Targets {
		if entry.Targets[i].ID == targetUUID {
			return &entry.Targets[i]
		}
	}

	return nil
}

// ConsumePveTarget retire une cible battue ; une nouvelle cible du même
// palier réapparaîtra après respawn_minutes.
func ConsumePveTarget(playerID uuid.UUID, targetID string) {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()

	entry, exists := pveTargetCache[playerID]
	if !exists {
		return
	}
	newTargets := make([]PveTarget, 0, len(entry.Targets))
	for _, t := range entry.Targets {
		if t.LegacyID == targetID || t.ID.String() == targetID {
			entry.Respawns = append(entry.Respawns, PveRespawn{
				Tier: t.Tier,
				At:   time.Now().Add(time.Duration(GetPveTier(t.Tier).RespawnMinutes) * time.Minute),
			})
			continue
		}
		newTargets = append(newTargets, t)
	}
	entry.Targets = newTargets
}

// generatePveTargets : TargetsPerTier cibles par palier autour de l'île
// (paliers et compositions dans configs/pve.json).
func generatePveTargets(playerID uuid.UUID, islandX, islandY int) []PveTarget {
	cfg := GetPveConfig()
	targets := make([]PveTarget, 0, cfg.TargetsPerTier*len(cfg.Tiers))
	rng := rand.New(rand.NewSource(time.Now().UnixNano() + int64(playerID[0])))
	count := 0
	for tier := 1; tier <= len(cfg.Tiers); tier++ {
		for j := 0; j < cfg.TargetsPerTier; j++ {
			targets = append(targets, newPveTarget(rng, playerID, tier, fmt.Sprint(count), islandX, islandY))
			count++
		}
	}
	return targets
}

// newPveTarget : une cible d'un palier, à 200-500 de l'île, qui part vers un
// point au hasard. key rend l'identifiant unique pour ce joueur.
func newPveTarget(rng *rand.Rand, playerID uuid.UUID, tier int, key string, islandX, islandY int) PveTarget {
	tc := GetPveTier(tier)

	angle := rng.Float64() * 2.0 * math.Pi
	radius := 200.0 + rng.Float64()*300.0
	x := math.Max(-1000, math.Min(1000, float64(islandX)+radius*math.Cos(angle)))
	y := math.Max(-1000, math.Min(1000, float64(islandY)+radius*math.Sin(angle)))
	tx := -1000.0 + rng.Float64()*2000.0
	ty := -1000.0 + rng.Float64()*2000.0

	// Vitesse : celle de la composition du palier (x1 pour les PNJ)
	dummyFleet := domain.Fleet{}
	for _, st := range tc.Ships {
		dummyFleet.Ships = append(dummyFleet.Ships, domain.Ship{Type: st})
	}
	baseSpeed := ComputeTravelSpeed(&dummyFleet, true)

	captain := domain.Captain{
		ID:         uuid.New(),
		Name:       fmt.Sprintf("Capitaine %s", tc.Names[rng.Intn(len(tc.Names))]),
		Level:      tc.CaptainLevelMin + rng.Intn(tc.CaptainLevelMax-tc.CaptainLevelMin+1),
		TemplateID: "npc_captain",
	}
	skills := []string{"wind_favorable_speed_bonus", "wind_never_unfavorable", "nav_morale_decay_reduction"}
	captain.SkillID = skills[rng.Intn(len(skills))]

	legacyID := fmt.Sprintf("npc-%s-%s", playerID.String(), key)
	return PveTarget{
		LegacyID:     legacyID,
		ID:           uuid.NewSHA1(uuid.NameSpaceOID, []byte(legacyID)),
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
	}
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
		// Joueur absent depuis 10 min : ses cibles ne bougent plus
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
