package economy

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
)

// =====================================================================
// Objets du Sac (inventaire) : catalogue lu dans configs/items.json.
// Voir docs/items.md.
// =====================================================================

// Catégories d'objets.
const (
	ItemCategorySpeedup  = "speedup"
	ItemCategoryResource = "resource"
	ItemCategoryChest    = "chest"
	ItemCategoryShield   = "shield"
	// Ticket d'invocation garanti : un tirage à la Taverne d'une rareté fixée.
	ItemCategorySummonTicket = "summon_ticket"
	// Boost de production : +percent % de production pour un bâtiment
	// producteur pendant seconds secondes.
	ItemCategoryProductionBoost = "production_boost"
	// Matériau : se garde dans le Sac et sert ailleurs (montée de rareté des
	// capitaines : Larmes de Kraken, Cœurs de Léviathan). Pas de bouton Utiliser.
	ItemCategoryMaterial = "material"
)

// ProductionBuildings : bâtiments qui produisent, et leur ressource.
var ProductionBuildings = map[string]string{
	"Scierie": "wood", "Carrière": "stone", "Mine d'Or": "gold", "Distillerie": "rum",
}

// BoostMultiplier : bonus de production (0.5 = +50 %) d'un bâtiment boosté
// à l'instant now, 0 si aucun boost en cours.
func BoostMultiplier(until *time.Time, percent float64, now time.Time) float64 {
	if until == nil || !until.After(now) || percent <= 0 {
		return 0
	}
	return percent / 100
}

// Portée d'un accélérateur : sur quel chrono il peut servir.
const (
	SpeedupScopeAny      = "any"
	SpeedupScopeBuilding = "building"
	SpeedupScopeResearch = "research"
	SpeedupScopeShip     = "ship" // navires en construction au Chantier naval
	SpeedupScopeHeal     = "heal" // capitaines blessés (Infirmerie)
)

// Chronos qu'on peut accélérer.
const (
	TimerBuilding = "building"
	TimerResearch = "research"
	TimerShip     = "ship"
	TimerMilitia  = "militia"
	TimerHeal     = "heal" // blessure d'un capitaine (id = capitaine)
)

// ItemDef : un objet du catalogue.
type ItemDef struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Sort        int    `json:"sort"`
	Speedup     *struct {
		Seconds int    `json:"seconds"`
		Scope   string `json:"scope"`
		// Retired : l'objet marche toujours mais n'est plus distribué
		// (récompenses calculées des quêtes).
		Retired bool `json:"retired,omitempty"`
	} `json:"speedup,omitempty"`
	Resource *struct {
		Resource string  `json:"resource"`
		Amount   float64 `json:"amount"`
	} `json:"resource,omitempty"`
	Chest *struct {
		Loot string `json:"loot"`
	} `json:"chest,omitempty"`
	Shield *struct {
		Seconds int `json:"seconds"`
	} `json:"shield,omitempty"`
	Summon *struct {
		Rarity string `json:"rarity"` // legendary ou ultra
	} `json:"summon,omitempty"`
	Boost *struct {
		Percent float64 `json:"percent"`
		Seconds int     `json:"seconds"`
	} `json:"boost,omitempty"`
	// Equipment : pièce d'équipement de capitaine (voir equipment.go).
	Equipment *EquipmentDef `json:"equipment,omitempty"`
}

// Grant : une ligne de récompense, objet ou ressource.
// {"item": "speed_1h", "qty": 2} ou {"res": "gold", "qty": 5000}.
// GrantWeekShards : récompense en fragments du capitaine de la semaine
// (celui de la semaine où la récompense est donnée).
const GrantWeekShards = "week_shards"

type Grant struct {
	Item     string  `json:"item,omitempty"`
	Resource string  `json:"res,omitempty"`
	Qty      float64 `json:"qty"`
}

// LootBracket : contenu d'un coffre pour une tranche de niveau d'HdV.
type LootBracket struct {
	MaxTownHall int     `json:"max_townhall"`
	Grants      []Grant `json:"grants"`
	// Random : tirages pondérés en plus du contenu fixe (Picks tirages).
	Random []struct {
		Grant
		Weight float64 `json:"weight"`
	} `json:"random,omitempty"`
	Picks int `json:"picks,omitempty"`
}

// LootTable : table de butin d'un coffre.
type LootTable struct {
	Brackets []LootBracket `json:"brackets"`
}

type itemsFile struct {
	FreeFinishSeconds int                  `json:"free_finish_seconds"`
	Items             []ItemDef            `json:"items"`
	LootTables        map[string]LootTable `json:"loot_tables"`
}

var (
	itemsMu      sync.RWMutex
	itemDefs     []ItemDef
	itemByID     map[string]ItemDef
	lootTables   map[string]LootTable
	freeFinishSc = 300
)

// LoadItemsConfig lit configs/items.json.
func LoadItemsConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read items config: %w", err)
	}
	return LoadItemsConfigData(data)
}

// LoadItemsConfigData : comme LoadItemsConfig, à partir du contenu.
func LoadItemsConfigData(data []byte) error {
	var f itemsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("failed to parse items config: %w", err)
	}
	byID := make(map[string]ItemDef, len(f.Items))
	for _, it := range f.Items {
		if it.ID == "" {
			return fmt.Errorf("item without id: %q", it.Name)
		}
		if _, dup := byID[it.ID]; dup {
			return fmt.Errorf("duplicate item id %q", it.ID)
		}
		switch it.Category {
		case ItemCategorySpeedup:
			if it.Speedup == nil || it.Speedup.Seconds <= 0 {
				return fmt.Errorf("item %q: speedup without seconds", it.ID)
			}
			switch it.Speedup.Scope {
			case SpeedupScopeAny, SpeedupScopeBuilding, SpeedupScopeResearch, SpeedupScopeShip, SpeedupScopeHeal:
			default:
				return fmt.Errorf("item %q: unknown speedup scope %q", it.ID, it.Speedup.Scope)
			}
		case ItemCategoryResource:
			if it.Resource == nil || it.Resource.Amount <= 0 {
				return fmt.Errorf("item %q: resource without amount", it.ID)
			}
		case ItemCategoryChest:
			if it.Chest == nil {
				return fmt.Errorf("item %q: chest without loot table", it.ID)
			}
			if _, ok := f.LootTables[it.Chest.Loot]; !ok {
				return fmt.Errorf("item %q: unknown loot table %q", it.ID, it.Chest.Loot)
			}
		case ItemCategoryShield:
			if it.Shield == nil || it.Shield.Seconds <= 0 {
				return fmt.Errorf("item %q: shield without seconds", it.ID)
			}
		case ItemCategoryProductionBoost:
			if it.Boost == nil || it.Boost.Percent <= 0 || it.Boost.Seconds <= 0 {
				return fmt.Errorf("item %q: production boost without percent or seconds", it.ID)
			}
		case ItemCategorySummonTicket:
			if it.Summon == nil {
				return fmt.Errorf("item %q: summon ticket without rarity", it.ID)
			}
			switch it.Summon.Rarity {
			case "common", "rare", "legendary", "ultra":
			default:
				return fmt.Errorf("item %q: unknown summon rarity %q", it.ID, it.Summon.Rarity)
			}
		case ItemCategoryEquipment:
			if err := validateEquipment(it.ID, it.Equipment); err != nil {
				return err
			}
		case ItemCategoryMaterial:
		default:
			return fmt.Errorf("item %q: unknown category %q", it.ID, it.Category)
		}
		byID[it.ID] = it
	}
	for name, lt := range f.LootTables {
		if len(lt.Brackets) == 0 {
			return fmt.Errorf("loot table %q: no bracket", name)
		}
		for _, b := range lt.Brackets {
			all := append([]Grant{}, b.Grants...)
			for _, r := range b.Random {
				all = append(all, r.Grant)
			}
			for _, g := range all {
				if err := validateGrant(g, byID); err != nil {
					return fmt.Errorf("loot table %q: %w", name, err)
				}
			}
		}
	}
	defs := append([]ItemDef{}, f.Items...)
	sort.SliceStable(defs, func(i, j int) bool { return defs[i].Sort < defs[j].Sort })

	itemsMu.Lock()
	itemDefs, itemByID, lootTables = defs, byID, f.LootTables
	if f.FreeFinishSeconds > 0 {
		freeFinishSc = f.FreeFinishSeconds
	}
	itemsMu.Unlock()
	logger.Info("Items System: Config Loaded", "items", len(defs))
	return nil
}

func validateGrant(g Grant, byID map[string]ItemDef) error {
	if g.Qty <= 0 {
		return fmt.Errorf("grant with qty <= 0")
	}
	if g.Item != "" {
		if _, ok := byID[g.Item]; !ok {
			return fmt.Errorf("unknown item %q", g.Item)
		}
		return nil
	}
	switch g.Resource {
	case "wood", "stone", "gold", "rum", "tickets", GrantWeekShards:
		return nil
	}
	return fmt.Errorf("grant without item or known resource (%q)", g.Resource)
}

// ValidateGrants vérifie une liste de récompenses (objets connus).
func ValidateGrants(gs []Grant) error {
	itemsMu.RLock()
	defer itemsMu.RUnlock()
	for _, g := range gs {
		if err := validateGrant(g, itemByID); err != nil {
			return err
		}
	}
	return nil
}

// FreeFinishSeconds : en dessous de ce temps restant, un chrono se termine gratuitement.
func FreeFinishSeconds() int {
	itemsMu.RLock()
	defer itemsMu.RUnlock()
	return freeFinishSc
}

// ItemDefs renvoie le catalogue, trié pour l'affichage.
func ItemDefs() []ItemDef {
	itemsMu.RLock()
	defer itemsMu.RUnlock()
	return append([]ItemDef{}, itemDefs...)
}

// GetItemDef renvoie un objet du catalogue.
func GetItemDef(id string) (ItemDef, bool) {
	itemsMu.RLock()
	defer itemsMu.RUnlock()
	d, ok := itemByID[id]
	return d, ok
}

// SpeedupAllowed : l'accélérateur peut-il servir sur ce chrono ?
func SpeedupAllowed(d ItemDef, timer string) bool {
	if d.Category != ItemCategorySpeedup || d.Speedup == nil {
		return false
	}
	switch d.Speedup.Scope {
	case SpeedupScopeAny:
		return true
	case SpeedupScopeBuilding:
		return timer == TimerBuilding
	case SpeedupScopeResearch:
		return timer == TimerResearch
	case SpeedupScopeShip:
		return timer == TimerShip
	case SpeedupScopeHeal:
		return timer == TimerHeal
	}
	return false
}

// OpenChest renvoie le contenu d'un coffre pour un joueur au niveau d'HdV th.
// rnd(n) doit renvoyer un nombre dans [0, n) (tirages aléatoires).
func OpenChest(loot string, th int, rnd func(float64) float64) ([]Grant, error) {
	itemsMu.RLock()
	lt, ok := lootTables[loot]
	itemsMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown loot table %q", loot)
	}
	br := lt.Brackets[len(lt.Brackets)-1]
	for _, b := range lt.Brackets {
		if th <= b.MaxTownHall {
			br = b
			break
		}
	}
	out := append([]Grant{}, br.Grants...)
	total := 0.0
	for _, r := range br.Random {
		total += r.Weight
	}
	for i := 0; i < br.Picks && total > 0; i++ {
		x := rnd(total)
		for _, r := range br.Random {
			if x < r.Weight {
				out = append(out, r.Grant)
				break
			}
			x -= r.Weight
		}
	}
	return MergeGrants(out), nil
}

// MergeGrants regroupe les lignes identiques.
func MergeGrants(gs []Grant) []Grant {
	idx := map[string]int{}
	var out []Grant
	for _, g := range gs {
		key := "i:" + g.Item
		if g.Item == "" {
			key = "r:" + g.Resource
		}
		if i, ok := idx[key]; ok {
			out[i].Qty += g.Qty
			continue
		}
		idx[key] = len(out)
		out = append(out, g)
	}
	return out
}

// SpeedupGrantsFor découpe une durée (secondes) en accélérateurs d'une portée
// donnée (« building », « research », « ship », « heal » ou « any »), du plus
// gros au plus petit. Les objets retirés (retired) ne sont pas utilisés.
// Le reste sous la plus petite valeur est arrondi à l'objet le plus proche.
func SpeedupGrantsFor(seconds float64, scope string) []Grant {
	itemsMu.RLock()
	var pool []ItemDef
	for _, d := range itemDefs {
		if d.Category == ItemCategorySpeedup && d.Speedup.Scope == scope && !d.Speedup.Retired {
			pool = append(pool, d)
		}
	}
	itemsMu.RUnlock()
	if len(pool) == 0 || seconds <= 0 {
		return nil
	}
	sort.Slice(pool, func(i, j int) bool { return pool[i].Speedup.Seconds > pool[j].Speedup.Seconds })
	var out []Grant
	left := seconds
	for _, d := range pool {
		s := float64(d.Speedup.Seconds)
		if n := math.Floor(left / s); n > 0 {
			out = append(out, Grant{Item: d.ID, Qty: n})
			left -= n * s
		}
	}
	smallest := pool[len(pool)-1]
	if left >= float64(smallest.Speedup.Seconds)/2 {
		out = append(out, Grant{Item: smallest.ID, Qty: 1})
	}
	return MergeGrants(out)
}

// ResourceCrateGrantsFor découpe une quantité de ressource (« wood »,
// « stone », « gold », « rum ») en caisses du Sac, de la plus grosse à la plus
// petite. La quantité est d'abord arrondie au-dessus à la plus petite caisse :
// une récompense non nulle donne toujours au moins une caisse.
func ResourceCrateGrantsFor(resource string, amount float64) []Grant {
	if amount <= 0 {
		return nil
	}
	itemsMu.RLock()
	var pool []ItemDef
	for _, d := range itemDefs {
		if d.Category == ItemCategoryResource && d.Resource != nil && d.Resource.Resource == resource {
			pool = append(pool, d)
		}
	}
	itemsMu.RUnlock()
	if len(pool) == 0 {
		return nil
	}
	sort.Slice(pool, func(i, j int) bool { return pool[i].Resource.Amount > pool[j].Resource.Amount })
	smallest := pool[len(pool)-1].Resource.Amount
	left := math.Ceil(amount/smallest) * smallest
	var out []Grant
	for _, d := range pool {
		if n := math.Floor((left + 1e-6) / d.Resource.Amount); n > 0 {
			out = append(out, Grant{Item: d.ID, Qty: n})
			left -= n * d.Resource.Amount
		}
	}
	return out
}

// TownHallRewardFactor (11/12/2026) : multiplicateur des récompenses en
// ressources fixes (pass de combat) pour qu'elles suivent la production de
// l'île en fin de partie : 1 jusqu'à l'HdV 10, puis x1,15 par niveau (la
// croissance de production des bâtiments), soit x4 à l'HdV 20.
func TownHallRewardFactor(th int) float64 {
	if th <= 10 {
		return 1
	}
	return math.Pow(1.15, float64(th-10))
}

// ScaleResourceGrants : les caisses de ressources et les ressources directes
// multipliées par TownHallRewardFactor(th) (caisses recomposées) ; le reste
// (accélérateurs, coffres, tickets…) ne bouge pas.
func ScaleResourceGrants(gs []Grant, th int) []Grant {
	f := TownHallRewardFactor(th)
	if f <= 1 {
		return gs
	}
	out := make([]Grant, 0, len(gs))
	for _, g := range gs {
		switch {
		case g.Resource == "wood" || g.Resource == "stone" || g.Resource == "gold" || g.Resource == "rum":
			out = append(out, Grant{Resource: g.Resource, Qty: math.Round(g.Qty * f)})
		case g.Item != "":
			d, ok := GetItemDef(g.Item)
			if ok && d.Category == ItemCategoryResource && d.Resource != nil {
				out = append(out, ResourceCrateGrantsFor(d.Resource.Resource, d.Resource.Amount*g.Qty*f)...)
				continue
			}
			out = append(out, g)
		default:
			out = append(out, g)
		}
	}
	return MergeGrants(out)
}

// SpeedupStock : un accélérateur possédé (pour le choix automatique).
type SpeedupStock struct {
	ItemID  string
	Seconds int
	Scope   string
	Qty     int
}

// PlanSpeedups choisit quels accélérateurs utiliser pour couvrir `remaining`
// secondes en gâchant le moins possible : d'abord les spécialisés, du plus
// gros au plus petit sans dépasser, puis, s'il reste du temps, le plus petit
// objet qui couvre ce reste. Si le stock ne suffit pas, on utilise tout ce qui
// sert sans dépasser. Renvoie item -> quantité.
func PlanSpeedups(remaining float64, stock []SpeedupStock) map[string]int {
	plan := map[string]int{}
	if remaining <= 0 {
		return plan
	}
	s := append([]SpeedupStock{}, stock...)
	// Spécialisés d'abord, puis du plus gros au plus petit.
	sort.SliceStable(s, func(i, j int) bool {
		si, sj := s[i].Scope != SpeedupScopeAny, s[j].Scope != SpeedupScopeAny
		if si != sj {
			return si
		}
		return s[i].Seconds > s[j].Seconds
	})
	left := remaining
	used := map[string]int{}
	for _, it := range s {
		for used[it.ItemID] < it.Qty && float64(it.Seconds) <= left {
			used[it.ItemID]++
			left -= float64(it.Seconds)
		}
	}
	if left > 0 {
		// Le plus petit objet restant qui couvre le reste.
		best := -1
		for i, it := range s {
			if used[it.ItemID] >= it.Qty || float64(it.Seconds) < left {
				continue
			}
			if best < 0 || it.Seconds < s[best].Seconds ||
				(it.Seconds == s[best].Seconds && it.Scope != SpeedupScopeAny) {
				best = i
			}
		}
		if best >= 0 {
			used[s[best].ItemID]++
		}
	}
	for id, n := range used {
		if n > 0 {
			plan[id] = n
		}
	}
	return plan
}
