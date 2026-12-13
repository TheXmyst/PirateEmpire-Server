package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/mail"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// =====================================================================
// Boutique, récompenses de connexion et tickets garantis.
// Voir docs/boutique.md.
//
//   GET  /daily-rewards             le calendrier de 7 jours
//   POST /daily-rewards/month       palier du carnet de bord du mois
//   POST /daily-rewards/claim       prendre la case du jour
//   GET  /shop                      onglets et offres
//   POST /shop/buy                  acheter (admin seulement : gratuit)
//   POST /shop/gift                 offrir à un joueur (admin seulement : gratuit)
//   POST /tavern/summon-guaranteed  utiliser un ticket garanti du Sac
//
// Aucun paiement réel n'existe encore : pour un joueur normal, « Acheter » et
// « Offrir » répondent que le paiement n'est pas disponible.
// =====================================================================

// msgPaymentUnavailable : réponse d'un achat pour un joueur normal.
const msgPaymentUnavailable = "Le paiement n'est pas encore disponible. Reviens bientôt !"

// GrantLine : une ligne de récompense prête à afficher.
type GrantLine struct {
	Item     string  `json:"item,omitempty"`
	Resource string  `json:"res,omitempty"`
	Qty      float64 `json:"qty"`
	Label    string  `json:"label"`
	Category string  `json:"category,omitempty"` // catégorie de l'objet (speedup, resource, summon_ticket...)
	Rarity   string  `json:"rarity,omitempty"`   // tickets garantis
	Template string  `json:"template,omitempty"` // fragments : capitaine concerné
}

func grantLines(gs []economy.Grant) []GrantLine {
	out := make([]GrantLine, 0, len(gs))
	for _, g := range gs {
		l := GrantLine{Item: g.Item, Resource: g.Resource, Qty: g.Qty}
		if g.Item != "" {
			l.Label = g.Item
			if d, ok := economy.GetItemDef(g.Item); ok {
				l.Label, l.Category = d.Name, d.Category
				if d.Summon != nil {
					l.Rarity = d.Summon.Rarity
				}
			}
		} else if g.Resource == "tickets" {
			l.Label, l.Category = "Ticket de recrutement", "tickets"
			if g.Qty > 1 {
				l.Label = "Tickets de recrutement"
			}
		} else if g.Resource == economy.GrantWeekShards {
			l.Label, l.Category = "Fragments du capitaine de la semaine", "shards"
		} else {
			l.Label = g.Resource
		}
		out = append(out, l)
	}
	return out
}

// grantLinesFor : comme grantLines, avec le nom du capitaine de la semaine
// sur les fragments.
func grantLinesFor(gs []economy.Grant, week economy.CaptainTemplate) []GrantLine {
	out := grantLines(gs)
	for i := range out {
		if out[i].Resource == economy.GrantWeekShards && week.Name != "" {
			out[i].Label = "Fragments " + deName(week.Name)
			out[i].Template = week.TemplateID
		}
	}
	return out
}

// deliverWeekShards : les récompenses week_shards vont dans le portefeuille
// de fragments du capitaine de la semaine.
func deliverWeekShards(tx *gorm.DB, playerID uuid.UUID, gs []economy.Grant, week economy.CaptainTemplate) error {
	n := 0
	for _, g := range gs {
		if g.Resource == economy.GrantWeekShards {
			n += int(g.Qty)
		}
	}
	if n <= 0 || week.TemplateID == "" {
		return nil
	}
	var w domain.CaptainShardWallet
	if tx.Where("player_id = ? AND template_id = ?", playerID, week.TemplateID).First(&w).Error != nil {
		w = domain.CaptainShardWallet{ID: uuid.New(), PlayerID: playerID, TemplateID: week.TemplateID, Shards: n, UpdatedAt: time.Now()}
		return tx.Create(&w).Error
	}
	return tx.Model(&domain.CaptainShardWallet{}).Where("id = ?", w.ID).
		Updates(map[string]interface{}{"shards": gorm.Expr("shards + ?", n), "updated_at": time.Now()}).Error
}

// grantsText : « 2 x Accélérateur 15 min, 1 x Ticket de recrutement ».
func grantsText(gs []economy.Grant) string {
	parts := make([]string, 0, len(gs))
	for _, l := range grantLines(gs) {
		parts = append(parts, fmt.Sprintf("%.0f x %s", l.Qty, l.Label))
	}
	return strings.Join(parts, ", ")
}

// deliverGrants donne des objets et des tickets (jamais de ressources
// directes : elles passeraient par l'entrepôt).
func deliverGrants(tx *gorm.DB, playerID uuid.UUID, gs []economy.Grant) error {
	tickets := 0.0
	for _, g := range gs {
		if g.Resource == "tickets" {
			tickets += g.Qty
		}
	}
	if tickets > 0 {
		var island domain.Island
		if err := tx.Where("player_id = ?", playerID).First(&island).Error; err != nil {
			return err
		}
		if island.Resources == nil {
			island.Resources = map[domain.ResourceType]float64{}
		}
		island.Resources[domain.CaptainTicket] += tickets
		if err := saveIslandResources(tx, &island); err != nil {
			return err
		}
	}
	return addItems(tx, playerID, gs)
}

func vipActive(p *domain.Player, now time.Time) bool {
	return p != nil && p.VipUntil != nil && p.VipUntil.After(now)
}

// ---------------------------------------------------------------------
// Récompenses de connexion
// ---------------------------------------------------------------------

// DailyRewardDayDTO : une case du calendrier.
type DailyRewardDayDTO struct {
	Day     int         `json:"day"`
	Grants  []GrantLine `json:"grants"`
	Claimed bool        `json:"claimed"` // déjà prise dans ce cycle
	Today   bool        `json:"today"`   // la case à prendre (ou prise aujourd'hui)
}

// DailyRewardsResponse : GET /daily-rewards.
type DailyRewardsResponse struct {
	Days     []DailyRewardDayDTO `json:"days"`
	CanClaim bool                `json:"can_claim"`
	// NextInSeconds : temps avant la prochaine case (minuit à Paris).
	NextInSeconds int `json:"next_in_seconds"`
	// DaysLeftInWeek : jours avant la remise à zéro du lundi, aujourd'hui compris.
	DaysLeftInWeek int `json:"days_left_in_week"`
	// LastReachable : la dernière case (ticket légendaire) est encore possible
	// cette semaine.
	LastReachable bool        `json:"last_reachable"`
	Vip           bool        `json:"vip"`
	VipUntil      *time.Time  `json:"vip_until,omitempty"`
	VipBonus      []GrantLine `json:"vip_bonus,omitempty"`
	// Carnet de bord du mois (07/12/2026) : jours où la case du calendrier a
	// été prise ce mois-ci (heure de Paris) et paliers à réclamer.
	Month           string                `json:"month"`
	MonthDays       int                   `json:"month_days"`
	DaysLeftInMonth int                   `json:"days_left_in_month"`
	Monthly         []MonthlyMilestoneDTO `json:"monthly,omitempty"`
}

// MonthlyMilestoneDTO : un palier du carnet de bord.
type MonthlyMilestoneDTO struct {
	Days    int         `json:"days"`
	Grants  []GrantLine `json:"grants"`
	Ready   bool        `json:"ready"`
	Claimed bool        `json:"claimed"`
}

// monthCounter : compteur des jours de calendrier pris dans le mois, rangé
// dans player_period_counters sous la période « m:AAAA-MM ».
const monthCounter = "calendar_days"

func monthPeriod(month string) string { return "m:" + month }

func monthClaimID(days int) string { return fmt.Sprintf("month:%d", days) }

// dailyExtras : ce qui, en plus du joueur, décide de l'affichage du calendrier.
type dailyExtras struct {
	th        int
	monthDays int
	claimed   map[string]bool
}

// playerTownHall : niveau d'HdV du joueur (1 par défaut).
func playerTownHall(db *gorm.DB, playerID uuid.UUID) int {
	var island domain.Island
	if err := db.Preload("Buildings").First(&island, "player_id = ?", playerID).Error; err == nil {
		if th := economy.TownHallLevel(&island); th > 0 {
			return th
		}
	}
	return 1
}

func loadDailyExtras(db *gorm.DB, playerID uuid.UUID, now time.Time) dailyExtras {
	ex := dailyExtras{th: 1, claimed: map[string]bool{}}
	var island domain.Island
	if err := db.Preload("Buildings").First(&island, "player_id = ?", playerID).Error; err == nil {
		if th := economy.TownHallLevel(&island); th > 0 {
			ex.th = th
		}
	}
	period := monthPeriod(economy.ParisMonth(now))
	var row domain.PlayerPeriodCounter
	if db.Where("player_id = ? AND period = ? AND counter = ?", playerID, period, monthCounter).Limit(1).Find(&row).RowsAffected > 0 {
		ex.monthDays = int(row.Value)
	}
	var claims []domain.PlayerPeriodClaim
	db.Where("player_id = ? AND period = ?", playerID, period).Find(&claims)
	for _, c := range claims {
		ex.claimed[c.ClaimID] = true
	}
	return ex
}

// daysLeftInMonth : jours restants dans le mois de Paris, aujourd'hui compris.
func daysLeftInMonth(now time.Time) int {
	day := economy.ParisDay(now)
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0
	}
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1)
	return last.Day() - t.Day() + 1
}

func buildDailyRewards(p *domain.Player, ex dailyExtras, now time.Time) DailyRewardsResponse {
	days := economy.DailyRewardDays()
	today := economy.ParisDay(now)
	st := economy.ComputeDailyRewardState(p.DailyRewardDay, p.DailyRewardLastDay, today, len(days))
	resp := DailyRewardsResponse{
		Days:            make([]DailyRewardDayDTO, 0, len(days)),
		CanClaim:        st.CanClaim,
		NextInSeconds:   int(economy.NextParisMidnight(now).Sub(now).Seconds()),
		Vip:             vipActive(p, now),
		VipBonus:        grantLines(economy.DailyVipBonus()),
		DaysLeftInWeek:  st.DaysLeft,
		LastReachable:   st.LastReachable,
		Month:           economy.ParisMonth(now),
		MonthDays:       ex.monthDays,
		DaysLeftInMonth: daysLeftInMonth(now),
	}
	for _, m := range economy.MonthlyMilestones() {
		resp.Monthly = append(resp.Monthly, MonthlyMilestoneDTO{
			Days: m.Days, Grants: grantLines(m.Grants),
			Ready: ex.monthDays >= m.Days, Claimed: ex.claimed[monthClaimID(m.Days)],
		})
	}
	if resp.Vip {
		resp.VipUntil = p.VipUntil
	}
	// Case « du jour » : la prochaine à prendre, ou celle prise aujourd'hui.
	todayIdx := st.Next
	if !st.CanClaim {
		todayIdx = st.Taken
	}
	for _, d := range days {
		resp.Days = append(resp.Days, DailyRewardDayDTO{
			Day: d.Day, Grants: grantLines(economy.DailyRewardGrants(d.Day, ex.th, nil)),
			Claimed: d.Day <= st.Taken, Today: d.Day == todayIdx,
		})
	}
	return resp
}

// GetDailyRewards : GET /daily-rewards
func GetDailyRewards(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	var p domain.Player
	if err := repository.GetDB().First(&p, "id = ?", player.ID).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Joueur introuvable"})
	}
	now := shopNow()
	return c.JSON(http.StatusOK, buildDailyRewards(&p, loadDailyExtras(repository.GetDB(), p.ID, now), now))
}

// ClaimDailyRewardResponse : ce que la case a donné, et le calendrier à jour.
type ClaimDailyRewardResponse struct {
	Message string               `json:"message"`
	Granted []GrantLine          `json:"granted"`
	Daily   DailyRewardsResponse `json:"daily"`
}

var errDailyAlreadyClaimed = errors.New("already claimed")

// shopNow : l'heure utilisée par le calendrier (remplaçable dans les tests).
var shopNow = time.Now

// ClaimDailyReward : POST /daily-rewards/claim
func ClaimDailyReward(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	days := economy.DailyRewardDays()
	now := shopNow()
	today := economy.ParisDay(now)
	var resp ClaimDailyRewardResponse
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		var p domain.Player
		if err := tx.First(&p, "id = ?", player.ID).Error; err != nil {
			return err
		}
		st := economy.ComputeDailyRewardState(p.DailyRewardDay, p.DailyRewardLastDay, today, len(days))
		if !st.CanClaim {
			return errDailyAlreadyClaimed
		}
		// La condition sur le jour empêche un double clic de prendre deux cases.
		next := economy.AdvanceDailyReward(st)
		res := tx.Model(&domain.Player{}).
			Where("id = ? AND daily_reward_last_day = ?", p.ID, p.DailyRewardLastDay).
			UpdateColumns(map[string]interface{}{"daily_reward_day": next, "daily_reward_last_day": today})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errDailyAlreadyClaimed
		}
		ex := loadDailyExtras(tx, p.ID, now)
		grants := economy.DailyRewardGrants(st.Next, ex.th, rnd)
		if vipActive(&p, now) {
			grants = append(grants, economy.DailyVipBonus()...)
		}
		grants = economy.MergeGrants(grants)
		if err := deliverGrants(tx, p.ID, grants); err != nil {
			return err
		}
		BumpQuestCounter(tx, p.ID, economy.QuestCounterLoginDays, 1)
		if st.Next == len(days) {
			BumpQuestCounter(tx, p.ID, economy.QuestCounterCalendarWeeks, 1)
		}
		// Un jour de plus dans le carnet du mois (une case au plus par jour).
		row := domain.PlayerPeriodCounter{PlayerID: p.ID, Period: monthPeriod(economy.ParisMonth(now)), Counter: monthCounter, Value: 1}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "player_id"}, {Name: "period"}, {Name: "counter"}},
			DoUpdates: clause.Assignments(map[string]interface{}{"value": gorm.Expr("value + 1")}),
		}).Create(&row).Error; err != nil {
			return err
		}
		ex.monthDays++
		p.DailyRewardDay, p.DailyRewardLastDay = next, today
		resp.Granted = grantLines(grants)
		resp.Message = fmt.Sprintf("Jour %d récupéré ! C'est dans ton Sac.", st.Next)
		resp.Daily = buildDailyRewards(&p, ex, now)
		return nil
	})
	if errors.Is(err, errDailyAlreadyClaimed) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Tu as déjà pris ta récompense aujourd'hui. Reviens demain !"})
	}
	if err != nil {
		fmt.Printf("[DAILY] claim failed for %s: %v\n", player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	fmt.Printf("[DAILY] player=%s day=%s granted=%s\n", player.ID, today, grantsText(toGrants(resp.Granted)))
	return c.JSON(http.StatusOK, resp)
}

// ClaimMonthlyRequest : POST /daily-rewards/month
type ClaimMonthlyRequest struct {
	Days int `json:"days"`
}

// ClaimMonthlyReward : POST /daily-rewards/month, prend un palier du carnet
// de bord du mois en cours (une seule fois par mois).
func ClaimMonthlyReward(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	var req ClaimMonthlyRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	var ms *economy.MonthlyMilestone
	for _, m := range economy.MonthlyMilestones() {
		if m.Days == req.Days {
			m := m
			ms = &m
		}
	}
	if ms == nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Ce palier n'existe pas"})
	}
	now := shopNow()
	var resp ClaimDailyRewardResponse
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		var p domain.Player
		if err := tx.First(&p, "id = ?", player.ID).Error; err != nil {
			return err
		}
		ex := loadDailyExtras(tx, p.ID, now)
		if ex.monthDays < ms.Days {
			return userErr("Encore %d jour(s) de connexion ce mois-ci pour ce palier", ms.Days-ex.monthDays)
		}
		claimID := monthClaimID(ms.Days)
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&domain.PlayerPeriodClaim{
			PlayerID: p.ID, Period: monthPeriod(economy.ParisMonth(now)), ClaimID: claimID, ClaimedAt: now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return userErr("Tu as déjà pris ce palier ce mois-ci")
		}
		if err := deliverGrants(tx, p.ID, ms.Grants); err != nil {
			return err
		}
		ex.claimed[claimID] = true
		resp.Granted = grantLines(ms.Grants)
		resp.Message = fmt.Sprintf("Palier %d jours récupéré ! C'est dans ton Sac.", ms.Days)
		resp.Daily = buildDailyRewards(&p, ex, now)
		return nil
	})
	var ue errUser
	if errors.As(err, &ue) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
	}
	if err != nil {
		fmt.Printf("[DAILY] monthly claim failed for %s: %v\n", player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	fmt.Printf("[DAILY] player=%s monthly=%d granted=%s\n", player.ID, ms.Days, grantsText(ms.Grants))
	return c.JSON(http.StatusOK, resp)
}

func toGrants(ls []GrantLine) []economy.Grant {
	out := make([]economy.Grant, 0, len(ls))
	for _, l := range ls {
		out = append(out, economy.Grant{Item: l.Item, Resource: l.Resource, Qty: l.Qty})
	}
	return out
}

// ---------------------------------------------------------------------
// Boutique
// ---------------------------------------------------------------------

// ShopPackDTO : une offre telle que le client l'affiche.
type ShopPackDTO struct {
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

// ShopResponse : GET /shop.
type ShopResponse struct {
	PriceLabel       string            `json:"price_label"`
	PaymentAvailable bool              `json:"payment_available"` // toujours faux pour l'instant
	IsAdmin          bool              `json:"is_admin"`
	Tabs             []economy.ShopTab `json:"tabs"`
	Packs            []ShopPackDTO     `json:"packs"`
	VipUntil         *time.Time        `json:"vip_until,omitempty"`
	PassPremiumUntil *time.Time        `json:"pass_premium_until,omitempty"`
}

// GetShop : GET /shop
func GetShop(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	var p domain.Player
	if err := repository.GetDB().First(&p, "id = ?", player.ID).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Joueur introuvable"})
	}
	now := time.Now()
	resp := ShopResponse{
		PriceLabel: economy.ShopPriceLabel(),
		IsAdmin:    p.IsAdmin,
		Tabs:       economy.ShopTabs(),
		Packs:      []ShopPackDTO{},
	}
	if p.VipUntil != nil && p.VipUntil.After(now) {
		resp.VipUntil = p.VipUntil
	}
	if p.PassPremiumUntil != nil && p.PassPremiumUntil.After(now) {
		resp.PassPremiumUntil = p.PassPremiumUntil
	}
	for _, pk := range economy.ShopPacks() {
		resp.Packs = append(resp.Packs, ShopPackDTO{
			ID: pk.ID, Tab: pk.Tab, Name: pk.Name, Description: pk.Description, Icon: pk.Icon,
			Grants: grantLines(pk.Grants), VipDays: pk.VipDays, PassDays: pk.PassDays, Preview: pk.Preview,
		})
	}
	return c.JSON(http.StatusOK, resp)
}

// deliverPack livre un pack à un joueur : contenu dans le Sac, jours de VIP
// ou de passe ajoutés, ligne dans le journal des cadeaux.
func deliverPack(tx *gorm.DB, from *domain.Player, to *domain.Player, pk economy.ShopPack, now time.Time) error {
	if err := deliverGrants(tx, to.ID, pk.Grants); err != nil {
		return err
	}
	upd := map[string]interface{}{}
	if pk.VipDays > 0 {
		upd["vip_until"] = economy.ExtendUntil(to.VipUntil, pk.VipDays, now)
	}
	if pk.PassDays > 0 {
		upd["pass_premium_until"] = economy.ExtendUntil(to.PassPremiumUntil, pk.PassDays, now)
	}
	if len(upd) > 0 {
		if err := tx.Model(&domain.Player{}).Where("id = ?", to.ID).UpdateColumns(upd).Error; err != nil {
			return err
		}
	}
	return tx.Create(&domain.ShopGift{
		ID: uuid.New(), FromID: from.ID, FromName: from.Username, ToID: to.ID, ToName: to.Username,
		PackID: pk.ID, CreatedAt: now,
	}).Error
}

// ShopBuyRequest : POST /shop/buy.
type ShopBuyRequest struct {
	PackID string `json:"pack_id"`
}

// ShopGiftRequest : POST /shop/gift.
type ShopGiftRequest struct {
	PackID string `json:"pack_id"`
	To     string `json:"to"` // pseudo du joueur
}

// ShopResult : réponse d'un achat ou d'un cadeau réussi.
type ShopResult struct {
	Message string      `json:"message"`
	Granted []GrantLine `json:"granted"`
}

// ShopBuy : POST /shop/buy. Joueur normal : paiement indisponible (402).
// Admin : le pack lui est donné gratuitement (pour tester).
func ShopBuy(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(ShopBuyRequest)
	if err := c.Bind(req); err != nil || req.PackID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	pk, ok := economy.GetShopPack(req.PackID)
	if !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Cette offre n'existe pas"})
	}
	if !player.IsAdmin {
		return c.JSON(http.StatusPaymentRequired, map[string]string{"error": msgPaymentUnavailable})
	}
	db := repository.GetDB()
	err := db.Transaction(func(tx *gorm.DB) error {
		var me domain.Player
		if err := tx.First(&me, "id = ?", player.ID).Error; err != nil {
			return err
		}
		return deliverPack(tx, &me, &me, pk, time.Now())
	})
	if err != nil {
		fmt.Printf("[SHOP] buy %s failed for %s: %v\n", pk.ID, player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	fmt.Printf("[SHOP] admin %s s'offre %s\n", player.Username, pk.ID)
	return c.JSON(http.StatusOK, ShopResult{Message: "« " + pk.Name + " » ajouté (admin, gratuit).", Granted: grantLines(pk.Grants)})
}

// ShopGift : POST /shop/gift. Joueur normal : paiement indisponible (402),
// après avoir vérifié que le joueur existe. Admin : le pack est livré
// gratuitement au joueur, qui reçoit un message dans l'onglet Annonces.
func ShopGift(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(ShopGiftRequest)
	if err := c.Bind(req); err != nil || req.PackID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	to := strings.TrimSpace(req.To)
	if to == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Choisis à qui offrir ce pack"})
	}
	pk, ok := economy.GetShopPack(req.PackID)
	if !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Cette offre n'existe pas"})
	}
	db := repository.GetDB()
	var target domain.Player
	if err := db.Where("LOWER(username) = LOWER(?)", to).First(&target).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Aucun joueur ne s'appelle « " + to + " »"})
	}
	if target.ID == player.ID {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Pour toi-même, utilise le bouton du prix"})
	}
	if !player.IsAdmin {
		return c.JSON(http.StatusPaymentRequired, map[string]string{"error": msgPaymentUnavailable})
	}
	now := time.Now()
	err := db.Transaction(func(tx *gorm.DB) error {
		var me domain.Player
		if err := tx.First(&me, "id = ?", player.ID).Error; err != nil {
			return err
		}
		return deliverPack(tx, &me, &target, pk, now)
	})
	if err != nil {
		fmt.Printf("[SHOP] gift %s -> %s failed: %v\n", pk.ID, target.Username, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	// Le message part après la livraison : un échec ici ne reprend pas le cadeau.
	fromID := player.ID
	body := player.Username + " t'offre : " + pk.Name + " !\n\nContenu : " + grantsText(pk.Grants) + "."
	if pk.VipDays > 0 {
		body += fmt.Sprintf("\nTu es VIP pendant %d jours de plus.", pk.VipDays)
	}
	if pk.PassDays > 0 {
		body += fmt.Sprintf("\nTon passe de combat premium est actif pendant %d jours de plus.", pk.PassDays)
	}
	body += "\n\nTout est déjà dans ton Sac. Bonne chasse !"
	if err := mail.Send(db, &domain.Mail{
		PlayerID: target.ID, Category: mail.CatAnnonce, Kind: "gift",
		FromID: &fromID, FromName: player.Username, Subject: "Un cadeau pour toi !", Body: body, CreatedAt: now.UTC(),
	}); err != nil {
		fmt.Printf("[SHOP] gift mail to %s failed: %v\n", target.Username, err)
	}
	fmt.Printf("[SHOP] admin %s offre %s à %s\n", player.Username, pk.ID, target.Username)
	return c.JSON(http.StatusOK, ShopResult{Message: "« " + pk.Name + " » offert à " + target.Username + " !", Granted: grantLines(pk.Grants)})
}

// ---------------------------------------------------------------------
// Tickets garantis
// ---------------------------------------------------------------------

// SummonGuaranteedRequest : POST /tavern/summon-guaranteed.
type SummonGuaranteedRequest struct {
	ItemID string `json:"item_id"`
}

var errNeedTavern = errors.New("tavern required")

// SummonGuaranteed : utilise un ticket garanti du Sac pour un recrutement de
// la rareté du ticket. Les compteurs de pitié des tirages normaux ne
// bougent pas. Même réponse que /tavern/summon-captain.
func SummonGuaranteed(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(SummonGuaranteedRequest)
	if err := c.Bind(req); err != nil || req.ItemID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	def, ok := economy.GetItemDef(req.ItemID)
	if !ok || def.Category != economy.ItemCategorySummonTicket || def.Summon == nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Ce n'est pas un ticket de recrutement garanti"})
	}
	db := repository.GetDB()
	var result dto.SummonResultDTO
	err := db.Transaction(func(tx *gorm.DB) error {
		var island domain.Island
		if err := tx.Preload("Buildings").First(&island, "player_id = ?", player.ID).Error; err != nil {
			return err
		}
		tavern := false
		for _, b := range island.Buildings {
			if b.Type == "Tavern" && b.Level >= 1 {
				tavern = true
			}
		}
		if !tavern {
			return errNeedTavern
		}
		if err := takeItems(tx, player.ID, map[string]int{def.ID: 1}); err != nil {
			return err
		}
		var err error
		result, err = summonRoll(tx, player.ID, domain.CaptainRarity(def.Summon.Rarity))
		return err
	})
	var ue errUser
	switch {
	case errors.As(err, &ue):
		return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
	case errors.Is(err, errNeedTavern):
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Taverne requise"})
	case err != nil:
		fmt.Printf("[TAVERN] summon-guaranteed %s failed for %s: %v\n", def.ID, player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	BumpQuestCounter(db, player.ID, economy.QuestCounterCaptainPulls, 1)
	fmt.Printf("[GACHA] player=%s guaranteed=%s rarity=%s template=%s duplicate=%v\n",
		player.ID, def.ID, result.Rarity, result.TemplateID, result.IsDuplicate)
	dup := 0
	if result.IsDuplicate {
		dup = 1
	}
	return c.JSON(http.StatusOK, map[string]interface{}{
		"results":              []dto.SummonResultDTO{result},
		"shards_total_granted": result.ShardsGranted,
		"duplicate_count":      dup,
		"item_id":              def.ID,
	})
}

// deName : « de Gaspard », « d'Ophélie » (élision devant une voyelle).
func deName(name string) string {
	if name != "" && strings.ContainsRune("AEIOUYÉÈÊÀÂÎÔÛaeiouyéèêàâîôûH", []rune(name)[0]) {
		return "d'" + name
	}
	return "de " + name
}
