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
	"os"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// PveTierConfig : un palier de cibles PvE.
type PveTierConfig struct {
	Label           string                          `json:"label"`             // nom du palier (« Chasseurs »)
	Names           []string                        `json:"names"`             // noms affichés, tirés au hasard
	Ships           []string                        `json:"ships"`             // composition fixe
	Morale          int                             `json:"morale"`            // moral de la flotte PNJ
	HullFactor      float64                         `json:"hull_factor"`       // coque de départ (part de la santé max)
	CaptainLevelMin int                             `json:"captain_level_min"` // niveau du capitaine PNJ
	CaptainLevelMax int                             `json:"captain_level_max"`
	Loot            map[domain.ResourceType]float64 `json:"loot"`          // butin en cas de victoire
	TicketChance    float64                         `json:"ticket_chance"` // chance d'un ticket de gacha
}

// PveLossConfig : pertes du joueur après un combat PvE.
type PveLossConfig struct {
	DefeatSinkBase      float64 `json:"defeat_sink_base"`      // défaite serrée
	DefeatSinkIntensity float64 `json:"defeat_sink_intensity"` // + x part de l'ennemi encore debout
	SinkOnVictory       bool    `json:"sink_on_victory"`       // un navire à 0 PV coule-t-il en cas de victoire ?
}

// PveConfig : contenu de configs/pve.json.
type PveConfig struct {
	TargetsPerTier int             `json:"targets_per_tier"`
	Tiers          []PveTierConfig `json:"tiers"` // palier 1 = Tiers[0]
	Losses         PveLossConfig   `json:"losses"`
}

func defaultPveConfig() PveConfig {
	return PveConfig{
		TargetsPerTier: 3,
		Tiers: []PveTierConfig{
			{
				Label: "Épaves", Names: []string{"Corsaires égarés", "Pirates solitaires", "Épaves errantes"},
				Ships: []string{"sloop"}, Morale: 40, HullFactor: 0.8, CaptainLevelMin: 1, CaptainLevelMax: 10,
				Loot:         map[domain.ResourceType]float64{domain.Gold: 1000, domain.Wood: 500},
				TicketChance: 0.05,
			},
			{
				Label: "Chasseurs", Names: []string{"Chasseurs de primes", "Corsaires aguerris", "Raiders expérimentés"},
				Ships: []string{"brigantine", "brigantine"}, Morale: 55, HullFactor: 1, CaptainLevelMin: 21, CaptainLevelMax: 30,
				Loot:         map[domain.ResourceType]float64{domain.Gold: 1500, domain.Wood: 1200, domain.Stone: 900, domain.Rum: 900},
				TicketChance: 0.20,
			},
			{
				Label: "Flibustiers", Names: []string{"Escadre fantôme", "Frères de la côte", "Légion noire"},
				Ships: []string{"frigate", "frigate"}, Morale: 70, HullFactor: 1, CaptainLevelMin: 41, CaptainLevelMax: 50,
				Loot:         map[domain.ResourceType]float64{domain.Gold: 2250, domain.Wood: 1800, domain.Stone: 1350, domain.Rum: 1350},
				TicketChance: 0.30,
			},
			{
				Label: "Armada", Names: []string{"Armada redoutable", "Flotte du Kraken", "Escadre royale déchue"},
				Ships: []string{"galleon", "frigate", "frigate"}, Morale: 70, HullFactor: 1, CaptainLevelMin: 61, CaptainLevelMax: 70,
				Loot:         map[domain.ResourceType]float64{domain.Gold: 6000, domain.Wood: 6000, domain.Stone: 4000, domain.Rum: 4000},
				TicketChance: 0.40,
			},
		},
		Losses: PveLossConfig{DefeatSinkBase: 0.10, DefeatSinkIntensity: 0.40, SinkOnVictory: false},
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
	if c.TargetsPerTier < 1 {
		return fmt.Errorf("pve config: targets_per_tier doit être au moins 1")
	}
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
		if len(t.Names) == 0 {
			return fmt.Errorf("pve config: palier %d sans nom", n)
		}
		if t.HullFactor <= 0 || t.HullFactor > 1 {
			return fmt.Errorf("pve config: palier %d, hull_factor hors de ]0, 1]", n)
		}
		if t.CaptainLevelMin < 1 || t.CaptainLevelMax < t.CaptainLevelMin {
			return fmt.Errorf("pve config: palier %d, niveaux de capitaine invalides", n)
		}
		if t.TicketChance < 0 || t.TicketChance > 1 {
			return fmt.Errorf("pve config: palier %d, ticket_chance hors de [0, 1]", n)
		}
		for res, v := range t.Loot {
			if res == domain.CaptainTicket || v < 0 {
				return fmt.Errorf("pve config: palier %d, butin %q invalide", n, res)
			}
		}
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

// PveLossRules : règles de pertes du PvE.
func PveLossRules() LossRules {
	l := GetPveConfig().Losses
	return LossRules{SinkBase: l.DefeatSinkBase, SinkIntensity: l.DefeatSinkIntensity, SinkOnVictory: l.SinkOnVictory}
}
