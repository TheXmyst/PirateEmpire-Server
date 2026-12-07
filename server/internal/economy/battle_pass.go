package economy

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

// =====================================================================
// Passe de combat (07/12/2026)
//
// Saisons de SeasonDays jours (28), calées sur les lundis à partir de Epoch
// (heure de Paris). L'XP de la saison = points d'activité gagnés chaque jour
// (quêtes du jour) + pass_xp de chaque quête de la semaine réclamée. Chaque
// palier coûte TierXP. Piste gratuite pour tous, piste premium pour les
// joueurs dont le passe premium est actif (pass_premium_until) : elle se
// rattrape, un joueur qui passe premium en cours de saison réclame aussi les
// paliers premium déjà franchis. Après le dernier palier, un coffre bonus
// tous les Bonus.Every XP. Voir docs/passe.md.
// =====================================================================

// PassTier : un palier.
type PassTier struct {
	Tier    int     `json:"tier"`
	Free    []Grant `json:"free"`
	Premium []Grant `json:"premium"`
}

// PassBonus : coffre bonus après le dernier palier.
type PassBonus struct {
	Every  int     `json:"every"`
	Grants []Grant `json:"grants"`
}

type battlePassFile struct {
	SeasonDays int        `json:"season_days"`
	Epoch      string     `json:"epoch"` // un lundi, AAAA-MM-JJ
	TierXP     int        `json:"tier_xp"`
	Tiers      []PassTier `json:"tiers"`
	Bonus      PassBonus  `json:"bonus"`
}

var (
	passMu  sync.RWMutex
	passCfg battlePassFile
)

// LoadBattlePassConfig : lit configs/battle_pass.json (après items.json).
func LoadBattlePassConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return LoadBattlePassConfigData(data)
}

// LoadBattlePassConfigData : comme LoadBattlePassConfig, depuis la mémoire.
func LoadBattlePassConfigData(data []byte) error {
	var f battlePassFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("battle pass: %w", err)
	}
	if f.SeasonDays < 7 || f.TierXP <= 0 || len(f.Tiers) == 0 {
		return fmt.Errorf("battle pass: season_days >= 7, tier_xp > 0 and tiers required")
	}
	ep, err := time.Parse("2006-01-02", f.Epoch)
	if err != nil {
		return fmt.Errorf("battle pass: epoch: %w", err)
	}
	if ep.Weekday() != time.Monday {
		return fmt.Errorf("battle pass: epoch must be a Monday")
	}
	for i, t := range f.Tiers {
		if t.Tier != i+1 {
			return fmt.Errorf("battle pass: tiers must be numbered 1, 2, 3... (got %d at %d)", t.Tier, i+1)
		}
		if err := validateShopGrants(t.Free); err != nil {
			return fmt.Errorf("battle pass: tier %d free: %w", t.Tier, err)
		}
		if err := validateShopGrants(t.Premium); err != nil {
			return fmt.Errorf("battle pass: tier %d premium: %w", t.Tier, err)
		}
	}
	if f.Bonus.Every > 0 {
		if err := validateShopGrants(f.Bonus.Grants); err != nil {
			return fmt.Errorf("battle pass: bonus: %w", err)
		}
	}
	passMu.Lock()
	passCfg = f
	passMu.Unlock()
	return nil
}

// PassTiers : les paliers.
func PassTiers() []PassTier {
	passMu.RLock()
	defer passMu.RUnlock()
	return append([]PassTier(nil), passCfg.Tiers...)
}

// PassTierXP : XP d'un palier.
func PassTierXP() int {
	passMu.RLock()
	defer passMu.RUnlock()
	return passCfg.TierXP
}

// PassBonusDef : le coffre bonus.
func PassBonusDef() PassBonus {
	passMu.RLock()
	defer passMu.RUnlock()
	return passCfg.Bonus
}

// PassSeason : numéro de saison et ses jours (AAAA-MM-JJ, heure de Paris)
// pour le jour day. Avant Epoch : saison 1.
type PassSeason struct {
	Number int
	Start  string // premier jour (un lundi)
	End    string // dernier jour
	Days   []string
}

// PassSeasonFor : la saison qui contient day (AAAA-MM-JJ).
func PassSeasonFor(day string) PassSeason {
	passMu.RLock()
	n, epoch := passCfg.SeasonDays, passCfg.Epoch
	passMu.RUnlock()
	if n <= 0 {
		n = 28
	}
	ep, err := time.Parse("2006-01-02", epoch)
	if err != nil {
		ep = time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	}
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		d = ep
	}
	idx := 0
	if d.After(ep) {
		idx = int(d.Sub(ep).Hours()/24) / n
	}
	start := ep.AddDate(0, 0, idx*n)
	s := PassSeason{Number: idx + 1, Start: start.Format("2006-01-02"), End: start.AddDate(0, 0, n-1).Format("2006-01-02")}
	for i := 0; i < n; i++ {
		s.Days = append(s.Days, start.AddDate(0, 0, i).Format("2006-01-02"))
	}
	return s
}

// SeasonPeriod : période des réclamations du passe (« s:3 »).
func SeasonPeriod(number int) string { return fmt.Sprintf("s:%d", number) }

// PassTierFor : palier atteint avec xp (0 = aucun), plafonné au dernier.
func PassTierFor(xp int) int {
	t := PassTierXP()
	if t <= 0 {
		return 0
	}
	n := xp / t
	if max := len(PassTiers()); n > max {
		n = max
	}
	return n
}

// PassBonusEarned : coffres bonus gagnés au-delà du dernier palier.
func PassBonusEarned(xp int) int {
	b := PassBonusDef()
	full := PassTierXP() * len(PassTiers())
	if b.Every <= 0 || xp <= full {
		return 0
	}
	return (xp - full) / b.Every
}
