package client

import (
	"time"
)

// Boutique, récompenses de connexion et tickets garantis
// (voir server/internal/api/handlers_shop.go).

// GrantLine : une ligne de récompense prête à afficher.
type GrantLine struct {
	Item     string  `json:"item,omitempty"`
	Resource string  `json:"res,omitempty"`
	Qty      float64 `json:"qty"`
	Label    string  `json:"label"`
	Category string  `json:"category,omitempty"`
	Rarity   string  `json:"rarity,omitempty"`
}

// DailyRewardDay : une case du calendrier.
type DailyRewardDay struct {
	Day     int         `json:"day"`
	Grants  []GrantLine `json:"grants"`
	Claimed bool        `json:"claimed"`
	Today   bool        `json:"today"`
}

// DailyRewards : le calendrier de connexion.
type DailyRewards struct {
	Days           []DailyRewardDay `json:"days"`
	CanClaim       bool             `json:"can_claim"`
	NextInSeconds  int              `json:"next_in_seconds"`
	DaysLeftInWeek int              `json:"days_left_in_week"` // avant la remise à zéro du lundi
	LastReachable  bool             `json:"last_reachable"`    // le jour 7 est encore possible
	Vip            bool             `json:"vip"`
	VipUntil       *time.Time       `json:"vip_until,omitempty"`
	VipBonus       []GrantLine      `json:"vip_bonus,omitempty"`
	// Carnet de bord du mois : jours de calendrier pris ce mois-ci.
	Month           string             `json:"month"`
	MonthDays       int                `json:"month_days"`
	DaysLeftInMonth int                `json:"days_left_in_month"`
	Monthly         []MonthlyMilestone `json:"monthly,omitempty"`
}

// MonthlyMilestone : un palier du carnet de bord.
type MonthlyMilestone struct {
	Days    int         `json:"days"`
	Grants  []GrantLine `json:"grants"`
	Ready   bool        `json:"ready"`
	Claimed bool        `json:"claimed"`
}

// ClaimDailyResponse : la case prise.
type ClaimDailyResponse struct {
	Message string       `json:"message"`
	Granted []GrantLine  `json:"granted"`
	Daily   DailyRewards `json:"daily"`
}

// ShopTab : un onglet.
type ShopTab struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ShopPack : une offre.
type ShopPack struct {
	ID          string      `json:"id"`
	Tab         string      `json:"tab"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Icon        string      `json:"icon,omitempty"`
	Grants      []GrantLine `json:"grants"`
	VipDays     int         `json:"vip_days,omitempty"`
	PassDays    int         `json:"pass_days,omitempty"`
	Preview     []string    `json:"preview,omitempty"`
}

// Shop : la boutique.
type Shop struct {
	PriceLabel       string     `json:"price_label"`
	PaymentAvailable bool       `json:"payment_available"`
	IsAdmin          bool       `json:"is_admin"`
	Tabs             []ShopTab  `json:"tabs"`
	Packs            []ShopPack `json:"packs"`
	VipUntil         *time.Time `json:"vip_until,omitempty"`
	PassPremiumUntil *time.Time `json:"pass_premium_until,omitempty"`
}

// ShopResult : achat ou cadeau réussi.
type ShopResult struct {
	Message string      `json:"message"`
	Granted []GrantLine `json:"granted"`
}

// GetDailyRewards : le calendrier.
func (c *APIClient) GetDailyRewards() (*DailyRewards, error) {
	var out DailyRewards
	return &out, c.getJSON("/daily-rewards", &out)
}

// ClaimDailyReward : prendre la case du jour.
func (c *APIClient) ClaimDailyReward() (*ClaimDailyResponse, error) {
	var out ClaimDailyResponse
	return &out, c.postJSON("/daily-rewards/claim", map[string]string{}, &out)
}

// ClaimMonthlyReward : prendre un palier du carnet de bord du mois.
func (c *APIClient) ClaimMonthlyReward(days int) (*ClaimDailyResponse, error) {
	var out ClaimDailyResponse
	return &out, c.postJSON("/daily-rewards/month", map[string]int{"days": days}, &out)
}

// GetShop : la boutique.
func (c *APIClient) GetShop() (*Shop, error) {
	var out Shop
	return &out, c.getJSON("/shop", &out)
}

// ShopBuy : acheter une offre (refusé tant que le paiement n'existe pas, sauf admin).
func (c *APIClient) ShopBuy(packID string) (*ShopResult, error) {
	var out ShopResult
	return &out, c.postJSON("/shop/buy", map[string]string{"pack_id": packID}, &out)
}

// ShopGift : offrir une offre à un joueur.
func (c *APIClient) ShopGift(packID, to string) (*ShopResult, error) {
	var out ShopResult
	return &out, c.postJSON("/shop/gift", map[string]string{"pack_id": packID, "to": to}, &out)
}

// SummonGuaranteed : recrutement avec un ticket garanti du Sac.
func (c *APIClient) SummonGuaranteed(itemID string) (*SummonCaptainResponse, error) {
	var out SummonCaptainResponse
	return &out, c.postJSON("/tavern/summon-guaranteed", map[string]string{"item_id": itemID}, &out)
}

// PassTier : un palier du passe de combat.
type PassTier struct {
	Tier           int         `json:"tier"`
	Free           []GrantLine `json:"free"`
	Premium        []GrantLine `json:"premium"`
	Reached        bool        `json:"reached"`
	FreeClaimed    bool        `json:"free_claimed"`
	PremiumClaimed bool        `json:"premium_claimed"`
}

// BattlePass : la saison en cours du passe de combat.
type BattlePass struct {
	Season       int         `json:"season"`
	StartsOn     string      `json:"starts_on"`
	EndsOn       string      `json:"ends_on"`
	EndsAt       time.Time   `json:"ends_at"`
	XP           int         `json:"xp"`
	Tier         int         `json:"tier"`
	TierXP       int         `json:"tier_xp"`
	Premium      bool        `json:"premium"`
	PremiumUntil *time.Time  `json:"premium_until,omitempty"`
	Tiers        []PassTier  `json:"tiers"`
	BonusEvery   int         `json:"bonus_every,omitempty"`
	Bonus        []GrantLine `json:"bonus,omitempty"`
	BonusEarned  int         `json:"bonus_earned"`
	BonusClaimed int         `json:"bonus_claimed"`
	Claimable    int         `json:"claimable"`
	Granted      []GrantLine `json:"granted,omitempty"`
	Message      string      `json:"message,omitempty"`
}

// GetBattlePass : la saison du passe.
func (c *APIClient) GetBattlePass() (*BattlePass, error) {
	var out BattlePass
	return &out, c.getJSON("/battle-pass", &out)
}

// ClaimBattlePass : prendre tous les paliers atteints.
func (c *APIClient) ClaimBattlePass() (*BattlePass, error) {
	var out BattlePass
	return &out, c.postJSON("/battle-pass/claim", map[string]string{}, &out)
}
