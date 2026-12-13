package api

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/events"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// handlers_week_event.go : le menu Événements (13/12/2026).
//   GET  /week-event        → objectifs du capitaine de la semaine + boss
//   POST /week-event/claim  → {"objective": "d_login"} ou {"bonus": true}
//
// Les objectifs lisent les compteurs du jour et de la semaine
// (player_period_counters, voir handlers_daily_quests.go). Les récompenses
// sont réclamées une fois par semaine (player_period_claims, « event:id »).

// WeekObjectiveStatus : un objectif tel que le client l'affiche.
type WeekObjectiveStatus struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Kind     string  `json:"kind"` // "days" ou "total"
	Progress float64 `json:"progress"`
	Target   float64 `json:"target"`
	Done     bool    `json:"done"`
	Claimed  bool    `json:"claimed"`
	Shards   int     `json:"shards"`
	Days     []bool  `json:"days,omitempty"` // kind days : lundi..dimanche, jour compté ou non
}

// WeekEventBonusStatus : la récompense de la semaine complète.
type WeekEventBonusStatus struct {
	Shards  int         `json:"shards"`
	Items   []GrantLine `json:"items"`
	Ready   bool        `json:"ready"`
	Claimed bool        `json:"claimed"`
}

// BossEventTier : un palier de récompense du boss.
type BossEventTier struct {
	Pct    int         `json:"pct"`
	Grants []GrantLine `json:"grants"`
}

// BossEventStatus : le boss vu depuis le menu Événements.
type BossEventStatus struct {
	Name        string          `json:"name"`
	TimesLabel  string          `json:"times_label"` // « 12 h et 20 h »
	DurationMin int             `json:"duration_minutes"`
	NextStart   time.Time       `json:"next_start"`
	NextLabel   string          `json:"next_label"` // « aujourd'hui à 20 h »
	Attempts    int             `json:"attempts_per_spawn"`
	Tiers       []BossEventTier `json:"tiers"`
	Live        any             `json:"live,omitempty"` // dto.BossInfoDTO si le boss est en mer
}

// WeekEventResponse : ce que reçoit le client.
type WeekEventResponse struct {
	TemplateID string                `json:"template_id"`
	Name       string                `json:"name"`
	ShortName  string                `json:"short_name"`
	Rarity     string                `json:"rarity"`
	Owns       bool                  `json:"owns"`
	EndsAt     time.Time             `json:"ends_at"`
	DayIndex   int                   `json:"day_index"` // 0 = lundi
	Objectives []WeekObjectiveStatus `json:"objectives"`
	DoneCount  int                   `json:"done_count"`
	Bonus      WeekEventBonusStatus  `json:"bonus"`
	Claimable  int                   `json:"claimable"`
	Boss       BossEventStatus       `json:"boss"`
	Granted    []GrantLine           `json:"granted,omitempty"`
	Message    string                `json:"message,omitempty"`
}

// WeekEventClaimRequest : un objectif ou le bonus.
type WeekEventClaimRequest struct {
	Objective string `json:"objective"`
	Bonus     bool   `json:"bonus"`
}

type weekEventState struct {
	day      string
	week     economy.CaptainTemplate
	owns     bool
	byDay    map[string]map[string]float64 // compteurs par jour de la semaine
	weekCtr  map[string]float64
	claims   map[string]bool
	days     []string
	weekP    string
	playerID uuid.UUID
	islandID uuid.UUID
}

func loadWeekEventState(db *gorm.DB, playerID uuid.UUID, now time.Time) *weekEventState {
	st := &weekEventState{day: economy.ParisDay(now), playerID: playerID, claims: map[string]bool{}}
	st.week, _ = economy.WeekCaptainFor(playerID, now)
	var n int64
	db.Model(&domain.Captain{}).Where("player_id = ? AND template_id = ?", playerID, st.week.TemplateID).Count(&n)
	st.owns = n > 0
	var island domain.Island
	if db.Select("id").Where("player_id = ?", playerID).First(&island).Error == nil {
		st.islandID = island.ID
	}
	st.days = economy.WeekDays(st.day)
	st.weekP = economy.WeekPeriod(st.day)
	periods := []string{st.weekP}
	for _, d := range st.days {
		periods = append(periods, economy.DayPeriod(d))
	}
	all := periodCounters(db, playerID, periods)
	st.weekCtr = all[st.weekP]
	st.byDay = map[string]map[string]float64{}
	for _, d := range st.days {
		st.byDay[d] = all[economy.DayPeriod(d)]
	}
	var claims []domain.PlayerPeriodClaim
	db.Where("player_id = ? AND period = ?", playerID, st.weekP).Find(&claims)
	for _, c := range claims {
		st.claims[c.ClaimID] = true
	}
	return st
}

// objectives : les objectifs de la semaine avec la progression du joueur.
func (st *weekEventState) objectives() []WeekObjectiveStatus {
	var out []WeekObjectiveStatus
	short := economy.ShortCaptainName(st.week.Name)
	for _, o := range economy.PickWeekObjectives(economy.WeekStart(st.day)) {
		title, counter, count := economy.WeekObjectiveFor(o, short, st.owns)
		s := WeekObjectiveStatus{ID: o.ID, Title: title, Kind: o.Kind, Target: float64(count),
			Shards: o.Shards, Claimed: st.claims["event:"+o.ID]}
		if o.Kind == "days" {
			s.Days = make([]bool, 7)
			for i, d := range st.days {
				if st.byDay[d][counter] >= 1 {
					s.Days[i] = true
					s.Progress++
				}
			}
		} else {
			s.Progress = st.weekCtr[counter]
		}
		s.Done = s.Progress >= s.Target
		s.Progress = minF(s.Progress, s.Target)
		out = append(out, s)
	}
	return out
}

func weekEventBonusGrants(cfg economy.WeekEventConfig) []economy.Grant {
	gs := append([]economy.Grant{}, cfg.CompleteBonus.Grants...)
	if cfg.CompleteBonus.Shards > 0 {
		gs = append(gs, economy.Grant{Resource: economy.GrantWeekShards, Qty: float64(cfg.CompleteBonus.Shards)})
	}
	return gs
}

func (st *weekEventState) response(db *gorm.DB, now time.Time) WeekEventResponse {
	_, _, end := economy.AscensionWeek(now)
	r := WeekEventResponse{
		TemplateID: st.week.TemplateID, Name: st.week.Name, ShortName: economy.ShortCaptainName(st.week.Name),
		Rarity: string(st.week.Rarity), Owns: st.owns, EndsAt: end, DayIndex: len(st.days) - 1,
		Objectives: st.objectives(),
	}
	for _, o := range r.Objectives {
		if o.Done {
			r.DoneCount++
			if !o.Claimed {
				r.Claimable++
			}
		}
	}
	cfg := economy.WeekEvent()
	r.Bonus = WeekEventBonusStatus{Shards: cfg.CompleteBonus.Shards, Items: grantLines(cfg.CompleteBonus.Grants),
		Claimed: st.claims["event:bonus"]}
	r.Bonus.Ready = len(r.Objectives) > 0 && r.DoneCount == len(r.Objectives) && !r.Bonus.Claimed
	if r.Bonus.Ready {
		r.Claimable++
	}

	b := events.BossConfig()
	r.Boss = BossEventStatus{Name: b.Name, TimesLabel: events.StartTimesLabel(), DurationMin: b.DurationMinutes,
		NextStart: events.NextStart(now), NextLabel: events.NextStartLabel(now), Attempts: b.AttemptsPerPlayer}
	for _, t := range b.Tiers {
		r.Boss.Tiers = append(r.Boss.Tiers, BossEventTier{Pct: t.Pct, Grants: grantLines(t.Grants)})
	}
	if st.islandID != uuid.Nil {
		if info := events.InfoFor(db, st.playerID, st.islandID); info != nil {
			r.Boss.Live = info
		}
	}
	return r
}

// markEventLogin : le joueur est passé aujourd'hui (objectif « 7 jours »).
func markEventLogin(db *gorm.DB, playerID uuid.UUID, now time.Time) {
	day := economy.ParisDay(now)
	row := domain.PlayerPeriodCounter{PlayerID: playerID, Period: economy.DayPeriod(day), Counter: economy.CounterEventLogin, Value: 1}
	db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
}

// GetWeekEvent : GET /week-event
func GetWeekEvent(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	db := repository.GetDB()
	now := dailyNow()
	markEventLogin(db, player.ID, now)
	st := loadWeekEventState(db, player.ID, now)
	return c.JSON(http.StatusOK, st.response(db, now))
}

// ClaimWeekEvent : POST /week-event/claim
func ClaimWeekEvent(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(WeekEventClaimRequest)
	if err := c.Bind(req); err != nil || (req.Objective == "" && !req.Bonus) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	now := dailyNow()
	db := repository.GetDB()
	var resp WeekEventResponse
	err := db.Transaction(func(tx *gorm.DB) error {
		st := loadWeekEventState(tx, player.ID, now)
		objs := st.objectives()
		var claimID string
		var grants []economy.Grant
		if req.Bonus {
			for _, o := range objs {
				if !o.Done {
					return userErr("Accomplis tous les objectifs de la semaine pour ouvrir le coffre")
				}
			}
			if len(objs) == 0 {
				return userErr("Pas d'événement cette semaine")
			}
			claimID, grants = "event:bonus", weekEventBonusGrants(economy.WeekEvent())
		} else {
			var found *WeekObjectiveStatus
			for i := range objs {
				if objs[i].ID == req.Objective {
					found = &objs[i]
				}
			}
			if found == nil {
				return userErr("Cet objectif n'est pas dans l'événement de cette semaine")
			}
			if !found.Done {
				return userErr("Cet objectif n'est pas encore accompli")
			}
			claimID = "event:" + found.ID
			grants = []economy.Grant{{Resource: economy.GrantWeekShards, Qty: float64(found.Shards)}}
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&domain.PlayerPeriodClaim{
			PlayerID: player.ID, Period: st.weekP, ClaimID: claimID, ClaimedAt: now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return userErr("Tu as déjà pris cette récompense")
		}
		if err := deliverGrants(tx, player.ID, grants); err != nil {
			return err
		}
		if err := deliverWeekShards(tx, player.ID, grants, st.week); err != nil {
			return err
		}
		st.claims[claimID] = true
		resp = st.response(tx, now)
		resp.Granted = grantLinesFor(grants, st.week)
		resp.Message = "Récompense prise !"
		return nil
	})
	var ue errUser
	if errors.As(err, &ue) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
	}
	if err != nil {
		fmt.Printf("[WEEK_EVENT] claim failed for %s: %v\n", player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	fmt.Printf("[WEEK_EVENT] player=%s claim objective=%q bonus=%v\n", player.ID, req.Objective, req.Bonus)
	return c.JSON(http.StatusOK, resp)
}
