package economy

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
	_ "time/tzdata" // fuseau Europe/Paris même sans base de fuseaux sur le serveur

	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
)

// =====================================================================
// Boutique (configs/shop.json) et récompenses de connexion
// (configs/daily_rewards.json). Voir docs/boutique.md.
//
// Les contenus (packs, cases du calendrier) ne contiennent que des objets du
// Sac et des tickets : ils ne passent jamais par l'entrepôt, donc un cadeau
// ne peut jamais être refusé parce que l'entrepôt est plein.
// =====================================================================

// ShopTab : un onglet de la boutique.
type ShopTab struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ShopPack : une offre de la boutique.
type ShopPack struct {
	ID          string   `json:"id"`
	Tab         string   `json:"tab"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Icon        string   `json:"icon,omitempty"`
	Grants      []Grant  `json:"grants"`
	VipDays     int      `json:"vip_days,omitempty"`  // abonnement VIP
	PassDays    int      `json:"pass_days,omitempty"` // passe de combat premium
	Preview     []string `json:"preview,omitempty"`   // lignes d'aperçu (paliers du passe...)
	Sort        int      `json:"sort"`
}

type shopFile struct {
	PriceLabel string     `json:"price_label"`
	Tabs       []ShopTab  `json:"tabs"`
	Packs      []ShopPack `json:"packs"`
}

// DailyRewardDay : une case du calendrier.
type DailyRewardDay struct {
	Day    int     `json:"day"`
	Grants []Grant `json:"grants"`
}

type dailyFile struct {
	Days     []DailyRewardDay `json:"days"`
	VipBonus []Grant          `json:"vip_bonus"`
}

var (
	shopMu      sync.RWMutex
	shopCfg     shopFile
	shopByID    map[string]ShopPack
	dailyCfg    dailyFile
	parisLoc    *time.Location
	parisLocErr error
	parisOnce   sync.Once
)

// validateShopGrants : seulement des objets du Sac ou des tickets.
func validateShopGrants(gs []Grant) error {
	if len(gs) == 0 {
		return fmt.Errorf("no grant")
	}
	for _, g := range gs {
		if g.Resource != "" && g.Resource != "tickets" {
			return fmt.Errorf("resource %q not allowed (use crates from items.json)", g.Resource)
		}
	}
	return ValidateGrants(gs)
}

// LoadShopConfig lit configs/shop.json (après items.json).
func LoadShopConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read shop config: %w", err)
	}
	return LoadShopConfigData(data)
}

// LoadShopConfigData : comme LoadShopConfig, à partir du contenu.
func LoadShopConfigData(data []byte) error {
	var f shopFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("failed to parse shop config: %w", err)
	}
	tabs := map[string]bool{}
	for _, t := range f.Tabs {
		if t.ID == "" || tabs[t.ID] {
			return fmt.Errorf("shop: empty or duplicate tab id %q", t.ID)
		}
		tabs[t.ID] = true
	}
	byID := map[string]ShopPack{}
	for _, p := range f.Packs {
		if p.ID == "" {
			return fmt.Errorf("shop: pack without id (%q)", p.Name)
		}
		if _, dup := byID[p.ID]; dup {
			return fmt.Errorf("shop: duplicate pack id %q", p.ID)
		}
		if !tabs[p.Tab] {
			return fmt.Errorf("shop: pack %q in unknown tab %q", p.ID, p.Tab)
		}
		if err := validateShopGrants(p.Grants); err != nil {
			return fmt.Errorf("shop: pack %q: %w", p.ID, err)
		}
		byID[p.ID] = p
	}
	if f.PriceLabel == "" {
		f.PriceLabel = "1000 €"
	}
	shopMu.Lock()
	shopCfg, shopByID = f, byID
	shopMu.Unlock()
	logger.Info("Shop: Config Loaded", "packs", len(f.Packs))
	return nil
}

// LoadDailyRewardsConfig lit configs/daily_rewards.json (après items.json).
func LoadDailyRewardsConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read daily rewards config: %w", err)
	}
	return LoadDailyRewardsConfigData(data)
}

// LoadDailyRewardsConfigData : comme LoadDailyRewardsConfig, à partir du contenu.
func LoadDailyRewardsConfigData(data []byte) error {
	var f dailyFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("failed to parse daily rewards config: %w", err)
	}
	if len(f.Days) == 0 {
		return fmt.Errorf("daily rewards: no day")
	}
	for i, d := range f.Days {
		if d.Day != i+1 {
			return fmt.Errorf("daily rewards: days must be numbered 1, 2, 3... (got %d at position %d)", d.Day, i+1)
		}
		if err := validateShopGrants(d.Grants); err != nil {
			return fmt.Errorf("daily rewards: day %d: %w", d.Day, err)
		}
	}
	if len(f.VipBonus) > 0 {
		if err := validateShopGrants(f.VipBonus); err != nil {
			return fmt.Errorf("daily rewards: vip bonus: %w", err)
		}
	}
	shopMu.Lock()
	dailyCfg = f
	shopMu.Unlock()
	logger.Info("Daily Rewards: Config Loaded", "days", len(f.Days))
	return nil
}

// ShopPriceLabel : le prix affiché sur les boutons.
func ShopPriceLabel() string {
	shopMu.RLock()
	defer shopMu.RUnlock()
	return shopCfg.PriceLabel
}

// ShopTabs : les onglets, dans l'ordre du fichier.
func ShopTabs() []ShopTab {
	shopMu.RLock()
	defer shopMu.RUnlock()
	return append([]ShopTab{}, shopCfg.Tabs...)
}

// ShopPacks : les offres, dans l'ordre du fichier.
func ShopPacks() []ShopPack {
	shopMu.RLock()
	defer shopMu.RUnlock()
	return append([]ShopPack{}, shopCfg.Packs...)
}

// GetShopPack renvoie une offre.
func GetShopPack(id string) (ShopPack, bool) {
	shopMu.RLock()
	defer shopMu.RUnlock()
	p, ok := shopByID[id]
	return p, ok
}

// DailyRewardDays : les cases du calendrier.
func DailyRewardDays() []DailyRewardDay {
	shopMu.RLock()
	defer shopMu.RUnlock()
	return append([]DailyRewardDay{}, dailyCfg.Days...)
}

// DailyVipBonus : la case bonus des VIP.
func DailyVipBonus() []Grant {
	shopMu.RLock()
	defer shopMu.RUnlock()
	return append([]Grant{}, dailyCfg.VipBonus...)
}

// ParisDay : le jour (AAAA-MM-JJ) à l'heure de Paris : le calendrier change
// de case à minuit en France et en Belgique.
func ParisDay(t time.Time) string {
	parisOnce.Do(func() { parisLoc, parisLocErr = time.LoadLocation("Europe/Paris") })
	if parisLocErr != nil || parisLoc == nil {
		return t.UTC().Add(time.Hour).Format("2006-01-02")
	}
	return t.In(parisLoc).Format("2006-01-02")
}

// NextParisMidnight : le prochain minuit à Paris (pour le compte à rebours).
func NextParisMidnight(t time.Time) time.Time {
	parisOnce.Do(func() { parisLoc, parisLocErr = time.LoadLocation("Europe/Paris") })
	loc := parisLoc
	if parisLocErr != nil || loc == nil {
		loc = time.FixedZone("CET", 3600)
	}
	lt := t.In(loc)
	return time.Date(lt.Year(), lt.Month(), lt.Day()+1, 0, 0, 0, 0, loc)
}

// DailyRewardState : où en est un joueur dans le calendrier.
//   - Next : numéro (à partir de 1) de la prochaine case à prendre ;
//   - CanClaim : il n'a pas encore pris de case aujourd'hui.
//
// Un jour manqué ne fait rien perdre : on reprend à la case suivante. Après
// la dernière case, le cycle recommence à la case 1.
type DailyRewardState struct {
	Next     int
	CanClaim bool
}

// ComputeDailyRewardState : état du calendrier à partir des colonnes du joueur.
func ComputeDailyRewardState(taken int, lastDay, today string, nDays int) DailyRewardState {
	if nDays <= 0 {
		return DailyRewardState{}
	}
	if taken < 0 || taken >= nDays {
		taken = 0
	}
	return DailyRewardState{Next: taken + 1, CanClaim: lastDay != today}
}

// AdvanceDailyReward : nouvelle valeur de la colonne « cases prises » après
// avoir pris la case du jour.
func AdvanceDailyReward(taken, nDays int) int {
	if nDays <= 0 {
		return 0
	}
	if taken < 0 || taken >= nDays {
		taken = 0
	}
	return (taken + 1) % nDays
}

// ExtendUntil : prolonge un abonnement de days jours, à partir de maintenant
// ou de la fin actuelle s'il est encore actif.
func ExtendUntil(cur *time.Time, days int, now time.Time) time.Time {
	start := now
	if cur != nil && cur.After(now) {
		start = *cur
	}
	return start.Add(time.Duration(days) * 24 * time.Hour)
}
