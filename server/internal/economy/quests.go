package economy

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
)

// =====================================================================
// Quêtes de progression
//
// Trois familles :
//   - "story"     (Histoire)  : le fil rouge, une quête à la fois, dans l'ordre ;
//   - "building"  (Bâtiments) : une quête par niveau de chaque bâtiment,
//                                générée à partir de configs/buildings.json ;
//   - "challenge" (Défis)     : objectifs annexes, débloqués par l'Hôtel de
//                                Ville ou par une autre quête.
//
// Le fichier configs/quests.json contient les quêtes Histoire et Défis et la
// règle de remboursement des quêtes Bâtiments. Ce fichier ne fait que DÉCRIRE
// les quêtes : la progression est calculée à partir de l'état réel du joueur
// (QuestPlayerState), donc une quête ne peut pas être « ratée ».
// =====================================================================

// Familles de quêtes.
const (
	QuestFamilyStory     = "story"
	QuestFamilyBuilding  = "building"
	QuestFamilyChallenge = "challenge"
)

// Compteurs d'événements (colonnes quest_<nom> de la table players).
const (
	QuestCounterCaptainPulls     = "captain_pulls"
	QuestCounterMilitiaRecruited = "militia_recruited"
	QuestCounterFleetsSent       = "fleets_sent"
	QuestCounterFleetsStationed  = "fleets_stationed"
	QuestCounterChatMessages     = "chat_messages"
	QuestCounterHarvested        = "harvested"
	QuestCounterSpeedupsUsed     = "speedups_used"

	// Compteurs de la table player_counters (07/12/2026).
	QuestCounterForgeFusions    = "forge_fusions"     // fusions tentées
	QuestCounterForgeSuccesses  = "forge_successes"   // fusions réussies
	QuestCounterForgeEpicPlus   = "forge_epic_plus"   // fusions réussies vers épique ou légendaire
	QuestCounterDuelsWon        = "duels_won"         // duels de capitaines gagnés (PvE et boss)
	QuestCounterHealSpeedups    = "heal_speedups"     // soins accélérés à l'Infirmerie
	QuestCounterBoostsUsed      = "boosts_used"       // boosts de production utilisés
	QuestCounterRumLoads        = "rum_loads"         // chargements de rhum à bord
	QuestCounterFlagshipChanges = "flagship_changes"  // changements de navire amiral
	QuestCounterCalendarWeeks   = "calendar_weeks"    // calendrier de connexion complété (case 7)
	QuestCounterLoginDays       = "login_days"        // cases du calendrier prises (= jours de connexion)
	QuestCounterMaxFleetsAtSea  = "max_fleets_at_sea" // record de flottes en mer en même temps
)

var knownQuestCounters = map[string]bool{
	QuestCounterCaptainPulls:     true,
	QuestCounterMilitiaRecruited: true,
	QuestCounterFleetsSent:       true,
	QuestCounterFleetsStationed:  true,
	QuestCounterChatMessages:     true,
	QuestCounterHarvested:        true,
	QuestCounterSpeedupsUsed:     true,
	QuestCounterForgeFusions:     true,
	QuestCounterForgeSuccesses:   true,
	QuestCounterForgeEpicPlus:    true,
	QuestCounterDuelsWon:         true,
	QuestCounterHealSpeedups:     true,
	QuestCounterBoostsUsed:       true,
	QuestCounterRumLoads:         true,
	QuestCounterFlagshipChanges:  true,
	QuestCounterCalendarWeeks:    true,
	QuestCounterLoginDays:        true,
	QuestCounterMaxFleetsAtSea:   true,
}

// Types d'objectifs reconnus.
var knownObjectiveTypes = map[string]bool{
	"building_level":    true, // building + level
	"buildings_level":   true, // buildings (ou ["all"]) + level
	"buildings_built":   true, // count bâtiments construits (Hôtel de Ville compris)
	"tech_count":        true, // count recherches terminées
	"tech":              true, // tech (identifiant)
	"ships_owned":       true, // count navires terminés (ship_type optionnel)
	"fleet_size":        true, // count navires dans une même flotte
	"ship_crewed":       true, // count navires avec capitaine + matelots
	"militia_all_types": true, // au moins un matelot de chaque type
	"captains_owned":    true, // count capitaines
	"captain_rarity":    true, // count capitaines de rareté >= rarity
	"captain_stars":     true, // un capitaine avec au moins count étoiles
	"pve_wins":          true, // count victoires PvE de ce tier ou plus (0 = tous)
	"counter":           true, // counter + count
	"guild":             true, // membre d'une guilde
	// 07/12/2026
	"equipped_count":        true, // count pièces portées par tous les capitaines
	"captain_equipped_full": true, // un capitaine qui porte au moins count pièces
	"equipment_rarity":      true, // une pièce (Sac ou portée) de rareté >= rarity
	"boss_attacks":          true, // count attaques du Capitaine des brumes
	"boss_pct":              true, // level = % de PV retirés atteint sur un boss attaqué
	"fleets_unlocked":       true, // count flottes utilisables (technos)
	"friends":               true, // count amis
}

// QuestReward : ce que rapporte une quête.
type QuestReward struct {
	Wood    float64 `json:"wood,omitempty"`
	Stone   float64 `json:"stone,omitempty"`
	Gold    float64 `json:"gold,omitempty"`
	Rum     float64 `json:"rum,omitempty"`
	Tickets int     `json:"tickets,omitempty"`
	// Items : objets du Sac (accélérateurs, caisses, coffres…).
	Items []Grant `json:"items,omitempty"`
	// Fragments du capitaine de la semaine (quêtes de la semaine).
	Shards         int    `json:"shards,omitempty"`
	ShardsName     string `json:"shards_name,omitempty"`
	ShardsTemplate string `json:"shards_template,omitempty"`
}

// Resources renvoie la récompense sous forme de ressources de l'île.
func (r QuestReward) Resources() map[domain.ResourceType]float64 {
	out := map[domain.ResourceType]float64{}
	add := func(res domain.ResourceType, v float64) {
		if v > 0 {
			out[res] = v
		}
	}
	add(domain.Wood, r.Wood)
	add(domain.Stone, r.Stone)
	add(domain.Gold, r.Gold)
	add(domain.Rum, r.Rum)
	if r.Tickets > 0 {
		out[domain.CaptainTicket] = float64(r.Tickets)
	}
	return out
}

// Add additionne deux récompenses.
func (r QuestReward) Add(o QuestReward) QuestReward {
	return QuestReward{
		Wood: r.Wood + o.Wood, Stone: r.Stone + o.Stone, Gold: r.Gold + o.Gold, Rum: r.Rum + o.Rum,
		Tickets: r.Tickets + o.Tickets,
		Items:   MergeGrants(append(append([]Grant{}, r.Items...), o.Items...)),
	}
}

// QuestObjective : ce qu'il faut accomplir.
type QuestObjective struct {
	Type      string   `json:"type"`
	Counter   string   `json:"counter,omitempty"`
	Building  string   `json:"building,omitempty"`
	Buildings []string `json:"buildings,omitempty"`
	Level     int      `json:"level,omitempty"`
	Count     int      `json:"count,omitempty"`
	Tier      int      `json:"tier,omitempty"`
	Tech      string   `json:"tech,omitempty"`
	Rarity    string   `json:"rarity,omitempty"`
	ShipType  string   `json:"ship_type,omitempty"`
}

// QuestDef : une quête telle que décrite dans la configuration.
type QuestDef struct {
	ID          string         `json:"id"`
	Family      string         `json:"family"`
	Phase       int            `json:"phase"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Tutorial    string         `json:"tutorial,omitempty"`
	MinTownHall int            `json:"min_townhall,omitempty"`
	After       string         `json:"after,omitempty"`
	Objective   QuestObjective `json:"objective"`
	Reward      QuestReward    `json:"reward"`
	// CrateBonus : caisses de ressources ajoutées à la récompense (déjà
	// comprises dans Reward.Items). Sert au rattrapage des quêtes réclamées
	// avant l'arrivée des caisses.
	CrateBonus []Grant `json:"-"`
}

// BuildingQuestRules : règle de génération des quêtes Bâtiments.
type BuildingQuestRules struct {
	MaxLevel              int     `json:"max_level"`
	EarlyMaxLevel         int     `json:"early_max_level"`
	TownHallEarlyMaxLevel int     `json:"townhall_early_max_level"`
	EarlyRefund           float64 `json:"early_refund"`
	LateRefund            float64 `json:"late_refund"`
	// SpeedupRate : part du chrono du niveau rendue en accélérateurs de construction.
	SpeedupRate float64  `json:"speedup_rate"`
	Order       []string `json:"order"`
}

type questFile struct {
	// CrateBonusRate : part de la récompense en ressources donnée EN PLUS sous
	// forme de caisses dans le Sac (0,5 = la moitié).
	CrateBonusRate float64            `json:"crate_bonus_rate"`
	BuildingQuests BuildingQuestRules `json:"building_quests"`
	Quests         []QuestDef         `json:"quests"`
}

var (
	questMu    sync.RWMutex
	questDefs  []QuestDef // ordre : Histoire, Bâtiments, Défis
	questByID  map[string]int
	questRules BuildingQuestRules
)

// buildingDisplayNames : noms affichés des bâtiments dont l'identifiant
// interne est resté en anglais.
var buildingDisplayNames = map[string]string{
	"Tavern":    "Taverne",
	"Infirmary": "Infirmerie",
}

// BuildingDisplayName renvoie le nom d'un bâtiment tel que le joueur le voit.
func BuildingDisplayName(t string) string {
	if n, ok := buildingDisplayNames[t]; ok {
		return n
	}
	return t
}

// LoadQuestConfig lit configs/quests.json. La configuration des bâtiments
// (LoadConfig) doit être chargée avant : les quêtes Bâtiments en dépendent.
func LoadQuestConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read quest config: %w", err)
	}
	return LoadQuestConfigData(data)
}

// LoadQuestConfigData : comme LoadQuestConfig, à partir du contenu du fichier.
func LoadQuestConfigData(data []byte) error {
	var f questFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("failed to parse quest config: %w", err)
	}
	defs, err := buildQuestDefs(f)
	if err != nil {
		return err
	}
	byID := make(map[string]int, len(defs))
	for i, d := range defs {
		byID[d.ID] = i
	}
	questMu.Lock()
	questDefs, questByID, questRules = defs, byID, f.BuildingQuests
	questMu.Unlock()
	logger.Info("Quest System: Config Loaded", "quests", len(defs))
	return nil
}

func buildQuestDefs(f questFile) ([]QuestDef, error) {
	var story, challenges []QuestDef
	for _, q := range f.Quests {
		switch q.Family {
		case QuestFamilyStory:
			story = append(story, q)
		case QuestFamilyChallenge:
			challenges = append(challenges, q)
		default:
			return nil, fmt.Errorf("quest %q: unknown family %q", q.ID, q.Family)
		}
	}
	buildings, err := generateBuildingQuests(f.BuildingQuests)
	if err != nil {
		return nil, err
	}
	defs := append(append(story, buildings...), challenges...)
	if f.CrateBonusRate > 0 {
		for i := range defs {
			addCrateBonus(&defs[i], f.CrateBonusRate)
		}
	}

	seen := map[string]bool{}
	for _, d := range defs {
		if d.ID == "" {
			return nil, fmt.Errorf("quest without id: %q", d.Title)
		}
		if seen[d.ID] {
			return nil, fmt.Errorf("duplicate quest id %q", d.ID)
		}
		seen[d.ID] = true
		o := d.Objective
		if !knownObjectiveTypes[o.Type] {
			return nil, fmt.Errorf("quest %q: unknown objective type %q", d.ID, o.Type)
		}
		if o.Type == "counter" && !knownQuestCounters[o.Counter] {
			return nil, fmt.Errorf("quest %q: unknown counter %q", d.ID, o.Counter)
		}
	}
	for _, d := range defs {
		if d.After != "" && !seen[d.After] {
			return nil, fmt.Errorf("quest %q: unknown 'after' quest %q", d.ID, d.After)
		}
	}
	return defs, nil
}

// generateBuildingQuests : une quête par niveau de chaque bâtiment.
// Récompense = un pourcentage du coût du niveau (arrondi à la dizaine).
func generateBuildingQuests(r BuildingQuestRules) ([]QuestDef, error) {
	var defs []QuestDef
	for _, btype := range r.Order {
		cfg, ok := GetBuildingConfig(btype)
		if !ok {
			return nil, fmt.Errorf("building quests: unknown building %q (buildings.json loaded?)", btype)
		}
		earlyMax := r.EarlyMaxLevel
		if btype == "Hôtel de Ville" {
			earlyMax = r.TownHallEarlyMaxLevel
		}
		maxLvl := r.MaxLevel
		if IsSingleLevel(btype) {
			maxLvl = 1 // la Taverne (comme la Forge) ne s'améliore pas
		}
		for lvl := 1; lvl <= maxLvl; lvl++ {
			rate, phase := r.EarlyRefund, 1
			if lvl > earlyMax {
				rate, phase = r.LateRefund, 2
			}
			cost := ComputeBuildingCost(cfg, lvl)
			rw := QuestReward{
				Wood:  roundTo10(cost[domain.Wood] * rate),
				Stone: roundTo10(cost[domain.Stone] * rate),
				Gold:  roundTo10(cost[domain.Gold] * rate),
				Rum:   roundTo10(cost[domain.Rum] * rate),
			}
			if r.SpeedupRate > 0 {
				rw.Items = SpeedupGrantsFor(ComputeBuildTime(btype, lvl, cfg).Seconds()*r.SpeedupRate, SpeedupScopeBuilding)
			}
			name := BuildingDisplayName(btype)
			title := fmt.Sprintf("%s niveau %d", name, lvl)
			desc := fmt.Sprintf("Monte le bâtiment %s au niveau %d.", name, lvl)
			if lvl == 1 {
				title = "Construire : " + name
				desc = fmt.Sprintf("Construis le bâtiment %s.", name)
			}
			defs = append(defs, QuestDef{
				ID:          buildingQuestID(btype, lvl),
				Family:      QuestFamilyBuilding,
				Phase:       phase,
				Title:       title,
				Description: desc,
				Objective:   QuestObjective{Type: "building_level", Building: btype, Level: lvl},
				Reward:      rw,
			})
		}
	}
	return defs, nil
}

// addCrateBonus ajoute à la récompense d'une quête des caisses valant
// rate × ses ressources (bois, pierre, or, rhum).
func addCrateBonus(d *QuestDef, rate float64) {
	r := d.Reward
	var bonus []Grant
	for _, x := range []struct {
		res string
		v   float64
	}{{"wood", r.Wood}, {"stone", r.Stone}, {"gold", r.Gold}, {"rum", r.Rum}} {
		bonus = append(bonus, ResourceCrateGrantsFor(x.res, x.v*rate)...)
	}
	if len(bonus) == 0 {
		return
	}
	d.CrateBonus = bonus
	d.Reward.Items = MergeGrants(append(append([]Grant(nil), d.Reward.Items...), bonus...))
}

func buildingQuestID(btype string, lvl int) string {
	return fmt.Sprintf("bld:%s:%d", btype, lvl)
}

func roundTo10(v float64) float64 { return math.Round(v/10) * 10 }

// QuestDefs renvoie toutes les quêtes (copie).
func QuestDefs() []QuestDef {
	questMu.RLock()
	defer questMu.RUnlock()
	return append([]QuestDef(nil), questDefs...)
}

// GetQuestDef renvoie une quête par son identifiant.
func GetQuestDef(id string) (QuestDef, bool) {
	questMu.RLock()
	defer questMu.RUnlock()
	i, ok := questByID[id]
	if !ok {
		return QuestDef{}, false
	}
	return questDefs[i], true
}

// =====================================================================
// État du joueur et évaluation
// =====================================================================

// QuestPlayerState : tout ce dont l'évaluation a besoin, déjà chargé.
type QuestPlayerState struct {
	Buildings []domain.Building
	Techs     []string
	Ships     []domain.Ship
	Fleets    []domain.Fleet
	Captains  []domain.Captain
	// MilitiaStock : matelots en réserve sur l'île.
	MilitiaStock map[domain.UnitType]int
	// PveWins : victoires PvE par palier.
	PveWins  map[int]int
	Counters map[string]float64
	InGuild  bool
	Claimed  map[string]bool

	// 07/12/2026
	// BagEquipment : pièces d'équipement du Sac (id -> quantité).
	BagEquipment map[string]int
	// BossAttacks : attaques du boss quotidien, tous jours confondus.
	BossAttacks int
	// BossBestPct : meilleur % de PV retirés sur un boss que le joueur a attaqué.
	BossBestPct float64
	Friends     int
}

// QuestStatus : une quête telle qu'envoyée au client.
type QuestStatus struct {
	ID          string      `json:"id"`
	Family      string      `json:"family"`
	Phase       int         `json:"phase"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Tutorial    string      `json:"tutorial,omitempty"`
	Progress    float64     `json:"progress"`
	Target      float64     `json:"target"`
	Done        bool        `json:"done"`
	Locked      bool        `json:"locked,omitempty"`
	Hint        string      `json:"hint,omitempty"`
	Reward      QuestReward `json:"reward"`
}

// QuestFamilySummary : avancement d'une famille (pour le journal).
type QuestFamilySummary struct {
	Claimed int `json:"claimed"`
	Total   int `json:"total"`
}

func (s *QuestPlayerState) levels() map[string]int {
	lv := map[string]int{}
	for _, b := range s.Buildings {
		if b.Level > lv[b.Type] {
			lv[b.Type] = b.Level // Level = dernier niveau terminé
		}
	}
	return lv
}

func (s *QuestPlayerState) townHall() int { return s.levels()["Hôtel de Ville"] }

// shipFinished : un navire terminé et encore à flot.
func shipFinished(sh domain.Ship) bool {
	return sh.State != "UnderConstruction" && sh.State != "Destroyed" && sh.State != "Sunk"
}

// QuestProgress renvoie l'avancement et l'objectif chiffré d'une quête.
func QuestProgress(d QuestDef, s *QuestPlayerState) (progress, target float64) {
	o := d.Objective
	count := float64(o.Count)
	if count <= 0 {
		count = 1
	}
	levels := s.levels()
	switch o.Type {
	case "building_level":
		return math.Min(float64(levels[o.Building]), float64(o.Level)), float64(o.Level)
	case "buildings_level":
		names := o.Buildings
		if len(names) == 1 && names[0] == "all" {
			questMu.RLock()
			all := questRules.Order
			questMu.RUnlock()
			// « Tous les bâtiments » : sans ceux qu'on ne peut pas améliorer
			// (Taverne, niveau max 1), comme le veut Kevin.
			names = nil
			for _, n := range all {
				if cfg, found := GetBuildingConfig(n); found && len(cfg.Levels) <= 1 {
					continue
				}
				names = append(names, n)
			}
		}
		ok := 0
		for _, n := range names {
			want := o.Level
			// Un bâtiment plafonné (Taverne : niveau 1) compte dès son niveau max.
			if cfg, found := GetBuildingConfig(n); found && len(cfg.Levels) > 0 && want > len(cfg.Levels) {
				want = len(cfg.Levels)
			}
			if levels[n] >= want {
				ok++
			}
		}
		return float64(ok), float64(len(names))
	case "buildings_built":
		n := 0
		for _, l := range levels {
			if l >= 1 {
				n++
			}
		}
		return math.Min(float64(n), count), count
	case "tech_count":
		return math.Min(float64(len(s.Techs)), count), count
	case "tech":
		for _, t := range s.Techs {
			if t == o.Tech {
				return 1, 1
			}
		}
		return 0, 1
	case "ships_owned":
		n := 0
		for _, sh := range s.Ships {
			if shipFinished(sh) && (o.ShipType == "" || sh.Type == o.ShipType) {
				n++
			}
		}
		return math.Min(float64(n), count), count
	case "fleet_size":
		best := 0
		for _, f := range s.Fleets {
			n := 0
			for _, sh := range f.Ships {
				if shipFinished(sh) {
					n++
				}
			}
			if n > best {
				best = n
			}
		}
		return math.Min(float64(best), count), count
	case "ship_crewed":
		hasCaptain := map[string]bool{}
		for _, c := range s.Captains {
			if c.AssignedShipID != nil {
				hasCaptain[c.AssignedShipID.String()] = true
			}
		}
		n := 0
		for _, sh := range s.Ships {
			crew := sh.MilitiaWarriors + sh.MilitiaArchers + sh.MilitiaGunners
			if crew > 0 && (sh.CaptainID != nil || hasCaptain[sh.ID.String()]) {
				n++
			}
		}
		return math.Min(float64(n), count), count
	case "militia_all_types":
		w, a, g := s.MilitiaStock[domain.Warrior], s.MilitiaStock[domain.Archer], s.MilitiaStock[domain.Gunner]
		for _, sh := range s.Ships {
			w += sh.MilitiaWarriors
			a += sh.MilitiaArchers
			g += sh.MilitiaGunners
		}
		n := 0
		for _, v := range []int{w, a, g} {
			if v > 0 {
				n++
			}
		}
		return float64(n), 3
	case "captains_owned":
		return math.Min(float64(len(s.Captains)), count), count
	case "captain_rarity":
		n := 0
		for _, c := range s.Captains {
			if rarityRank(string(c.Rarity)) >= rarityRank(o.Rarity) {
				n++
			}
		}
		return math.Min(float64(n), count), count
	case "captain_stars":
		best := 0
		for _, c := range s.Captains {
			if c.Stars > best {
				best = c.Stars
			}
		}
		return math.Min(float64(best), count), count
	case "pve_wins":
		n := 0
		for tier, wins := range s.PveWins {
			if tier >= o.Tier { // un tier plus haut compte aussi
				n += wins
			}
		}
		return math.Min(float64(n), count), count
	case "counter":
		return math.Min(math.Floor(s.Counters[o.Counter]), count), count
	case "guild":
		if s.InGuild {
			return 1, 1
		}
		return 0, 1
	case "equipped_count":
		n := 0
		for _, c := range s.Captains {
			n += equippedPieces(c)
		}
		return math.Min(float64(n), count), count
	case "captain_equipped_full":
		best := 0
		for _, c := range s.Captains {
			if n := equippedPieces(c); n > best {
				best = n
			}
		}
		return math.Min(float64(best), count), count
	case "equipment_rarity":
		want := EquipmentRarityRank(o.Rarity)
		has := func(id string) bool {
			d, ok := EquipmentOf(id)
			return ok && EquipmentRarityRank(d.Equipment.Rarity) >= want
		}
		for _, c := range s.Captains {
			for _, id := range c.Equipment {
				if has(id) {
					return 1, 1
				}
			}
		}
		for id, q := range s.BagEquipment {
			if q > 0 && has(id) {
				return 1, 1
			}
		}
		return 0, 1
	case "boss_attacks":
		return math.Min(float64(s.BossAttacks), count), count
	case "boss_pct":
		return math.Min(math.Floor(s.BossBestPct), float64(o.Level)), float64(o.Level)
	case "fleets_unlocked":
		return math.Min(float64(GetMaxFleets(s.Techs)), count), count
	case "friends":
		return math.Min(float64(s.Friends), count), count
	}
	return 0, 1
}

// equippedPieces : nombre de pièces portées par un capitaine.
func equippedPieces(c domain.Captain) int {
	n := 0
	for _, id := range c.Equipment {
		if id != "" {
			n++
		}
	}
	return n
}

func rarityRank(r string) int {
	// 1 = commun ... 7 = LR (montée de rareté, 10/12/2026)
	return RarityIndex(domain.CaptainRarity(r)) + 1
}

// QuestDone : l'objectif est-il atteint ?
func QuestDone(d QuestDef, s *QuestPlayerState) bool {
	p, t := QuestProgress(d, s)
	return p >= t
}

// QuestUnlocked : la quête est-elle proposée au joueur ? (Histoire : la
// première non réclamée ; Bâtiments : niveaux atteints et niveau suivant ;
// Défis : Hôtel de Ville et quête précédente.)
func QuestUnlocked(d QuestDef, s *QuestPlayerState) bool {
	if s.Claimed[d.ID] {
		return false
	}
	switch d.Family {
	case QuestFamilyStory:
		for _, q := range QuestDefs() {
			if q.Family == QuestFamilyStory && !s.Claimed[q.ID] {
				return q.ID == d.ID
			}
		}
		return false
	case QuestFamilyBuilding:
		lvl := s.levels()[d.Objective.Building]
		return d.Objective.Level <= lvl+1
	default:
		if d.MinTownHall > 0 && s.townHall() < d.MinTownHall {
			return false
		}
		if d.After != "" && !s.Claimed[d.After] {
			return false
		}
		return true
	}
}

// EvaluateQuests renvoie les quêtes proposées au joueur, avec leur avancement,
// et l'avancement de chaque famille.
func EvaluateQuests(s *QuestPlayerState) ([]QuestStatus, map[string]QuestFamilySummary) {
	defs := QuestDefs()
	summary := map[string]QuestFamilySummary{}
	var out []QuestStatus
	// Pour les indices « il te manque… » des quêtes Bâtiments verrouillées.
	hintPlayer := &domain.Player{UnlockedTechs: s.Techs, Islands: []domain.Island{{Buildings: s.Buildings}}}
	levels := s.levels()
	for _, d := range defs {
		fs := summary[d.Family]
		fs.Total++
		if s.Claimed[d.ID] {
			fs.Claimed++
		}
		summary[d.Family] = fs
		if !QuestUnlocked(d, s) {
			continue
		}
		p, t := QuestProgress(d, s)
		st := QuestStatus{
			ID: d.ID, Family: d.Family, Phase: d.Phase, Title: d.Title,
			Description: d.Description, Tutorial: d.Tutorial,
			Progress: p, Target: t, Done: p >= t, Reward: d.Reward,
		}
		if d.Family == QuestFamilyBuilding && !st.Done && d.Objective.Level == levels[d.Objective.Building]+1 {
			for _, r := range ListBuildingPrerequisites(hintPlayer, d.Objective.Building, d.Objective.Level) {
				if !r.Met {
					st.Locked = true
					st.Hint = r.Message
					break
				}
			}
		}
		out = append(out, st)
	}
	return out, summary
}

// ClaimableQuests renvoie, dans l'ordre, les quêtes terminées et pas encore
// réclamées.
func ClaimableQuests(s *QuestPlayerState) []QuestDef {
	var out []QuestDef
	for _, d := range QuestDefs() {
		if QuestUnlocked(d, s) && QuestDone(d, s) {
			out = append(out, d)
		}
	}
	return out
}

// =====================================================================
// Capacité de stockage (pour ne pas perdre une récompense)
// =====================================================================

// BaseStorageLimits : capacité d'une île sans Entrepôt (même valeurs que le
// moteur, voir engine.calculateResources).
var BaseStorageLimits = map[domain.ResourceType]float64{
	domain.Wood:  20000.0,
	domain.Stone: 20000.0,
	domain.Rum:   5000.0,
	domain.Gold:  25000.0,
}

// ComputeStorageLimits calcule la capacité de stockage d'une île comme le fait
// le moteur : capacité de base, relevée par les bâtiments terminés qui stockent
// (Entrepôt), bonus de recherche compris.
func ComputeStorageLimits(buildings []domain.Building, techs []string) map[domain.ResourceType]float64 {
	mods := ComputeTechModifiers(techs)
	limits := map[domain.ResourceType]float64{}
	for k, v := range BaseStorageLimits {
		limits[k] = v
	}
	for _, b := range buildings {
		if b.Level < 1 { // premier chantier (une amélioration garde son niveau)
			continue
		}
		stats, err := GetBuildingStats(b.Type, b.Level)
		if err != nil {
			continue
		}
		for res, amount := range stats.Storage {
			v := math.Round(amount * (1.0 + mods.StorageCapacityMultiplier[res]))
			if v > limits[res] {
				limits[res] = v
			}
		}
	}
	return limits
}
