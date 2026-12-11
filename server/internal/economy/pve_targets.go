package economy

// Cibles PvE (06/12/2026, choix de Kevin) : les cibles sont COMMUNES à tous
// les joueurs d'une même mer. Premier arrivé, premier servi : une cible
// coulée disparaît pour tout le monde et réapparaît ailleurs dans sa zone
// après respawn_minutes. Réglages dans configs/pve.json (sections tiers et
// sea). Seul le « Navire perdu » du tutoriel reste propre à chaque joueur.

import (
	"fmt"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/gamedata"
	"github.com/TheXmyst/Sea-Dogs/server/internal/ocean"
	"github.com/TheXmyst/Sea-Dogs/server/internal/seanav"
	"github.com/google/uuid"
)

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

	// Elite : ennemi d'élite (11/12/2026, « kraken »), réglé dans la section
	// elites de configs/pve.json. Tier = palier dont il a la force.
	Elite string `json:"elite,omitempty"`

	// Cibles partagées : point autour duquel la cible patrouille.
	HomeX float64 `json:"-"`
	HomeY float64 `json:"-"`
}

// BossTargetLookup : renvoie le boss de l'événement en cours s'il a cet id
// (branché par le paquet events). Le boss est le même pour tout le monde.
var BossTargetLookup func(id uuid.UUID) *PveTarget

// IslandPos : position d'une île (pour garder les cibles à l'écart).
type IslandPos struct{ X, Y float64 }

// pendingRespawn : une cible coulée qui attend de réapparaître.
type pendingRespawn struct {
	Tier  int
	Elite string // ennemi d'élite (sinon cible normale du palier)
	At    time.Time
}

// SunkInfo : qui a coulé une cible, et quand (pour prévenir les autres
// flottes qui la chassaient).
type SunkInfo struct {
	By string
	At time.Time
}

// seaPvePool : les cibles communes d'une mer.
type seaPvePool struct {
	SeaID      uuid.UUID
	Targets    []PveTarget
	Pending    []pendingRespawn
	Islands    []IslandPos
	IslandsAt  time.Time
	Sunk       map[uuid.UUID]SunkInfo
	rng        *rand.Rand
	nextSerial int
}

var (
	pvePools       = make(map[uuid.UUID]*seaPvePool) // par mer
	playerSea      = make(map[uuid.UUID]uuid.UUID)   // joueur -> mer
	tutorialWrecks = make(map[uuid.UUID]*PveTarget)  // joueur -> Navire perdu
	pveCacheMutex  sync.RWMutex
)

// sunkMemory : durée pendant laquelle on se souvient qui a coulé une cible.
const sunkMemory = 15 * time.Minute

// islandsRefresh : fréquence de mise à jour de la liste des îles d'une mer.
const islandsRefresh = 2 * time.Minute

// SeaPoolNeedsIslands indique si la liste des îles de la mer doit être
// (re)chargée par l'appelant (création du pool ou liste trop ancienne).
func SeaPoolNeedsIslands(seaID uuid.UUID) bool {
	pveCacheMutex.RLock()
	defer pveCacheMutex.RUnlock()
	p, ok := pvePools[seaID]
	return !ok || time.Since(p.IslandsAt) > islandsRefresh
}

// SeaTargetCount : nombre de cibles d'une mer selon son nombre d'îles.
func SeaTargetCount(islands int) int {
	sc := GetPveConfig().Sea
	n := int(math.Ceil(float64(islands) * sc.TargetsPerIsland))
	if n < sc.MinTargets {
		n = sc.MinTargets
	}
	if n > sc.MaxTargets {
		n = sc.MaxTargets
	}
	return n
}

// SeaTierCounts : répartition de n cibles entre les paliers (share de
// chaque palier arrondi vers le bas, au moins 1 par palier, le reste au
// palier 1 : avec 9 paliers, arrondir au plus proche donnait plus de
// cibles au palier 2 qu'au palier 1).
func SeaTierCounts(n int) []int {
	tiers := GetPveConfig().Tiers
	counts := make([]int, len(tiers))
	used := 0
	for i := len(tiers) - 1; i >= 1; i-- {
		c := int(math.Floor(float64(n)*tiers[i].Share + 1e-9))
		if c < 1 {
			c = 1
		}
		counts[i] = c
		used += c
	}
	counts[0] = n - used
	if counts[0] < 1 {
		counts[0] = 1
	}
	return counts
}

// GetSeaPveTargets renvoie les cibles PvE visibles par un joueur : celles de
// sa mer (communes) + son Navire perdu s'il est encore au tutoriel.
// islands : îles de la mer, à fournir quand SeaPoolNeedsIslands le demande
// (sinon nil : la liste en mémoire est gardée).
func GetSeaPveTargets(playerID, seaID uuid.UUID, islands []IslandPos) []PveTarget {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()
	playerSea[playerID] = seaID
	p, ok := pvePools[seaID]
	if !ok {
		p = &seaPvePool{SeaID: seaID, Sunk: map[uuid.UUID]SunkInfo{},
			rng: rand.New(rand.NewSource(time.Now().UnixNano()))}
		pvePools[seaID] = p
	}
	if islands != nil {
		p.Islands = islands
		p.IslandsAt = time.Now()
	}
	p.fill(time.Now())

	out := make([]PveTarget, 0, len(p.Targets)+1)
	if w := tutorialWrecks[playerID]; w != nil {
		out = append(out, *w)
	}
	out = append(out, p.Targets...)
	return out
}

// RecentlySunk : cibles de la mer coulées il y a peu (id -> qui).
func RecentlySunk(seaID uuid.UUID) map[uuid.UUID]SunkInfo {
	pveCacheMutex.RLock()
	defer pveCacheMutex.RUnlock()
	out := map[uuid.UUID]SunkInfo{}
	if p := pvePools[seaID]; p != nil {
		for id, s := range p.Sunk {
			if time.Since(s.At) < sunkMemory {
				out[id] = s
			}
		}
	}
	return out
}

// SunkBy : qui a coulé cette cible récemment ("" si inconnue).
func SunkBy(playerID, targetID uuid.UUID) string {
	pveCacheMutex.RLock()
	defer pveCacheMutex.RUnlock()
	if p := pvePools[playerSea[playerID]]; p != nil {
		if s, ok := p.Sunk[targetID]; ok && time.Since(s.At) < sunkMemory {
			return s.By
		}
	}
	return ""
}

// fill : complète la mer jusqu'au nombre de cibles voulu (au démarrage, ou
// quand la mer grandit) et fait réapparaître les cibles dont le délai est
// passé. Appelé verrou pris.
func (p *seaPvePool) fill(now time.Time) {
	// Réapparitions dues
	kept := p.Pending[:0]
	for _, r := range p.Pending {
		if now.Before(r.At) {
			kept = append(kept, r)
			continue
		}
		if r.Elite != "" {
			if e, ok := GetPveElite(r.Elite); ok {
				p.spawnElite(e, now)
			}
			continue
		}
		p.spawn(r.Tier, now)
	}
	p.Pending = kept
	p.fillElites(now)

	// Complément : cibles vivantes + en attente, par palier
	want := SeaTierCounts(SeaTargetCount(len(p.Islands)))
	have := make([]int, len(want))
	for _, t := range p.Targets {
		if t.Elite == "" && t.Tier >= 1 && t.Tier <= len(have) {
			have[t.Tier-1]++
		}
	}
	for _, r := range p.Pending {
		if r.Elite == "" && r.Tier >= 1 && r.Tier <= len(have) {
			have[r.Tier-1]++
		}
	}
	for i := range want {
		for ; have[i] < want[i]; have[i]++ {
			p.spawn(i+1, now)
		}
	}

	// Oubli des vieilles cibles coulées
	for id, s := range p.Sunk {
		if now.Sub(s.At) > sunkMemory {
			delete(p.Sunk, id)
		}
	}
}

// highSea : le point (x, y) de la haute mer, au hasard. false si la mer n'a
// pas de haute mer (réglage absent).
func (p *seaPvePool) highSeaPoint() (float64, float64, bool) {
	sc := GetPveConfig().Sea
	in, out := sc.HighSeaInner, sc.HighSeaOuter
	if out <= in {
		return 0, 0, false
	}
	for {
		x := (p.rng.Float64()*2 - 1) * out
		y := (p.rng.Float64()*2 - 1) * out
		if math.Max(math.Abs(x), math.Abs(y)) >= in {
			return x, y, true
		}
	}
}

// IsHighSea : la cible vit-elle en haute mer (gros paliers et élites) ?
func isHighSea(tier int, elite bool) bool {
	return elite || GetPveTier(tier).HighSea
}

// spawnPoint : un point dans la zone du palier, à l'écart des autres cibles
// et des îles. Après plusieurs essais ratés, on relâche les écarts.
// highSea (11/12/2026) : gros paliers et élites dans l'anneau autour des îles,
// loin du passage vers l'océan.
func (p *seaPvePool) spawnPoint(tier int, highSea bool) (float64, float64) {
	sc := GetPveConfig().Sea
	zone := GetPveTier(tier).ZoneRadius
	var bx, by, bestScore float64 = 0, 0, -1
	for try := 0; try < 200; try++ { // 200 essais : 9 paliers, centre plus chargé (07/12)
		var x, y float64
		hx, hy, okHigh := 0.0, 0.0, false
		if highSea {
			hx, hy, okHigh = p.highSeaPoint()
		}
		if okHigh {
			x, y = hx, hy
		} else if zone > 0 {
			a := p.rng.Float64() * 2 * math.Pi
			r := zone * math.Sqrt(p.rng.Float64())
			x, y = r*math.Cos(a), r*math.Sin(a)
		} else {
			x = (p.rng.Float64()*2 - 1) * sc.HalfSize
			y = (p.rng.Float64()*2 - 1) * sc.HalfSize
		}
		// distance à la cible et à l'île les plus proches
		score := math.Inf(1)
		for _, t := range p.Targets {
			if d := math.Hypot(t.HomeX-x, t.HomeY-y) / math.Max(sc.Spacing, 1); d < score {
				score = d
			}
		}
		for _, is := range p.Islands {
			if d := math.Hypot(is.X-x, is.Y-y) / math.Max(sc.IslandClearance, 1); d < score {
				score = d
			}
		}
		if sc.GateClearance > 0 {
			if d := math.Hypot(ocean.SeaGateX-x, ocean.SeaGateY-y) / sc.GateClearance; d < score {
				score = d
			}
		}
		if score >= 1 {
			return x, y
		}
		if score > bestScore {
			bestScore, bx, by = score, x, y
		}
	}
	return bx, by
}

// spawn : crée une cible du palier dans sa zone. Appelé verrou pris.
func (p *seaPvePool) spawn(tier int, now time.Time) {
	p.spawnAt(tier, isHighSea(tier, false), now)
}

// spawnAt : comme spawn, en choisissant la zone (haute mer ou non).
func (p *seaPvePool) spawnAt(tier int, highSea bool, now time.Time) {
	tc := GetPveTier(tier)
	x, y := p.spawnPoint(tier, highSea)

	dummy := domain.Fleet{}
	for _, st := range tc.Ships {
		dummy.Ships = append(dummy.Ships, domain.Ship{Type: st})
	}
	// rareté et pièces du palier (07/12/2026)
	captain := PveTierCaptain(tier, fmt.Sprintf("Capitaine %s", tc.Names[p.rng.Intn(len(tc.Names))]),
		tc.CaptainLevelMin+p.rng.Intn(tc.CaptainLevelMax-tc.CaptainLevelMin+1))
	skills := []string{"wind_favorable_speed_bonus", "wind_never_unfavorable", "nav_morale_decay_reduction"}
	captain.SkillID = skills[p.rng.Intn(len(skills))]

	p.nextSerial++
	legacy := fmt.Sprintf("npc-%s-%d-%d", p.SeaID.String(), now.UnixNano(), p.nextSerial)
	t := PveTarget{
		LegacyID:     legacy,
		ID:           uuid.NewSHA1(uuid.NameSpaceOID, []byte(legacy)),
		X:            int(x),
		Y:            int(y),
		RealX:        x,
		RealY:        y,
		HomeX:        x,
		HomeY:        y,
		Speed:        ComputeTravelSpeed(&dummy, true),
		Tier:         tier,
		Name:         tc.Names[p.rng.Intn(len(tc.Names))],
		Ships:        append([]string(nil), tc.Ships...),
		Captain:      captain,
		NextChangeAt: now,
	}
	t.TargetX, t.TargetY = p.patrolPoint(x, y)
	p.Targets = append(p.Targets, t)
}

// patrolPoint : prochaine destination d'une cible, autour de son point,
// jamais sur une île (11/12/2026).
func (p *seaPvePool) patrolPoint(homeX, homeY float64) (float64, float64) {
	sc := GetPveConfig().Sea
	lim := math.Max(sc.HalfSize, sc.HighSeaOuter)
	obs := p.navIslands()
	x, y := homeX, homeY
	for try := 0; try < 10; try++ {
		a := p.rng.Float64() * 2 * math.Pi
		r := sc.PatrolRadius * math.Sqrt(p.rng.Float64())
		x = math.Max(-lim, math.Min(lim, homeX+r*math.Cos(a)))
		y = math.Max(-lim, math.Min(lim, homeY+r*math.Sin(a)))
		if !seanav.Inside(x, y, obs) {
			return x, y
		}
	}
	return homeX, homeY
}

// navIslands : les îles de la mer, pour le contournement.
func (p *seaPvePool) navIslands() []seanav.Island {
	out := make([]seanav.Island, len(p.Islands))
	for i, is := range p.Islands {
		out[i] = seanav.Island{X: is.X, Y: is.Y}
	}
	return out
}

// pveNav : chemins des cibles PvE autour des îles.
var pveNav = seanav.NewNavigator()

// GetPveTargetByUUID : une cible visible par ce joueur (sa mer, son Navire
// perdu, ou le boss du jour), en copie. nil si elle n'existe plus.
func GetPveTargetByUUID(playerID uuid.UUID, targetUUID uuid.UUID) *PveTarget {
	pveCacheMutex.RLock()
	if w := tutorialWrecks[playerID]; w != nil && w.ID == targetUUID {
		c := *w
		pveCacheMutex.RUnlock()
		return &c
	}
	if seaID, ok := playerSea[playerID]; ok {
		if p := pvePools[seaID]; p != nil {
			for i := range p.Targets {
				if p.Targets[i].ID == targetUUID {
					c := p.Targets[i] // copie : la liste bouge sous le verrou
					pveCacheMutex.RUnlock()
					return &c
				}
			}
		}
	}
	pveCacheMutex.RUnlock()

	if BossTargetLookup != nil {
		return BossTargetLookup(targetUUID)
	}
	return nil
}

// ConsumePveTarget : la cible a été coulée par ce joueur. Elle disparaît
// pour toute la mer et réapparaîtra après respawn_minutes.
func ConsumePveTarget(playerID uuid.UUID, targetID string) {
	ConsumePveTargetBy(playerID, targetID, "")
}

// ConsumePveTargetBy : comme ConsumePveTarget, en retenant le nom du joueur
// (affiché aux autres flottes qui chassaient la même cible).
func ConsumePveTargetBy(playerID uuid.UUID, targetID string, byName string) {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()

	if w := tutorialWrecks[playerID]; w != nil && (w.ID.String() == targetID || w.LegacyID == targetID) {
		delete(tutorialWrecks, playerID)
		return
	}
	p := pvePools[playerSea[playerID]]
	if p == nil {
		return
	}
	now := time.Now()
	for i, t := range p.Targets {
		if t.ID.String() != targetID && t.LegacyID != targetID {
			continue
		}
		p.Targets = append(p.Targets[:i], p.Targets[i+1:]...)
		minutes := GetPveTier(t.Tier).RespawnMinutes
		if e, ok := GetPveElite(t.Elite); ok {
			minutes = e.RespawnMinutes
		}
		delay := time.Duration(minutes * float64(time.Minute))
		p.Pending = append(p.Pending, pendingRespawn{Tier: t.Tier, Elite: t.Elite, At: now.Add(delay)})
		p.Sunk[t.ID] = SunkInfo{By: byName, At: now}
		return
	}
}

// TutorialWreckName : nom affiché de la cible du tutoriel.
const TutorialWreckName = "Navire perdu"

// TutorialWreckHull : coque du Navire perdu (part de la santé max).
const TutorialWreckHull = 0.3

// EnsureTutorialWreck : crée le « Navire perdu » du joueur (immobile, tout
// près de son île, sans équipage, visible par lui seul) s'il n'existe pas.
// À appeler tant que le joueur n'a pas fini le tutoriel.
func EnsureTutorialWreck(playerID uuid.UUID, islandX, islandY int) {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()
	if tutorialWrecks[playerID] != nil {
		return
	}
	tc := GetPveTier(1)
	x, y := float64(islandX)+140, float64(islandY)+60
	legacy := fmt.Sprintf("wreck-%s", playerID.String())
	tutorialWrecks[playerID] = &PveTarget{
		LegacyID: legacy,
		ID:       uuid.NewSHA1(uuid.NameSpaceOID, []byte(legacy)),
		X:        int(x), Y: int(y),
		RealX: x, RealY: y, TargetX: x, TargetY: y, HomeX: x, HomeY: y,
		Tier:  1,
		Name:  TutorialWreckName,
		Ships: append([]string(nil), tc.Ships...),
		Captain: domain.Captain{
			ID: uuid.New(), Name: "Capitaine sans équipage", Level: 1, Rarity: domain.RarityCommon, TemplateID: NpcCaptainTemplate,
		},
		Wreck: true,
	}
}

// NpcFleetForTarget : la flotte PNJ d'une cible (le Navire perdu du tuto est
// un sloop très abîmé, sans équipage et sans moral).
func NpcFleetForTarget(t *PveTarget) domain.Fleet {
	if e, ok := GetPveElite(t.Elite); ok {
		return GenerateEliteFleet(e, t.ID.String())
	}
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
			MaxHealth: baseStats.HP * math.Max(1, tc.HullFactor), // coque renforcée au-delà de 1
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

// UpdatePveTargetSimulation : fait patrouiller les cibles de chaque mer
// autour de leur point et gère les réapparitions.
func UpdatePveTargetSimulation(delta float64, islands []domain.Island) {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()

	now := time.Now()
	for _, p := range pvePools {
		p.fill(now)
		obs := p.navIslands()
		for i := range p.Targets {
			t := &p.Targets[i]
			refreshEliteCaptain(t, now)
			if t.Elite != "" {
				continue // les Krakens ne bougent pas (11/12/2026)
			}

			dx := t.TargetX - t.RealX
			dy := t.TargetY - t.RealY
			dist := math.Sqrt(dx*dx + dy*dy)

			// 1. Nouvelle destination (patrouille autour du point)
			if dist < 5.0 || (!t.NextChangeAt.IsZero() && now.After(t.NextChangeAt)) {
				t.TargetX, t.TargetY = p.patrolPoint(t.HomeX, t.HomeY)
				t.NextChangeAt = now.Add(time.Duration(30+p.rng.Intn(90)) * time.Second)
				dx = t.TargetX - t.RealX
				dy = t.TargetY - t.RealY
				dist = math.Sqrt(dx*dx + dy*dy)
			}
			if dist <= 0 {
				continue
			}

			// 2. Vent + capitaine (les PNJ n'ont pas de technos)
			angleDeg := math.Atan2(dy, dx) * (180 / math.Pi)
			if angleDeg < 0 {
				angleDeg += 360
			}
			windMultiplier := 1.0
			if GlobalWeather != nil {
				windMultiplier = GlobalWeather.GetWindFactor(angleDeg)
			}
			capEff := ComputeCaptainEffects(&t.Captain)
			windMultiplier = ApplyWindWithCaptain(capEff, windMultiplier)
			captainMultiplier := CaptainSpeedMultiplier(capEff, DefaultFleetMorale, false)

			// 3. Déplacement, en contournant les îles (11/12/2026)
			wx, wy := pveNav.Next(t.ID.String(), t.RealX, t.RealY, t.TargetX, t.TargetY, obs)
			wdx, wdy := wx-t.RealX, wy-t.RealY
			wd := math.Hypot(wdx, wdy)
			if wd <= 0 {
				continue
			}
			move := t.Speed * captainMultiplier * windMultiplier * delta
			if move > wd {
				move = wd
			}
			t.RealX += wdx / wd * move
			t.RealY += wdy / wd * move
			t.X = int(t.RealX)
			t.Y = int(t.RealY)
		}
	}
}
