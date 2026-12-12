package economy

// =============================================================================
//  MONTÉE DE RARETÉ DES CAPITAINES  (captain_ascension.go, 10/12/2026)
// =============================================================================
//
// Sept raretés, de la plus courante à la plus rare (RarityLadder). La Taverne
// ne donne que commun, rare, légendaire et UL ; peu commun, épique et LR ne
// s'obtiennent qu'en faisant monter un capitaine.
//
// Règles (choix de Kevin) :
//   - on monte d'une rareté à la fois, avec un capitaine « au maximum » :
//     5 étoiles jaunes s'il est encore dans sa rareté d'origine, sinon
//     10 demi-étoiles de couleur (AscStars) dans sa rareté actuelle ;
//   - tout capitaine peut monter ; le capitaine de la semaine est mis en
//     avant (le même pour tous les
//     joueurs, tiré chaque lundi à 0 h, heure de Paris, sans répétition sur
//     un cycle de 40 semaines) ;
//   - les étoiles jaunes restent ; après une montée, chaque amélioration
//     ajoute une demi-étoile de la couleur de la nouvelle rareté, qui
//     remplace peu à peu les jaunes ; les stats ne repartent jamais à zéro ;
//   - le talent gagne talent_pct_per_step par rareté gagnée, plus
//     talent_pct_per_half_star par demi-étoile de couleur (12/12/2026) ;
//   - un capitaine monté débloque un 2e talent, « Éveil », qui suit la
//     famille de son talent et grandit à chaque rareté gagnée
//     (awakening_per_step, voir AwakeningEffects).
//
// Réglages : configs/captain_ascension.json. Voir docs/montee-rarete.md.
// =============================================================================

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
	"github.com/google/uuid"
)

// RarityLadder : les 7 raretés, de la plus courante à la plus rare.
var RarityLadder = []domain.CaptainRarity{
	domain.RarityCommon, domain.RarityUncommon, domain.RarityRare, domain.RarityEpic,
	domain.RarityLegendary, domain.RarityUltra, domain.RarityLR,
}

// MaxAscStars : demi-étoiles de couleur pour remplir une rareté (5 étoiles).
const MaxAscStars = 10

func init() {
	domain.NativeRarityOf = func(templateID string) domain.CaptainRarity {
		if t, ok := GetCaptainTemplateByID(templateID); ok {
			return t.Rarity
		}
		return ""
	}
}

// RarityIndex : place de r dans RarityLadder (0 = commun), -1 si inconnue.
func RarityIndex(r domain.CaptainRarity) int {
	for i, x := range RarityLadder {
		if x == r {
			return i
		}
	}
	return -1
}

// NextRarity : la rareté au-dessus de r (false pour LR ou une rareté inconnue).
func NextRarity(r domain.CaptainRarity) (domain.CaptainRarity, bool) {
	i := RarityIndex(r)
	if i < 0 || i+1 >= len(RarityLadder) {
		return "", false
	}
	return RarityLadder[i+1], true
}

// NativeRarity : rareté d'origine du capitaine (celle de son modèle à la
// Taverne), ou sa rareté actuelle si le modèle est inconnu.
func NativeRarity(c *domain.Captain) domain.CaptainRarity {
	if c == nil {
		return ""
	}
	if t, ok := GetCaptainTemplateByID(c.TemplateID); ok {
		return t.Rarity
	}
	return c.Rarity
}

// AscensionSteps : nombre de raretés gagnées au-dessus de la rareté d'origine.
func AscensionSteps(c *domain.Captain) int {
	if c == nil {
		return 0
	}
	n := RarityIndex(c.Rarity) - RarityIndex(NativeRarity(c))
	if n < 0 || RarityIndex(c.Rarity) < 0 {
		return 0
	}
	return n
}

// IsAscended : le capitaine est monté au-dessus de sa rareté d'origine.
func IsAscended(c *domain.Captain) bool { return AscensionSteps(c) > 0 }

// ClampedAscStars : demi-étoiles de couleur comptées (0 si pas monté).
func ClampedAscStars(c *domain.Captain) int {
	if c == nil || !IsAscended(c) || c.AscStars <= 0 {
		return 0
	}
	if c.AscStars > MaxAscStars {
		return MaxAscStars
	}
	return c.AscStars
}

// CaptainStarsFull : le capitaine a toutes ses étoiles (jaunes dans sa
// rareté d'origine, de couleur après une montée).
func CaptainStarsFull(c *domain.Captain) bool {
	if c == nil {
		return false
	}
	if IsAscended(c) {
		return c.AscStars >= MaxAscStars
	}
	return c.Stars >= GetMaxStars(c.Rarity)
}

// -----------------------------------------------------------------------------
// Réglages
// -----------------------------------------------------------------------------

// AscensionCost : prix d'une montée vers une rareté.
type AscensionCost struct {
	Shards int     `json:"shards"` // fragments de ce capitaine
	Tears  int     `json:"tears"`  // Larmes de Kraken
	Hearts int     `json:"hearts"` // Cœurs de Léviathan
	Gold   float64 `json:"gold"`
}

// AscensionConfig : configs/captain_ascension.json.
type AscensionConfig struct {
	TalentPctPerStep   float64                  `json:"talent_pct_per_step"`
	TalentPctPerHalf   float64                  `json:"talent_pct_per_half_star"`
	AwakeningPerStep   map[string]float64       `json:"awakening_per_step"` // clé = famille du talent
	HalfStarStatPct    float64                  `json:"half_star_stat_pct"`
	HalfStarNavalShare float64                  `json:"half_star_naval_share"`
	HalfStarBase       map[string]int           `json:"half_star_base"`
	Steps              map[string]AscensionCost `json:"steps"` // clé = rareté visée
	TearsItem          string                   `json:"tears_item"`
	HeartItem          string                   `json:"heart_item"`
	Weekly             struct {
		Epoch string `json:"epoch"` // un lundi, AAAA-MM-JJ (semaine 0)
		Seed  int64  `json:"seed"`
	} `json:"weekly"`
}

var (
	ascensionMu  sync.RWMutex
	ascensionCfg = defaultAscensionConfig()
)

func defaultAscensionConfig() AscensionConfig {
	c := AscensionConfig{
		TalentPctPerStep:   0.15,
		TalentPctPerHalf:   0.015,
		AwakeningPerStep:   map[string]float64{"combat": 0.01, "defense": 0.01, "navigation": 0.01, "economy": 0.02, "morale": 3},
		HalfStarStatPct:    0.01,
		HalfStarNavalShare: 0.05,
		HalfStarBase:       map[string]int{"uncommon": 15, "rare": 20, "epic": 30, "legendary": 40, "ultra": 60, "lr": 90},
		Steps: map[string]AscensionCost{
			"uncommon":  {Shards: 80, Tears: 30, Gold: 20000},
			"rare":      {Shards: 120, Tears: 60, Gold: 50000},
			"epic":      {Shards: 180, Tears: 100, Gold: 100000},
			"legendary": {Shards: 260, Tears: 160, Gold: 200000},
			"ultra":     {Shards: 380, Tears: 250, Hearts: 1, Gold: 400000},
			"lr":        {Shards: 550, Tears: 400, Hearts: 3, Gold: 800000},
		},
		TearsItem: "mat_kraken_tear",
		HeartItem: "mat_leviathan_heart",
	}
	c.Weekly.Epoch, c.Weekly.Seed = "2026-12-07", 20261207
	return c
}

// LoadAscensionConfig lit configs/captain_ascension.json.
func LoadAscensionConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read ascension config: %w", err)
	}
	return LoadAscensionConfigData(data)
}

// LoadAscensionConfigData : comme LoadAscensionConfig, à partir du contenu.
// Les objets (Larmes, Cœurs) doivent déjà être chargés (items.json).
func LoadAscensionConfigData(data []byte) error {
	var cfg AscensionConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse ascension config: %w", err)
	}
	for _, r := range RarityLadder[1:] {
		st, ok := cfg.Steps[string(r)]
		if !ok {
			return fmt.Errorf("ascension: no step cost for rarity %q", r)
		}
		if st.Shards < 0 || st.Tears < 0 || st.Hearts < 0 || st.Gold < 0 {
			return fmt.Errorf("ascension: negative cost for rarity %q", r)
		}
		if cfg.HalfStarBase[string(r)] <= 0 {
			return fmt.Errorf("ascension: no half_star_base for rarity %q", r)
		}
	}
	if cfg.TalentPctPerStep < 0 || cfg.TalentPctPerHalf < 0 || cfg.HalfStarStatPct < 0 || cfg.HalfStarNavalShare < 0 {
		return fmt.Errorf("ascension: negative bonus")
	}
	// Même règle pour le talent : 10 demi-étoiles ne dépassent pas une rareté.
	if cfg.TalentPctPerHalf*MaxAscStars > cfg.TalentPctPerStep+1e-9 {
		return fmt.Errorf("ascension: talent_pct_per_half_star too high (talent would drop when ascending)")
	}
	for _, f := range TalentFamilies {
		if v, ok := cfg.AwakeningPerStep[f]; !ok || v < 0 {
			return fmt.Errorf("ascension: awakening_per_step needs a value >= 0 for %q", f)
		}
	}
	for f := range cfg.AwakeningPerStep {
		if !knownFamily(f) {
			return fmt.Errorf("ascension: unknown talent family %q in awakening_per_step", f)
		}
	}
	// Les demi-étoiles repartent à 0 à chaque montée : leur bonus doit rester
	// plus petit que l'écart entre deux raretés, sinon monter ferait baisser
	// les stats (vérifié par TestAscensionNeverLowersStats).
	if cfg.HalfStarStatPct*MaxAscStars > 0.12 || cfg.HalfStarNavalShare*MaxAscStars > 0.5 {
		return fmt.Errorf("ascension: half-star bonus too high (stats would drop when ascending)")
	}
	for _, id := range []string{cfg.TearsItem, cfg.HeartItem} {
		if _, ok := GetItemDef(id); !ok {
			return fmt.Errorf("ascension: unknown item %q (items.json)", id)
		}
	}
	ep, err := time.Parse("2006-01-02", cfg.Weekly.Epoch)
	if err != nil || ep.Weekday() != time.Monday {
		return fmt.Errorf("ascension: weekly.epoch must be a Monday (AAAA-MM-JJ), got %q", cfg.Weekly.Epoch)
	}
	ascensionMu.Lock()
	ascensionCfg = cfg
	ascensionMu.Unlock()
	logger.Info("Ascension: Config Loaded", "epoch", cfg.Weekly.Epoch)
	return nil
}

// GetAscensionConfig : copie des réglages.
func GetAscensionConfig() AscensionConfig {
	ascensionMu.RLock()
	defer ascensionMu.RUnlock()
	return ascensionCfg
}

// AscensionCostTo : prix pour monter vers la rareté to.
func AscensionCostTo(to domain.CaptainRarity) (AscensionCost, bool) {
	ascensionMu.RLock()
	defer ascensionMu.RUnlock()
	c, ok := ascensionCfg.Steps[string(to)]
	return c, ok
}

// HalfStarCost : fragments pour la prochaine demi-étoile de couleur d'un
// capitaine monté (ascStars déjà gagnées). Même courbe que les étoiles
// jaunes : la demi-étoile n de l'étoile k coûte base x k / 2 (arrondi au-dessus).
func HalfStarCost(r domain.CaptainRarity, ascStars int) (int, error) {
	if ascStars >= MaxAscStars {
		return 0, fmt.Errorf("captain already at max half-stars (%d)", MaxAscStars)
	}
	if ascStars < 0 {
		return 0, fmt.Errorf("invalid half-star count: %d", ascStars)
	}
	ascensionMu.RLock()
	base := ascensionCfg.HalfStarBase[string(r)]
	ascensionMu.RUnlock()
	if base <= 0 {
		return 0, fmt.Errorf("no half-star cost for rarity %s", r)
	}
	star := ascStars/2 + 1 // étoile en cours de remplissage (1..5)
	return int(math.Ceil(float64(base*star) / 2)), nil
}

// TalentMultiplier : force du talent selon les raretés gagnées.
func TalentMultiplier(c *domain.Captain) float64 {
	steps := AscensionSteps(c)
	if steps == 0 {
		return 1
	}
	ascensionMu.RLock()
	pct, half := ascensionCfg.TalentPctPerStep, ascensionCfg.TalentPctPerHalf
	ascensionMu.RUnlock()
	return 1 + pct*float64(steps) + half*float64(ClampedAscStars(c))
}

// scaleTalent multiplie les effets du talent (pas les seuils, pas les
// effets « tout ou rien »).
func scaleTalent(e *CaptainEffects, m float64) {
	if m == 1 {
		return
	}
	for _, f := range []*float64{
		&e.SpeedPct, &e.FavorableWindSpeedPct, &e.UnfavorableWindReduction, &e.PursuitSpeedPct,
		&e.LowMoraleSpeedPct, &e.RumReductionPct, &e.CargoPct, &e.HarvestPct, &e.LootPct,
		&e.TicketChance, &e.FleetDamagePct, &e.FlagshipDamagePct, &e.DamageTakenReduction,
		&e.VsNpcDamagePct, &e.RPSAdvantageBonus, &e.CrewSavePct, &e.HPPct, &e.MoraleBonusAmplify,
		&e.EnemyMoraleBonusReduction, &e.SeaDecayReduction, &e.LowMoraleDecayReduction, &e.PortRecoveryPct,
	} {
		*f = math.Round(*f*m*1000) / 1000
	}
	for k, v := range e.CrewTypeDamagePct {
		e.CrewTypeDamagePct[k] = math.Round(v*m*1000) / 1000
	}
	for _, n := range []*int{&e.MoraleFloor, &e.EnemyMoraleDamage, &e.DepartureMorale, &e.VictoryMorale} {
		*n = int(math.Round(float64(*n) * m))
	}
}

// -----------------------------------------------------------------------------
// Éveil : 2e talent des capitaines montés (12/12/2026)
// -----------------------------------------------------------------------------

// TalentFamilies : familles de talents (une par capitaine, selon son SkillID).
var TalentFamilies = []string{"combat", "defense", "navigation", "economy", "morale"}

func knownFamily(f string) bool {
	for _, x := range TalentFamilies {
		if x == f {
			return true
		}
	}
	return false
}

// skillFamily : famille de chacun des 40 talents.
var skillFamily = map[string]string{
	// Combat : dégâts.
	"warrior_damage_bonus": "combat", "archer_damage_bonus": "combat", "gunner_damage_bonus": "combat",
	"flagship_damage_bonus": "combat", "npc_damage_bonus": "combat", "fleet_damage_bonus": "combat",
	"rps_mastery": "combat", "ul_scarlet_widow": "combat",
	// Défense : dégâts subis, matelots sauvés.
	"small_damage_reduction": "defense", "crew_loss_reduction": "defense", "major_crew_loss_reduction": "defense",
	"fleet_damage_reduction": "defense", "ul_ghost_admiral": "defense",
	// Navigation : vent, vitesse, rhum.
	"wind_favorable_speed_bonus": "navigation", "wind_unfavorable_penalty_reduction": "navigation",
	"interception_chance_bonus": "navigation", "low_morale_speed_bonus": "navigation",
	"fleet_speed_bonus": "navigation", "wind_never_unfavorable": "navigation", "mist_shadow": "navigation",
	"ul_storm_king": "navigation", "rum_consumption_reduction": "navigation",
	// Économie : cargaison, récolte, butin.
	"harvest_bonus": "economy", "cargo_bonus": "economy", "small_loot_bonus": "economy",
	"loot_bonus": "economy", "golden_baron": "economy", "ul_abyss_merchant": "economy",
	// Moral.
	"nav_morale_decay_reduction": "morale", "morale_floor": "morale", "port_morale_recovery_bonus": "morale",
	"low_morale_decay_slowdown": "morale", "departure_morale_bonus": "morale",
	"opening_enemy_morale_damage": "morale", "enemy_morale_decay_multiplier": "morale",
	"panic_immunity_threshold": "morale", "rum_and_spirit": "morale", "victory_morale_bonus": "morale",
	"terror_engagement": "morale", "absolute_morale_floor": "morale",
}

// TalentFamily : famille du talent d'un capitaine ("" si talent inconnu).
func TalentFamily(skillID string) string { return skillFamily[skillID] }

// AwakeningEffects : effets du talent « Éveil » (vide si pas monté).
//   - combat : dégâts de la flotte ; défense : dégâts subis en moins ;
//   - navigation : vitesse ; économie : butin et récolte ;
//   - moral : moral plancher au combat (points).
func AwakeningEffects(c *domain.Captain) CaptainEffects {
	e := CaptainEffects{CrewTypeDamagePct: map[string]float64{}}
	steps := AscensionSteps(c)
	if steps == 0 {
		return e
	}
	ascensionMu.RLock()
	v := ascensionCfg.AwakeningPerStep[TalentFamily(c.SkillID)] * float64(steps)
	ascensionMu.RUnlock()
	v = math.Round(v*1000) / 1000
	switch TalentFamily(c.SkillID) {
	case "combat":
		e.FleetDamagePct = v
	case "defense":
		e.DamageTakenReduction = v
	case "navigation":
		e.SpeedPct = v
	case "economy":
		e.LootPct, e.HarvestPct = v, v
	case "morale":
		e.MoraleFloor = int(math.Round(v))
	}
	return e
}

// -----------------------------------------------------------------------------
// Capitaine de la semaine
// -----------------------------------------------------------------------------

// AscensionWeek : la semaine (lundi 0 h -> lundi suivant, heure de Paris) qui
// contient now, et son numéro depuis weekly.epoch (0 avant l'epoch).
func AscensionWeek(now time.Time) (index int, start, end time.Time) {
	lt := InParis(now)
	loc := lt.Location()
	back := (int(lt.Weekday()) + 6) % 7 // jours depuis lundi
	start = time.Date(lt.Year(), lt.Month(), lt.Day()-back, 0, 0, 0, 0, loc)
	end = time.Date(start.Year(), start.Month(), start.Day()+7, 0, 0, 0, 0, loc)
	cfg := GetAscensionConfig()
	ep, err := time.Parse("2006-01-02", cfg.Weekly.Epoch)
	if err != nil {
		return 0, start, end
	}
	// Différence de dates calendaires (pas d'heures : pas de souci d'heure d'été).
	sd := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	days := int(sd.Sub(ep).Hours() / 24)
	if days < 0 {
		return 0, start, end
	}
	return days / 7, start, end
}

// AllCaptainTemplatesSorted : les modèles de capitaines, triés par identifiant.
func AllCaptainTemplatesSorted() []CaptainTemplate { return ascensionPool() }

// ascensionPool : les modèles de capitaines, triés par identifiant.
func ascensionPool() []CaptainTemplate {
	var out []CaptainTemplate
	for _, r := range AllRarities {
		out = append(out, GetTemplatesByRarity(r)...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TemplateID < out[j].TemplateID })
	return out
}

// cycleOrder : ordre des capitaines pour un cycle (une fois chacun). Le
// premier d'un cycle n'est jamais le dernier du cycle précédent.
func cycleOrder(seed int64, cycle, n int) []int {
	perm := rand.New(rand.NewSource(seed + int64(cycle)*7919)).Perm(n)
	if cycle > 0 && n > 2 {
		prev := rand.New(rand.NewSource(seed + int64(cycle-1)*7919)).Perm(n)
		if perm[0] == prev[n-1] {
			perm[0], perm[1] = perm[1], perm[0]
		}
	}
	return perm
}

// WeekCaptainByIndex : capitaine de la semaine numéro week.
func WeekCaptainByIndex(week int) (CaptainTemplate, bool) {
	pool := ascensionPool()
	if len(pool) == 0 || week < 0 {
		return CaptainTemplate{}, false
	}
	order := cycleOrder(GetAscensionConfig().Weekly.Seed, week/len(pool), len(pool))
	return pool[order[week%len(pool)]], true
}

// Capitaine de la semaine forcé par le menu dev, pour un joueur seulement
// (en mémoire : oublié au redémarrage du serveur).
var (
	devWeekMu       sync.Mutex
	devWeekOverride = map[uuid.UUID]string{}
)

// SetDevWeekCaptain force (ou efface avec "") le capitaine de la semaine d'un joueur.
func SetDevWeekCaptain(playerID uuid.UUID, templateID string) {
	devWeekMu.Lock()
	defer devWeekMu.Unlock()
	if templateID == "" {
		delete(devWeekOverride, playerID)
		return
	}
	devWeekOverride[playerID] = templateID
}

// DevWeekCaptain : capitaine forcé pour ce joueur ("" si aucun).
func DevWeekCaptain(playerID uuid.UUID) string {
	devWeekMu.Lock()
	defer devWeekMu.Unlock()
	return devWeekOverride[playerID]
}

// WeekCaptainFor : capitaine de la semaine pour ce joueur à l'instant now
// (celui de tout le monde, sauf triche dev) et si c'est une triche.
func WeekCaptainFor(playerID uuid.UUID, now time.Time) (CaptainTemplate, bool) {
	if id := DevWeekCaptain(playerID); id != "" {
		if t, ok := GetCaptainTemplateByID(id); ok {
			return t, true
		}
	}
	w, _, _ := AscensionWeek(now)
	t, _ := WeekCaptainByIndex(w)
	return t, false
}
