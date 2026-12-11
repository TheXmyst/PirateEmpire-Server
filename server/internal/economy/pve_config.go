package economy

// Réglages du PvE (rééquilibrage risque / gain du 02/12/2026).
//
// Tous les chiffres sont dans configs/pve.json : composition de chaque
// palier, moral, butin, chance de ticket et pertes. Les valeurs ci-dessous
// servent de valeurs par défaut (tests, ou fichier absent) et sont les mêmes
// que celles du fichier livré.

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// PveTierConfig : un palier de cibles PvE.
type PveTierConfig struct {
	Label           string   `json:"label"`             // nom du palier (« Chasseurs »)
	Names           []string `json:"names"`             // noms affichés, tirés au hasard
	Ships           []string `json:"ships"`             // composition fixe
	Morale          int      `json:"morale"`            // moral de la flotte PNJ
	HullFactor      float64  `json:"hull_factor"`       // coque de départ (part de la santé de base ; > 1 = coque renforcée)
	CaptainLevelMin int      `json:"captain_level_min"` // niveau du capitaine PNJ
	CaptainLevelMax int      `json:"captain_level_max"`
	// Capitaine PNJ (07/12/2026) : rareté (commun, rare ou légendaire, jamais
	// UL) et pièces d'équipement portées (ids de items.json)
	CaptainRarity domain.CaptainRarity            `json:"captain_rarity"`
	CaptainGear   []string                        `json:"captain_gear,omitempty"`
	Loot          map[domain.ResourceType]float64 `json:"loot"` // butin en cas de victoire
	// LootItems (11/12/2026) : caisses de ressources données dans le Sac en
	// plus du butin. Dès le palier 4, le butin brut est réglé sur ~90 % de la
	// cale de la flotte conseillée ; le reste de la valeur passe en caisses,
	// pour ne plus perdre le surplus faute de place.
	LootItems    map[string]int `json:"loot_items,omitempty"`
	TicketChance float64        `json:"ticket_chance"` // chance d'un ticket de gacha
	// Cibles partagées par mer (06/12/2026)
	Share          float64 `json:"share"`           // part des cibles de la mer dans ce palier
	ZoneRadius     float64 `json:"zone_radius"`     // distance max au centre de la mer (0 = toute la mer)
	HighSea        bool    `json:"high_sea"`        // 11/12/2026 : apparaît en haute mer (anneau autour des îles)
	RespawnMinutes float64 `json:"respawn_minutes"` // délai avant qu'une cible coulée réapparaisse
	// Navire conseillé (07/12/2026) : sert à la règle « flotte trop forte »
	RecommendedShip string `json:"recommended_ship"`
}

// PveSeaConfig : flotte de cibles commune à tous les joueurs d'une mer.
type PveSeaConfig struct {
	TargetsPerIsland float64 `json:"targets_per_island"` // 0,5 = 1 cible pour 2 îles
	MinTargets       int     `json:"min_targets"`
	MaxTargets       int     `json:"max_targets"`
	HalfSize         float64 `json:"half_size"`        // demi-largeur de la zone jouable (mer = ±800)
	Spacing          float64 `json:"spacing"`          // écart minimum entre deux cibles
	IslandClearance  float64 `json:"island_clearance"` // écart minimum avec une île
	PatrolRadius     float64 `json:"patrol_radius"`    // une cible patrouille autour de son point
	// Haute mer (11/12/2026) : anneau carré autour des îles, entre
	// high_sea_inner et high_sea_outer du centre, pour les gros paliers et
	// les élites. gate_clearance : distance gardée libre autour du passage
	// vers l'océan primordial.
	HighSeaInner  float64 `json:"high_sea_inner"`
	HighSeaOuter  float64 `json:"high_sea_outer"`
	GateClearance float64 `json:"gate_clearance"`
}

// PveStrongFleetConfig : une flotte bien trop forte pour le palier ne touche
// qu'une part du butin (et de la chance de ticket).
type PveStrongFleetConfig struct {
	TierGap      int     `json:"tier_gap"`      // écart de rang navire - palier à partir duquel on réduit
	RewardFactor float64 `json:"reward_factor"` // part du butin gardée
}

// PveLossConfig : pertes du joueur après un combat PvE.
type PveLossConfig struct {
	DefeatSinkBase      float64 `json:"defeat_sink_base"`      // défaite serrée
	DefeatSinkIntensity float64 `json:"defeat_sink_intensity"` // + x part de l'ennemi encore debout
	SinkOnVictory       bool    `json:"sink_on_victory"`       // un navire à 0 PV coule-t-il en cas de victoire ?
}

// PveConfig : contenu de configs/pve.json.
type PveConfig struct {
	Tiers       []PveTierConfig      `json:"tiers"` // palier 1 = Tiers[0]
	Losses      PveLossConfig        `json:"losses"`
	Sea         PveSeaConfig         `json:"sea"`
	StrongFleet PveStrongFleetConfig `json:"strong_fleet"`
	Elites      []PveEliteConfig     `json:"elites,omitempty"` // ennemis d'élite (pve_elites.go)
}

func defaultPveConfig() PveConfig {
	return PveConfig{
		Tiers: []PveTierConfig{
			{
				Label: "Épaves", Names: []string{"Corsaires égarés", "Pirates solitaires", "Épaves errantes"},
				Ships: []string{"sloop"}, Morale: 40, HullFactor: 0.5, CaptainLevelMin: 1, CaptainLevelMax: 10, CaptainRarity: domain.RarityCommon,
				Loot:         map[domain.ResourceType]float64{domain.Gold: 1000, domain.Wood: 500},
				TicketChance: 0.05, Share: 0.30, ZoneRadius: 0, RespawnMinutes: 5, RecommendedShip: "sloop",
			},
			{
				Label: "Chasseurs", Names: []string{"Chasseurs de primes", "Corsaires aguerris", "Raiders expérimentés"},
				Ships: []string{"brigantine", "brigantine"}, Morale: 55, HullFactor: 1, CaptainLevelMin: 15, CaptainLevelMax: 25, CaptainRarity: domain.RarityCommon,
				Loot:         map[domain.ResourceType]float64{domain.Gold: 1500, domain.Wood: 1200, domain.Stone: 900, domain.Rum: 900},
				TicketChance: 0.20, Share: 0.22, ZoneRadius: 0, RespawnMinutes: 10, RecommendedShip: "brigantine",
			},
			{
				Label: "Flibustiers", Names: []string{"Escadre fantôme", "Frères de la côte", "Légion noire"},
				Ships: []string{"frigate", "frigate"}, Morale: 70, HullFactor: 1.1, CaptainLevelMin: 30, CaptainLevelMax: 40, CaptainRarity: domain.RarityCommon,
				Loot:         map[domain.ResourceType]float64{domain.Gold: 2250, domain.Wood: 1800, domain.Stone: 1350, domain.Rum: 1350},
				TicketChance: 0.30, Share: 0.15, ZoneRadius: 0, RespawnMinutes: 20, RecommendedShip: "frigate",
			},
			{
				Label: "Armada", Names: []string{"Armada redoutable", "Flotte du Kraken", "Escadre royale déchue"},
				Ships: []string{"galleon", "frigate", "frigate"}, Morale: 70, HullFactor: 1, CaptainLevelMin: 40, CaptainLevelMax: 50, CaptainRarity: domain.RarityRare,
				Loot:         map[domain.ResourceType]float64{domain.Gold: 2700, domain.Wood: 2700, domain.Stone: 1800, domain.Rum: 1800},
				LootItems:    map[string]int{"crate_gold_5k": 1, "crate_wood_5k": 1, "crate_stone_1k": 1},
				TicketChance: 0.40, Share: 0.10, ZoneRadius: 0, RespawnMinutes: 40, RecommendedShip: "galleon",
			},
			{
				Label: "Escadre de guerre", Names: []string{"Escadre du Corbeau", "Bannière sanglante", "Escadre des Abysses"},
				Ships: []string{"galleon", "galleon", "frigate"}, Morale: 75, HullFactor: 1.3, CaptainLevelMin: 50, CaptainLevelMax: 60, CaptainRarity: domain.RarityRare, CaptainGear: []string{"eq_common_weapon"},
				Loot:         map[domain.ResourceType]float64{domain.Gold: 3400, domain.Wood: 3400, domain.Stone: 2200, domain.Rum: 2200},
				LootItems:    map[string]int{"crate_gold_5k": 2, "crate_wood_5k": 1, "crate_stone_1k": 1},
				TicketChance: 0.45, Share: 0.08, ZoneRadius: 0, HighSea: true, RespawnMinutes: 60, RecommendedShip: "galleon",
			},
			{
				Label: "Flotte de ligne", Names: []string{"Ligne de fer", "Flotte de la Méduse", "Escadre du Léviathan"},
				Ships: []string{"galleon", "galleon", "galleon"}, Morale: 75, HullFactor: 1.1, CaptainLevelMin: 55, CaptainLevelMax: 65, CaptainRarity: domain.RarityRare, CaptainGear: []string{"eq_common_weapon"},
				Loot:         map[domain.ResourceType]float64{domain.Gold: 4000, domain.Wood: 4000, domain.Stone: 2750, domain.Rum: 2750},
				LootItems:    map[string]int{"crate_gold_5k": 2, "crate_wood_5k": 2, "crate_stone_1k": 2},
				TicketChance: 0.50, Share: 0.06, ZoneRadius: 0, HighSea: true, RespawnMinutes: 75, RecommendedShip: "galleon",
			},
			{
				Label: "Vaisseau amiral", Names: []string{"Amiral renégat", "Pavillon noir royal", "Flotte du Trident"},
				Ships: []string{"manowar", "galleon", "galleon"}, Morale: 80, HullFactor: 1.6, CaptainLevelMin: 60, CaptainLevelMax: 70, CaptainRarity: domain.RarityLegendary, CaptainGear: []string{"eq_common_weapon"},
				Loot:         map[domain.ResourceType]float64{domain.Gold: 4900, domain.Wood: 4900, domain.Stone: 3200, domain.Rum: 3200},
				LootItems:    map[string]int{"crate_gold_25k": 1, "crate_wood_5k": 1, "crate_stone_1k": 2},
				TicketChance: 0.60, Share: 0.04, ZoneRadius: 0, HighSea: true, RespawnMinutes: 90, RecommendedShip: "manowar",
			},
			{
				Label: "Flotte impériale", Names: []string{"Flotte impériale déchue", "Garde de l'Empereur", "Couronne des mers"},
				Ships: []string{"manowar", "manowar", "galleon"}, Morale: 85, HullFactor: 1.4, CaptainLevelMin: 65, CaptainLevelMax: 75, CaptainRarity: domain.RarityLegendary, CaptainGear: []string{"eq_common_weapon", "eq_common_necklace"},
				Loot:         map[domain.ResourceType]float64{domain.Gold: 5700, domain.Wood: 5700, domain.Stone: 3750, domain.Rum: 3750},
				LootItems:    map[string]int{"crate_gold_25k": 1, "crate_wood_5k": 2, "crate_stone_5k": 1},
				TicketChance: 0.75, Share: 0.03, ZoneRadius: 0, HighSea: true, RespawnMinutes: 120, RecommendedShip: "manowar",
			},
			{
				Label: "Armada légendaire", Names: []string{"Armada des Damnés", "Armada du Kraken ancien", "Armada éternelle"},
				Ships: []string{"manowar", "manowar", "manowar"}, Morale: 90, HullFactor: 1.4, CaptainLevelMin: 70, CaptainLevelMax: 80, CaptainRarity: domain.RarityLegendary, CaptainGear: []string{"eq_common_weapon", "eq_common_necklace"},
				Loot:         map[domain.ResourceType]float64{domain.Gold: 6500, domain.Wood: 6500, domain.Stone: 4300, domain.Rum: 4300},
				LootItems:    map[string]int{"crate_gold_25k": 1, "crate_gold_5k": 1, "crate_wood_25k": 1, "crate_stone_5k": 1},
				TicketChance: 1.00, Share: 0.02, ZoneRadius: 0, HighSea: true, RespawnMinutes: 180, RecommendedShip: "manowar",
			},
		},
		Losses: PveLossConfig{DefeatSinkBase: 0.10, DefeatSinkIntensity: 0.40, SinkOnVictory: false},
		Sea: PveSeaConfig{TargetsPerIsland: 0.6, MinTargets: 20, MaxTargets: 36, HalfSize: 760,
			Spacing: 200, IslandClearance: 120, PatrolRadius: 120,
			HighSeaInner: 900, HighSeaOuter: 1350, GateClearance: 200},
		StrongFleet: PveStrongFleetConfig{TierGap: 2, RewardFactor: 0.25},
		Elites:      defaultPveElites(),
	}
}

var (
	pveConfigMu sync.RWMutex
	pveConfig   = defaultPveConfig()
)

// LoadPveConfig lit configs/pve.json.
func LoadPveConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read pve config: %w", err)
	}
	return LoadPveConfigData(data)
}

// LoadPveConfigData : comme LoadPveConfig, à partir du contenu.
func LoadPveConfigData(data []byte) error {
	var c PveConfig
	if err := json.Unmarshal(data, &c); err != nil {
		return fmt.Errorf("failed to parse pve config: %w", err)
	}
	if err := validatePveConfig(&c); err != nil {
		return err
	}
	pveConfigMu.Lock()
	pveConfig = c
	pveConfigMu.Unlock()
	return nil
}

func validatePveConfig(c *PveConfig) error {
	if len(c.Tiers) == 0 {
		return fmt.Errorf("pve config: aucun palier")
	}
	for i, t := range c.Tiers {
		n := i + 1
		if len(t.Ships) == 0 {
			return fmt.Errorf("pve config: palier %d sans navire", n)
		}
		for _, s := range t.Ships {
			if _, err := GetShipStats(s); err != nil {
				return fmt.Errorf("pve config: palier %d, navire inconnu %q", n, s)
			}
		}
		if shipRankOK(t.RecommendedShip) == 0 {
			return fmt.Errorf("pve config: palier %d, recommended_ship inconnu %q", n, t.RecommendedShip)
		}
		if len(t.Names) == 0 {
			return fmt.Errorf("pve config: palier %d sans nom", n)
		}
		// Au-dessus de 1 : coque renforcée (réglage du combat du 11/12/2026).
		if t.HullFactor <= 0 || t.HullFactor > 3 {
			return fmt.Errorf("pve config: palier %d, hull_factor hors de ]0, 3]", n)
		}
		if t.CaptainLevelMin < 1 || t.CaptainLevelMax < t.CaptainLevelMin {
			return fmt.Errorf("pve config: palier %d, niveaux de capitaine invalides", n)
		}
		if err := ValidateNpcCaptain(t.CaptainRarity, t.CaptainGear); err != nil {
			return fmt.Errorf("pve config: palier %d, %v", n, err)
		}
		if t.Share < 0 || t.ZoneRadius < 0 || t.RespawnMinutes <= 0 {
			return fmt.Errorf("pve config: palier %d, share/zone_radius >= 0 et respawn_minutes > 0", n)
		}
		if t.TicketChance < 0 || t.TicketChance > 1 {
			return fmt.Errorf("pve config: palier %d, ticket_chance hors de [0, 1]", n)
		}
		for res, v := range t.Loot {
			if res == domain.CaptainTicket || v < 0 {
				return fmt.Errorf("pve config: palier %d, butin %q invalide", n, res)
			}
		}
		for id, q := range t.LootItems {
			if q < 0 {
				return fmt.Errorf("pve config: palier %d, loot_items %q négatif", n, id)
			}
			if len(ItemDefs()) > 0 {
				if _, ok := GetItemDef(id); !ok {
					return fmt.Errorf("pve config: palier %d, loot_items %q inconnu", n, id)
				}
			}
		}
	}
	sc := c.Sea
	if sc.MinTargets < len(c.Tiers) || sc.MaxTargets < sc.MinTargets || sc.TargetsPerIsland < 0 ||
		sc.HalfSize <= 0 || sc.Spacing < 0 || sc.IslandClearance < 0 || sc.PatrolRadius < 0 {
		return fmt.Errorf("pve config: section sea invalide")
	}
	if sc.HighSeaInner < 0 || sc.GateClearance < 0 || (sc.HighSeaOuter > 0 && sc.HighSeaOuter <= sc.HighSeaInner) {
		return fmt.Errorf("pve config: haute mer invalide (high_sea_outer > high_sea_inner >= 0)")
	}
	if c.StrongFleet.TierGap < 1 || c.StrongFleet.RewardFactor < 0 || c.StrongFleet.RewardFactor > 1 {
		return fmt.Errorf("pve config: strong_fleet invalide (tier_gap >= 1, reward_factor entre 0 et 1)")
	}
	if err := validatePveElites(c); err != nil {
		return err
	}
	l := c.Losses
	if l.DefeatSinkBase < 0 || l.DefeatSinkIntensity < 0 || l.DefeatSinkBase+l.DefeatSinkIntensity > 1 {
		return fmt.Errorf("pve config: pertes en défaite hors de [0, 1]")
	}
	return nil
}

// GetPveConfig : copie des réglages PvE en cours.
func GetPveConfig() PveConfig {
	pveConfigMu.RLock()
	defer pveConfigMu.RUnlock()
	return pveConfig
}

// PveTierCount : nombre de paliers.
func PveTierCount() int {
	return len(GetPveConfig().Tiers)
}

// GetPveTier : réglages d'un palier (le palier 1 si hors bornes).
func GetPveTier(tier int) PveTierConfig {
	c := GetPveConfig()
	if tier < 1 || tier > len(c.Tiers) {
		tier = 1
	}
	return c.Tiers[tier-1]
}

// PveLoot : butin d'une victoire contre un palier (copie modifiable, sans
// ticket : le tirage du ticket est fait par l'appelant).
func PveLoot(tier int) map[domain.ResourceType]float64 {
	out := map[domain.ResourceType]float64{}
	for res, v := range GetPveTier(tier).Loot {
		if v > 0 {
			out[res] = v
		}
	}
	return out
}

// PveLootItems : caisses gagnées contre un palier. factor = règle « flotte
// trop forte » : chaque caisse est gardée avec cette probabilité.
func PveLootItems(tier int, factor float64, rng *rand.Rand) map[string]int {
	out := map[string]int{}
	for id, q := range GetPveTier(tier).LootItems {
		n := q
		if factor < 1 {
			n = 0
			for i := 0; i < q; i++ {
				if rng == nil || rng.Float64() < factor {
					n++
				}
			}
		}
		if n > 0 {
			out[id] = n
		}
	}
	return out
}

// PveLootItemsValue : valeur en ressources des caisses d'un palier.
func PveLootItemsValue(items map[string]int) float64 {
	v := 0.0
	for id, q := range items {
		if d, ok := GetItemDef(id); ok && d.Resource != nil {
			v += d.Resource.Amount * float64(q)
		}
	}
	return v
}

// PveLossRules : règles de pertes du PvE.
func PveLossRules() LossRules {
	l := GetPveConfig().Losses
	return LossRules{SinkBase: l.DefeatSinkBase, SinkIntensity: l.DefeatSinkIntensity, SinkOnVictory: l.SinkOnVictory}
}

// shipRank : rang d'un type de navire (sloop 1 ... vaisseau de guerre 5).
func shipRank(shipType string) int {
	if r := shipRankOK(shipType); r > 0 {
		return r
	}
	return 1
}

// shipRankOK : comme shipRank, mais 0 pour un type inconnu.
func shipRankOK(shipType string) int {
	switch shipType {
	case "sloop":
		return 1
	case "brigantine":
		return 2
	case "frigate":
		return 3
	case "galleon":
		return 4
	case "manowar":
		return 5
	}
	return 0
}

// PveRewardFactor : part du butin (et de la chance de ticket) d'une victoire.
// Une flotte dont le plus gros navire dépasse le navire conseillé du palier
// de tier_gap rangs ou plus (ex. une frégate sur le palier 1, conseillé :
// sloop) ne touche que reward_factor : les gros joueurs laissent les petites
// cibles aux débutants.
func PveRewardFactor(f *domain.Fleet, tier int) float64 {
	best := 0
	for _, s := range f.Ships {
		if r := shipRank(s.Type); r > best {
			best = r
		}
	}
	sf := GetPveConfig().StrongFleet
	if best-shipRank(GetPveTier(tier).RecommendedShip) >= sf.TierGap {
		return sf.RewardFactor
	}
	return 1
}

// ScaleLoot : multiplie les ressources d'un butin (arrondi vers le bas, les
// tickets ne sont pas touchés).
func ScaleLoot(loot map[domain.ResourceType]float64, f float64) {
	if f == 1 {
		return
	}
	for res, v := range loot {
		if res == domain.CaptainTicket {
			continue
		}
		loot[res] = math.Floor(v * f)
	}
}
