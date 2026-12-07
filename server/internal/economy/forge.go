package economy

// =============================================================================
//  FORGE  (forge.go)
// =============================================================================
//
// Choix de Kevin (07/12/2026) : à la Forge, 2 exemplaires de la même pièce
// d'équipement se fusionnent en une pièce du même emplacement, tirée au
// hasard dans la rareté au-dessus :
//
//   2 communes    -> peu commune  100 %   10 perles de corail
//   2 peu communes -> rare         90 %   30 perles
//   2 rares       -> épique        75 %   90 perles
//   2 épiques     -> légendaire    15 %  270 perles
//
// En cas d'échec, seules les perles sont perdues : les 2 pièces restent.
// Les perles de corail sont une ressource de l'île (domain.CoralPearl).
// Réglages : configs/forge.json.
// =============================================================================

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// ForgeFusionRule : fusion depuis une rareté.
type ForgeFusionRule struct {
	From   string  `json:"from"`
	To     string  `json:"to,omitempty"` // calculé : la rareté au-dessus
	Chance float64 `json:"chance"`       // 0..1
	Pearls int     `json:"pearls"`       // coût en perles de corail
}

// ForgeConfig : contenu de configs/forge.json.
type ForgeConfig struct {
	Building string            `json:"building"`
	MinLevel int               `json:"min_level"`
	Fusions  []ForgeFusionRule `json:"fusions"`
}

func defaultForgeConfig() ForgeConfig {
	c := ForgeConfig{Building: "Forge", MinLevel: 1, Fusions: []ForgeFusionRule{
		{From: EquipCommon, Chance: 1.0, Pearls: 10},
		{From: EquipUncommon, Chance: 0.9, Pearls: 30},
		{From: EquipRare, Chance: 0.75, Pearls: 90},
		{From: EquipEpic, Chance: 0.15, Pearls: 270},
	}}
	_ = validateForgeConfig(&c)
	return c
}

var (
	forgeMu     sync.RWMutex
	forgeConfig = defaultForgeConfig()
)

// LoadForgeConfig lit configs/forge.json.
func LoadForgeConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read forge config: %w", err)
	}
	return LoadForgeConfigData(data)
}

// LoadForgeConfigData : comme LoadForgeConfig, à partir du contenu.
func LoadForgeConfigData(data []byte) error {
	var c ForgeConfig
	if err := json.Unmarshal(data, &c); err != nil {
		return fmt.Errorf("failed to parse forge config: %w", err)
	}
	if err := validateForgeConfig(&c); err != nil {
		return err
	}
	forgeMu.Lock()
	forgeConfig = c
	forgeMu.Unlock()
	return nil
}

func validateForgeConfig(c *ForgeConfig) error {
	if c.Building == "" || c.MinLevel < 1 {
		return fmt.Errorf("forge config: building et min_level >= 1 requis")
	}
	seen := map[string]bool{}
	for i := range c.Fusions {
		f := &c.Fusions[i]
		f.To = NextEquipmentRarity(f.From)
		if f.To == "" {
			return fmt.Errorf("forge config: pas de fusion possible depuis %q", f.From)
		}
		if seen[f.From] {
			return fmt.Errorf("forge config: deux règles pour %q", f.From)
		}
		seen[f.From] = true
		if f.Chance <= 0 || f.Chance > 1 || f.Pearls < 0 {
			return fmt.Errorf("forge config: %q, chance dans ]0, 1] et pearls >= 0", f.From)
		}
	}
	return nil
}

// GetForgeConfig : copie des réglages de la Forge.
func GetForgeConfig() ForgeConfig {
	forgeMu.RLock()
	defer forgeMu.RUnlock()
	c := forgeConfig
	c.Fusions = append([]ForgeFusionRule(nil), forgeConfig.Fusions...)
	return c
}

// ForgeRule : règle de fusion d'une rareté (false si aucune, ex. légendaire).
func ForgeRule(rarity string) (ForgeFusionRule, bool) {
	for _, f := range GetForgeConfig().Fusions {
		if f.From == rarity {
			return f, true
		}
	}
	return ForgeFusionRule{}, false
}

// ForgeLevel : niveau de la Forge de l'île (0 = pas construite, ou encore en
// chantier : un bâtiment neuf est au niveau 0 jusqu'à la fin des travaux, et
// pendant une amélioration le niveau d'avant reste utilisable).
func ForgeLevel(island *domain.Island) int {
	if island == nil {
		return 0
	}
	name := GetForgeConfig().Building
	best := 0
	for _, b := range island.Buildings {
		if b.Type == name && b.Level > best {
			best = b.Level
		}
	}
	return best
}

// ForgeCandidates : pièces que peut donner la fusion d'une pièce (même
// emplacement, rareté au-dessus), dans l'ordre du catalogue.
func ForgeCandidates(itemID string) []string {
	d, ok := EquipmentOf(itemID)
	if !ok {
		return nil
	}
	next := NextEquipmentRarity(d.Equipment.Rarity)
	if next == "" {
		return nil
	}
	var out []string
	for _, it := range ItemDefs() {
		if it.Category == ItemCategoryEquipment && it.Equipment != nil &&
			it.Equipment.Slot == d.Equipment.Slot && it.Equipment.Rarity == next {
			out = append(out, it.ID)
		}
	}
	return out
}

// ForgeRoll : tirage d'une fusion. Renvoie la pièce obtenue ("" si échec).
func ForgeRoll(itemID string, rng *rand.Rand) (string, error) {
	d, ok := EquipmentOf(itemID)
	if !ok {
		return "", fmt.Errorf("pas une pièce d'équipement")
	}
	rule, ok := ForgeRule(d.Equipment.Rarity)
	if !ok {
		return "", fmt.Errorf("aucune fusion depuis %s", d.Equipment.Rarity)
	}
	cands := ForgeCandidates(itemID)
	if len(cands) == 0 {
		return "", fmt.Errorf("aucune pièce %s pour cet emplacement", rule.To)
	}
	if rng.Float64() >= rule.Chance {
		return "", nil
	}
	return cands[rng.Intn(len(cands))], nil
}
