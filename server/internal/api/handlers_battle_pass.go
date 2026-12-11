package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// =====================================================================
// Passe de combat (07/12/2026), voir economy/battle_pass.go et docs/passe.md.
//
//   GET  /battle-pass        saison, XP, paliers et ce qui est déjà pris
//   POST /battle-pass/claim  prend tout ce qui est disponible
//
// L'XP n'est pas stockée : elle se recalcule depuis les quêtes du jour
// (tirages et compteurs gardés 60 jours) et les quêtes de la semaine
// réclamées pendant la saison. Les prises sont rangées dans
// player_period_claims, période « s:<saison> », « free:N », « premium:N »,
// « bonus:K ».
// =====================================================================

// PassTierDTO : un palier tel que le client l'affiche.
type PassTierDTO struct {
	Tier           int         `json:"tier"`
	Free           []GrantLine `json:"free"`
	Premium        []GrantLine `json:"premium"`
	Reached        bool        `json:"reached"`
	FreeClaimed    bool        `json:"free_claimed"`
	PremiumClaimed bool        `json:"premium_claimed"`
}

// BattlePassResponse : GET /battle-pass.
type BattlePassResponse struct {
	Season       int           `json:"season"`
	StartsOn     string        `json:"starts_on"`
	EndsOn       string        `json:"ends_on"`
	EndsAt       time.Time     `json:"ends_at"`
	XP           int           `json:"xp"`
	Tier         int           `json:"tier"`
	TierXP       int           `json:"tier_xp"`
	Premium      bool          `json:"premium"`
	PremiumUntil *time.Time    `json:"premium_until,omitempty"`
	Tiers        []PassTierDTO `json:"tiers"`
	BonusEvery   int           `json:"bonus_every,omitempty"`
	Bonus        []GrantLine   `json:"bonus,omitempty"`
	BonusEarned  int           `json:"bonus_earned"`
	BonusClaimed int           `json:"bonus_claimed"`
	Claimable    int           `json:"claimable"`
	// Après une prise :
	Granted []GrantLine `json:"granted,omitempty"`
	Message string      `json:"message,omitempty"`
}

type passState struct {
	season  economy.PassSeason
	xp      int
	premium bool
	until   *time.Time
	claims  map[string]bool
	th      int // niveau d'HdV : les caisses de ressources suivent la production (11/12/2026)
}

func passPremium(p *domain.Player, now time.Time) bool {
	return p != nil && p.PassPremiumUntil != nil && p.PassPremiumUntil.After(now)
}

// seasonXP : points d'activité des jours de la saison (jusqu'à aujourd'hui)
// + XP des quêtes de la semaine réclamées pendant la saison.
func seasonXP(db *gorm.DB, playerID uuid.UUID, s economy.PassSeason, today string) int {
	var days, periods []string
	weeks := map[string]bool{}
	for _, d := range s.Days {
		if d > today {
			break
		}
		days = append(days, d)
		periods = append(periods, economy.DayPeriod(d))
		weeks[economy.WeekPeriod(d)] = true
	}
	if len(days) == 0 {
		return 0
	}
	xp := 0
	counters := periodCounters(db, playerID, periods)
	var picks []domain.PlayerDailyPicks
	db.Where("player_id = ? AND day IN ?", playerID, days).Find(&picks)
	for _, p := range picks {
		xp += economy.DailyPoints(p.Quests, counters[economy.DayPeriod(p.Day)])
	}
	weekList := make([]string, 0, len(weeks))
	for w := range weeks {
		weekList = append(weekList, w)
	}
	passXP := map[string]int{}
	for _, w := range economy.WeeklyQuests() {
		passXP["weekly:"+w.ID] = w.PassXP
	}
	var claims []domain.PlayerPeriodClaim
	db.Where("player_id = ? AND period IN ? AND claim_id LIKE 'weekly:%'", playerID, weekList).Find(&claims)
	for _, c := range claims {
		xp += passXP[c.ClaimID]
	}
	return xp
}

func loadPassState(db *gorm.DB, p *domain.Player, now time.Time) (*passState, error) {
	// Relève les quêtes du jour (tirage, récolte) pour que l'XP soit à jour.
	if _, err := loadDailyState(db, p.ID, now); err != nil {
		return nil, err
	}
	today := economy.ParisDay(now)
	st := &passState{season: economy.PassSeasonFor(today), premium: passPremium(p, now), claims: map[string]bool{}}
	st.th = playerTownHall(db, p.ID)
	if st.premium {
		st.until = p.PassPremiumUntil
	}
	st.xp = seasonXP(db, p.ID, st.season, today)
	var claims []domain.PlayerPeriodClaim
	db.Where("player_id = ? AND period = ?", p.ID, economy.SeasonPeriod(st.season.Number)).Find(&claims)
	for _, c := range claims {
		st.claims[c.ClaimID] = true
	}
	return st, nil
}

// pending : ce qui peut être pris maintenant (identifiants et objets).
func (st *passState) pending() ([]string, []economy.Grant) {
	var ids []string
	var gs []economy.Grant
	reached := economy.PassTierFor(st.xp)
	for _, t := range economy.PassTiers() {
		if t.Tier > reached {
			break
		}
		if id := fmt.Sprintf("free:%d", t.Tier); !st.claims[id] && len(t.Free) > 0 {
			ids, gs = append(ids, id), append(gs, economy.ScaleResourceGrants(t.Free, st.th)...)
		}
		if id := fmt.Sprintf("premium:%d", t.Tier); st.premium && !st.claims[id] && len(t.Premium) > 0 {
			ids, gs = append(ids, id), append(gs, economy.ScaleResourceGrants(t.Premium, st.th)...)
		}
	}
	b := economy.PassBonusDef()
	for k := 1; k <= economy.PassBonusEarned(st.xp); k++ {
		if id := fmt.Sprintf("bonus:%d", k); !st.claims[id] {
			ids, gs = append(ids, id), append(gs, b.Grants...)
		}
	}
	return ids, gs
}

func (st *passState) response() BattlePassResponse {
	s := st.season
	end, _ := time.Parse("2006-01-02", s.End)
	resp := BattlePassResponse{
		Season: s.Number, StartsOn: s.Start, EndsOn: s.End,
		EndsAt: economy.NextParisMidnight(end.Add(12 * time.Hour)),
		XP:     st.xp, Tier: economy.PassTierFor(st.xp), TierXP: economy.PassTierXP(),
		Premium: st.premium, PremiumUntil: st.until,
	}
	for _, t := range economy.PassTiers() {
		resp.Tiers = append(resp.Tiers, PassTierDTO{
			Tier: t.Tier, Free: grantLines(economy.ScaleResourceGrants(t.Free, st.th)), Premium: grantLines(economy.ScaleResourceGrants(t.Premium, st.th)),
			Reached:     t.Tier <= resp.Tier,
			FreeClaimed: st.claims[fmt.Sprintf("free:%d", t.Tier)], PremiumClaimed: st.claims[fmt.Sprintf("premium:%d", t.Tier)],
		})
	}
	b := economy.PassBonusDef()
	if b.Every > 0 {
		resp.BonusEvery, resp.Bonus = b.Every, grantLines(b.Grants)
		resp.BonusEarned = economy.PassBonusEarned(st.xp)
		for id := range st.claims {
			if strings.HasPrefix(id, "bonus:") {
				resp.BonusClaimed++
			}
		}
	}
	ids, _ := st.pending()
	resp.Claimable = len(ids)
	return resp
}

// GetBattlePass : GET /battle-pass
func GetBattlePass(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	db := repository.GetDB()
	var p domain.Player
	if err := db.First(&p, "id = ?", player.ID).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Joueur introuvable"})
	}
	st, err := loadPassState(db, &p, dailyNow())
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}
	return c.JSON(http.StatusOK, st.response())
}

// ClaimBattlePass : POST /battle-pass/claim, prend tous les paliers atteints
// (gratuits, premium si actif) et les coffres bonus pas encore pris.
func ClaimBattlePass(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	now := dailyNow()
	var resp BattlePassResponse
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		var p domain.Player
		if err := tx.First(&p, "id = ?", player.ID).Error; err != nil {
			return err
		}
		st, err := loadPassState(tx, &p, now)
		if err != nil {
			return err
		}
		ids, _ := st.pending()
		if len(ids) == 0 {
			return userErr("Rien à récupérer pour l'instant : gagne de l'XP avec les quêtes du jour et de la semaine !")
		}
		period := economy.SeasonPeriod(st.season.Number)
		var grants []economy.Grant
		tiers := economy.PassTiers()
		bonus := economy.PassBonusDef()
		for _, id := range ids {
			// La ligne unique (joueur, période, prise) empêche un double clic
			// de prendre deux fois.
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&domain.PlayerPeriodClaim{
				PlayerID: p.ID, Period: period, ClaimID: id, ClaimedAt: now})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				continue
			}
			st.claims[id] = true
			var track string
			var n int
			fmt.Sscanf(strings.Replace(id, ":", " ", 1), "%s %d", &track, &n)
			switch {
			case track == "free" && n >= 1 && n <= len(tiers):
				grants = append(grants, tiers[n-1].Free...)
			case track == "premium" && n >= 1 && n <= len(tiers):
				grants = append(grants, tiers[n-1].Premium...)
			case track == "bonus":
				grants = append(grants, bonus.Grants...)
			}
		}
		if len(grants) == 0 {
			return userErr("Déjà récupéré")
		}
		grants = economy.MergeGrants(grants)
		if err := deliverGrants(tx, p.ID, grants); err != nil {
			return err
		}
		resp = st.response()
		resp.Granted = grantLines(grants)
		resp.Message = "C'est dans ton Sac !"
		return nil
	})
	var ue errUser
	if errors.As(err, &ue) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
	}
	if err != nil {
		fmt.Printf("[PASS] claim failed for %s: %v\n", player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	fmt.Printf("[PASS] player=%s granted=%s\n", player.ID, grantsText(toGrants(resp.Granted)))
	return c.JSON(http.StatusOK, resp)
}
