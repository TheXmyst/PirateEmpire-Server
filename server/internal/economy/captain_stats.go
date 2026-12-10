package economy

// =============================================================================
//  STATS DES CAPITAINES  (captain_stats.go)
// =============================================================================
//
// Chaque capitaine a 5 stats : PV, Attaque, Défense, Vitesse, Critique.
// Elles serviront au duel des capitaines pendant les combats de flotte
// (25 % du résultat, choix de Kevin du 07/12 ; le duel arrive dans une
// prochaine PR). Calcul :
//
//   base de la rareté (niveau 1)
//   x croissance du niveau (1 -> 80)
//   x profil du capitaine (bretteur, roc, vif, équilibré)
//   x (1 + bonus par étoile)
//   + équipement (equipment.go)
//
// Tous les chiffres sont dans configs/captain_stats.json (valeurs par défaut
// ci-dessous si le fichier manque).
// =============================================================================

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
)

// StatProfile : multiplicateurs d'un profil (Crit : points ajoutés).
type StatProfile struct {
	Name string  `json:"name"`
	HP   float64 `json:"hp"`
	Atk  float64 `json:"atk"`
	Def  float64 `json:"def"`
	Spd  float64 `json:"spd"`
	Crit float64 `json:"crit"`
}

// CaptainStatsConfig : contenu de configs/captain_stats.json.
type CaptainStatsConfig struct {
	// Base au niveau 1, par rareté.
	Base map[string]StatBlock `json:"base"`
	// Multiplicateur au niveau 80 (PV/Attaque/Défense, puis Vitesse) et
	// points de critique gagnés entre le niveau 1 et 80.
	Level80Mult    float64 `json:"level80_mult"`
	Level80SpdMult float64 `json:"level80_spd_mult"`
	Level80Crit    float64 `json:"level80_crit"`
	// Bonus par étoile sur PV/Attaque/Défense/Vitesse (0.04 = +4 %).
	StarPct float64 `json:"star_pct"`
	// Profils, et profil de chaque capitaine (template_id). Sans entrée :
	// "balanced".
	Profiles  map[string]StatProfile `json:"profiles"`
	ByCaptain map[string]string      `json:"by_captain"`
	// Duel des capitaines (captain_duel.go).
	Duel DuelConfig `json:"duel"`
}

var (
	captainStatsMu  sync.RWMutex
	captainStatsCfg = defaultCaptainStatsConfig()
)

func defaultCaptainStatsConfig() CaptainStatsConfig {
	return CaptainStatsConfig{
		Base: map[string]StatBlock{
			"common":    {HP: 400, Atk: 40, Def: 25, Spd: 40, Crit: 5},
			"uncommon":  {HP: 447, Atk: 45, Def: 28, Spd: 44, Crit: 5.5},
			"rare":      {HP: 500, Atk: 50, Def: 31, Spd: 48, Crit: 6},
			"epic":      {HP: 557, Atk: 56, Def: 35, Spd: 53, Crit: 6.5},
			"legendary": {HP: 620, Atk: 62, Def: 39, Spd: 58, Crit: 7},
			"ultra":     {HP: 760, Atk: 76, Def: 48, Spd: 70, Crit: 8},
			"lr":        {HP: 930, Atk: 93, Def: 59, Spd: 85, Crit: 9},
		},
		Level80Mult:    4,
		Level80SpdMult: 2,
		Level80Crit:    5,
		StarPct:        0.04,
		Profiles: map[string]StatProfile{
			"balanced": {Name: "Équilibré", HP: 1, Atk: 1, Def: 1, Spd: 1},
		},
		Duel: defaultDuelConfig(),
	}
}

// LoadCaptainStatsConfig lit configs/captain_stats.json.
func LoadCaptainStatsConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read captain stats config: %w", err)
	}
	return LoadCaptainStatsConfigData(data)
}

// LoadCaptainStatsConfigData : comme LoadCaptainStatsConfig, à partir du contenu.
func LoadCaptainStatsConfigData(data []byte) error {
	cfg := CaptainStatsConfig{Duel: defaultDuelConfig()}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("failed to parse captain stats config: %w", err)
	}
	for _, r := range RarityLadder {
		if _, ok := cfg.Base[string(r)]; !ok {
			return fmt.Errorf("captain stats: no base for rarity %q", r)
		}
	}
	if cfg.Level80Mult < 1 || cfg.Level80SpdMult < 1 {
		return fmt.Errorf("captain stats: level80 multipliers must be >= 1")
	}
	if _, ok := cfg.Profiles["balanced"]; !ok {
		return fmt.Errorf("captain stats: profile \"balanced\" is required")
	}
	if d := cfg.Duel; d.Rounds < 1 || d.DamageMult <= 0 || d.DefenseK <= 0 || d.MaxDamageBonus < 0 || d.MaxDamageBonus > 1 {
		return fmt.Errorf("captain stats: invalid duel settings %+v", d)
	}
	for tpl, prof := range cfg.ByCaptain {
		if _, ok := cfg.Profiles[prof]; !ok {
			return fmt.Errorf("captain stats: captain %q has unknown profile %q", tpl, prof)
		}
	}
	captainStatsMu.Lock()
	captainStatsCfg = cfg
	captainStatsMu.Unlock()
	logger.Info("Captain Stats: Config Loaded", "profiles", len(cfg.Profiles), "captains", len(cfg.ByCaptain))
	return nil
}

// CaptainStats : stats d'un capitaine, sans et avec équipement.
type CaptainStats struct {
	Profile    string    `json:"profile"`     // nom français du profil
	Base       StatBlock `json:"base"`        // niveau + étoiles + profil
	Gear       StatBlock `json:"gear"`        // équipement
	Total      StatBlock `json:"total"`       // Base + Gear
	Power      int       `json:"power"`       // puissance (indicative)
	EquipSlots []string  `json:"equip_slots"` // emplacements remplis
}

// CaptainProfile : profil (clé et nom français) d'un capitaine.
func CaptainProfile(templateID string) (string, StatProfile) {
	captainStatsMu.RLock()
	defer captainStatsMu.RUnlock()
	key := captainStatsCfg.ByCaptain[templateID]
	p, ok := captainStatsCfg.Profiles[key]
	if !ok {
		key, p = "balanced", captainStatsCfg.Profiles["balanced"]
	}
	return key, p
}

// ComputeCaptainStats : stats de c (niveau, étoiles, profil, équipement).
func ComputeCaptainStats(c *domain.Captain) CaptainStats {
	var out CaptainStats
	if c == nil {
		return out
	}
	captainStatsMu.RLock()
	cfg := captainStatsCfg
	captainStatsMu.RUnlock()

	base, ok := cfg.Base[string(c.Rarity)]
	if !ok {
		base = cfg.Base["common"]
	}
	_, prof := CaptainProfile(c.TemplateID)
	grow := ScaleFloat(c.Level, 1, cfg.Level80Mult)
	growSpd := ScaleFloat(c.Level, 1, cfg.Level80SpdMult)
	// Étoiles jaunes + demi-étoiles de couleur (montée de rareté) : les stats
	// continuent de monter, elles ne repartent jamais à zéro.
	star := 1 + cfg.StarPct*float64(maxInt(c.Stars, 0)) +
		GetAscensionConfig().HalfStarStatPct*float64(ClampedAscStars(c))
	round := func(v float64) int { return int(math.Round(v)) }

	out.Profile = prof.Name
	out.Base = StatBlock{
		HP:   round(float64(base.HP) * grow * prof.HP * star),
		Atk:  round(float64(base.Atk) * grow * prof.Atk * star),
		Def:  round(float64(base.Def) * grow * prof.Def * star),
		Spd:  round(float64(base.Spd) * growSpd * prof.Spd * star),
		Crit: math.Round((base.Crit+ScaleFloat(c.Level, 0, cfg.Level80Crit)+prof.Crit)*10) / 10,
	}
	out.Gear = EquipmentStats(c)
	out.Total = out.Base.Add(out.Gear)
	out.Power = StatPower(out.Total)
	out.EquipSlots = EquippedSlots(c)
	if out.EquipSlots == nil {
		out.EquipSlots = []string{}
	}
	return out
}

// StatPower : puissance indicative d'un bloc de stats (pour comparer).
func StatPower(s StatBlock) int {
	return int(math.Round(float64(s.HP)/4 + float64(s.Atk)*2 + float64(s.Def)*2 + float64(s.Spd)*1.5 + s.Crit*8))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
