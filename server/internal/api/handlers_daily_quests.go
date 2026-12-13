package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/counters"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// handlers_daily_quests.go : quêtes du jour et de la semaine (07/12/2026).
//   GET  /daily-quests        → quêtes du jour, coffres d'activité, quêtes de la semaine
//   POST /daily-quests/claim  → {"chest": 40} ou {"weekly": "w_pve_25"}
//
// Les événements sont comptés par jour et par semaine (heure de Paris) dans
// player_period_counters, grâce au hook enregistré ci-dessous sur le paquet
// counters. La récolte sur les spots, comptée par le moteur, se mesure à part :
// récolte totale du joueur moins sa valeur à la première ouverture du jour.

// dailyNow : l'heure utilisée pour les périodes (remplacée dans les tests).
var dailyNow = time.Now

func init() {
	counters.OnAdd(recordPeriodCounter)
}

// recordPeriodCounter : ajoute un événement au compteur du jour et de la semaine.
func recordPeriodCounter(db *gorm.DB, playerID uuid.UUID, name string, n float64) {
	if !economy.IsDailyCounter(name) {
		return
	}
	day := economy.ParisDay(dailyNow())
	for _, period := range []string{economy.DayPeriod(day), economy.WeekPeriod(day)} {
		row := domain.PlayerPeriodCounter{PlayerID: playerID, Period: period, Counter: name, Value: n}
		err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "player_id"}, {Name: "period"}, {Name: "counter"}},
			DoUpdates: clause.Assignments(map[string]interface{}{"value": gorm.Expr("value + ?", n)}),
		}).Create(&row).Error
		if err != nil {
			fmt.Printf("[DAILY_QUESTS] %s %s not updated for %s: %v\n", period, name, playerID, err)
		}
	}
}

// DailyQuestStatus : une quête du jour ou de la semaine telle que le client
// l'affiche (même forme que les quêtes du journal, plus les points).
type DailyQuestStatus struct {
	ID          string              `json:"id"`
	Family      string              `json:"family"` // "daily" ou "weekly"
	Title       string              `json:"title"`
	Description string              `json:"description"`
	Progress    float64             `json:"progress"`
	Target      float64             `json:"target"`
	Done        bool                `json:"done"`
	Claimed     bool                `json:"claimed,omitempty"`
	Points      int                 `json:"points,omitempty"`
	PassXP      int                 `json:"pass_xp,omitempty"`
	Reward      economy.QuestReward `json:"reward"`
}

// ActivityChestStatus : un coffre d'activité du jour.
type ActivityChestStatus struct {
	Points  int         `json:"points"`
	Claimed bool        `json:"claimed"`
	Ready   bool        `json:"ready"`
	Preview []GrantLine `json:"preview"`
}

// DailyQuestsResponse : ce que reçoit le client.
type DailyQuestsResponse struct {
	Day        string                `json:"day"`
	Daily      []DailyQuestStatus    `json:"daily"`
	Points     int                   `json:"points"`
	MaxPoints  int                   `json:"max_points"`
	Chests     []ActivityChestStatus `json:"chests"`
	Weekly     []DailyQuestStatus    `json:"weekly"`
	WeekPoints int                   `json:"week_points"`
	ResetsAt   time.Time             `json:"resets_at"`
	WeekEndsAt time.Time             `json:"week_ends_at"`
	Claimable  int                   `json:"claimable"`
	// Après une réclamation :
	Granted []GrantLine `json:"granted,omitempty"`
	Message string      `json:"message,omitempty"`
}

// ClaimDailyQuestRequest : un coffre (points) ou une quête de la semaine.
type ClaimDailyQuestRequest struct {
	Chest  int    `json:"chest"`
	Weekly string `json:"weekly"`
}

type dailyState struct {
	day      string
	th       int
	picks    domain.PlayerDailyPicks
	today    map[string]float64            // compteurs du jour
	week     map[string]float64            // compteurs de la semaine
	byDay    map[string]map[string]float64 // compteurs des jours passés de la semaine
	picksDay map[string][]string           // quêtes tirées des jours de la semaine
	claims   map[string]bool               // "d:jour|chest:40", "w:lundi|weekly:id"
	weekCpt  economy.CaptainTemplate       // capitaine de la semaine (récompenses week_shards)
}

func periodCounters(db *gorm.DB, playerID uuid.UUID, periods []string) map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	var rows []domain.PlayerPeriodCounter
	db.Where("player_id = ? AND period IN ?", playerID, periods).Find(&rows)
	for _, r := range rows {
		if out[r.Period] == nil {
			out[r.Period] = map[string]float64{}
		}
		out[r.Period][r.Counter] = r.Value
	}
	return out
}

// loadDailyState : quêtes tirées (créées à la première ouverture du jour),
// compteurs du jour et de la semaine, récompenses déjà prises.
func loadDailyState(db *gorm.DB, playerID uuid.UUID, now time.Time) (*dailyState, error) {
	var island domain.Island
	if err := db.Preload("Buildings").Preload("Player").First(&island, "player_id = ?", playerID).Error; err != nil {
		return nil, err
	}
	st := &dailyState{day: economy.ParisDay(now), th: economy.TownHallLevel(&island), claims: map[string]bool{}}
	st.weekCpt, _ = economy.WeekCaptainFor(playerID, now)

	err := db.Where("player_id = ? AND day = ?", playerID, st.day).First(&st.picks).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		st.picks = domain.PlayerDailyPicks{
			PlayerID: playerID, Day: st.day,
			Quests:      economy.PickDailyQuests(playerID.String(), st.day, st.th),
			HarvestBase: island.Player.QuestHarvested,
		}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&st.picks).Error; err != nil {
			return nil, err
		}
		// Un double appel simultané : on relit celle qui a gagné.
		db.Where("player_id = ? AND day = ?", playerID, st.day).First(&st.picks)
		// Ménage : on ne garde que 60 jours d'historique.
		old := economy.ParisDay(now.AddDate(0, 0, -60))
		db.Where("player_id = ? AND day < ?", playerID, old).Delete(&domain.PlayerDailyPicks{})
		db.Where("player_id = ? AND period < ? AND period LIKE 'd:%'", playerID, "d:"+old).Delete(&domain.PlayerPeriodCounter{})
		db.Where("player_id = ? AND period < ? AND period LIKE 'w:%'", playerID, "w:"+old).Delete(&domain.PlayerPeriodCounter{})
	} else if err != nil {
		return nil, err
	}

	// Récolte du jour : relevée ici, gardée comme compteur du jour.
	if h := island.Player.QuestHarvested - st.picks.HarvestBase; h > 0 {
		row := domain.PlayerPeriodCounter{PlayerID: playerID, Period: economy.DayPeriod(st.day), Counter: economy.QuestCounterHarvested, Value: h}
		db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "player_id"}, {Name: "period"}, {Name: "counter"}},
			DoUpdates: clause.Assignments(map[string]interface{}{"value": h}),
		}).Create(&row)
	}

	days := economy.WeekDays(st.day)
	periods := []string{economy.WeekPeriod(st.day)}
	for _, d := range days {
		periods = append(periods, economy.DayPeriod(d))
	}
	all := periodCounters(db, playerID, periods)
	st.today = all[economy.DayPeriod(st.day)]
	if st.today == nil {
		st.today = map[string]float64{}
	}
	st.week = all[economy.WeekPeriod(st.day)]
	if st.week == nil {
		st.week = map[string]float64{}
	}
	st.byDay = map[string]map[string]float64{}
	for _, d := range days {
		st.byDay[d] = all[economy.DayPeriod(d)]
	}
	var picks []domain.PlayerDailyPicks
	db.Where("player_id = ? AND day IN ?", playerID, days).Find(&picks)
	st.picksDay = map[string][]string{}
	for _, p := range picks {
		st.picksDay[p.Day] = p.Quests
	}
	st.picksDay[st.day] = st.picks.Quests

	var claims []domain.PlayerPeriodClaim
	db.Where("player_id = ? AND period IN ?", playerID, []string{economy.DayPeriod(st.day), economy.WeekPeriod(st.day)}).Find(&claims)
	for _, c := range claims {
		st.claims[c.Period+"|"+c.ClaimID] = true
	}
	return st, nil
}

func (st *dailyState) points() int {
	return economy.DailyPoints(st.picks.Quests, st.today)
}

// weekPoints : points d'activité de la semaine (jours où le joueur est venu).
func (st *dailyState) weekPoints() int {
	n := 0
	for d, picks := range st.picksDay {
		n += economy.DailyPoints(picks, st.byDay[d])
	}
	return n
}

func chestClaimID(points int) string { return fmt.Sprintf("chest:%d", points) }

func (st *dailyState) response(now time.Time) DailyQuestsResponse {
	resp := DailyQuestsResponse{Day: st.day, Points: st.points(), WeekPoints: st.weekPoints(),
		ResetsAt: economy.NextParisMidnight(now)}
	ws, _ := time.Parse("2006-01-02", economy.WeekStart(st.day))
	resp.WeekEndsAt = economy.NextParisMidnight(ws.AddDate(0, 0, 6).Add(12 * time.Hour))

	login := economy.DailyLogin()
	resp.Daily = append(resp.Daily, DailyQuestStatus{ID: login.ID, Family: "daily", Title: login.Title,
		Description: login.Description, Progress: 1, Target: 1, Done: true, Points: login.Points})
	resp.MaxPoints = login.Points
	for _, id := range st.picks.Quests {
		q, ok := economy.GetDailyQuest(id)
		if !ok {
			continue
		}
		p := st.today[q.Counter]
		resp.Daily = append(resp.Daily, DailyQuestStatus{ID: q.ID, Family: "daily", Title: q.Title,
			Description: q.Description, Progress: minF(p, float64(q.Count)), Target: float64(q.Count),
			Done: p >= float64(q.Count), Points: q.Points})
		resp.MaxPoints += q.Points
	}
	dayP := economy.DayPeriod(st.day)
	for _, c := range economy.ActivityChests() {
		// Aperçu : un tirage au hasard (accélérateur spécifique…) s'affiche
		// comme sa première possibilité.
		preview, _ := economy.OpenChest(c.Loot, st.th, func(n float64) float64 { return 0 })
		cs := ActivityChestStatus{Points: c.Points, Claimed: st.claims[dayP+"|"+chestClaimID(c.Points)],
			Preview: grantLines(preview)}
		cs.Ready = !cs.Claimed && resp.Points >= c.Points
		if cs.Ready {
			resp.Claimable++
		}
		resp.Chests = append(resp.Chests, cs)
	}
	weekP := economy.WeekPeriod(st.day)
	for _, w := range economy.WeeklyQuests() {
		p := st.week[w.Counter]
		if w.Counter == economy.DailyCounterActivity {
			p = float64(resp.WeekPoints)
		}
		ws := DailyQuestStatus{ID: w.ID, Family: "weekly", Title: w.Title, Description: w.Description,
			Progress: minF(p, float64(w.Count)), Target: float64(w.Count), Done: p >= float64(w.Count),
			Claimed: st.claims[weekP+"|weekly:"+w.ID], PassXP: w.PassXP, Reward: grantsReward(w.Grants, st.weekCpt)}
		if ws.Done && !ws.Claimed {
			resp.Claimable++
		}
		resp.Weekly = append(resp.Weekly, ws)
	}
	return resp
}

// grantsReward : une liste de récompenses sous la forme des quêtes du journal.
func grantsReward(gs []economy.Grant, week economy.CaptainTemplate) economy.QuestReward {
	var r economy.QuestReward
	for _, g := range gs {
		if g.Resource == "tickets" {
			r.Tickets += int(g.Qty)
		} else if g.Resource == economy.GrantWeekShards {
			r.Shards += int(g.Qty)
			r.ShardsName = week.Name
			r.ShardsTemplate = week.TemplateID
		} else if g.Item != "" {
			r.Items = append(r.Items, g)
		}
	}
	return r
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// GetDailyQuests : GET /daily-quests
func GetDailyQuests(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	now := dailyNow()
	st, err := loadDailyState(repository.GetDB(), player.ID, now)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}
	return c.JSON(http.StatusOK, st.response(now))
}

// ClaimDailyQuest : POST /daily-quests/claim
func ClaimDailyQuest(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(ClaimDailyQuestRequest)
	if err := c.Bind(req); err != nil || (req.Chest <= 0 && req.Weekly == "") {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	now := dailyNow()
	var resp DailyQuestsResponse
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		st, err := loadDailyState(tx, player.ID, now)
		if err != nil {
			return err
		}
		var period, claimID string
		var grants []economy.Grant
		if req.Chest > 0 {
			var chest *economy.ActivityChest
			for _, ch := range economy.ActivityChests() {
				if ch.Points == req.Chest {
					ch := ch
					chest = &ch
				}
			}
			if chest == nil {
				return userErr("Ce coffre n'existe pas")
			}
			if st.points() < chest.Points {
				return userErr("Il te faut %d points d'activité pour ce coffre (tu en as %d)", chest.Points, st.points())
			}
			period, claimID = economy.DayPeriod(st.day), chestClaimID(chest.Points)
			grants, err = economy.OpenChest(chest.Loot, st.th, rnd)
			if err != nil {
				return err
			}
		} else {
			var wq *economy.WeeklyQuestDef
			for _, w := range economy.WeeklyQuests() {
				if w.ID == req.Weekly {
					w := w
					wq = &w
				}
			}
			if wq == nil {
				return userErr("Cette quête n'existe pas")
			}
			p := st.week[wq.Counter]
			if wq.Counter == economy.DailyCounterActivity {
				p = float64(st.weekPoints())
			}
			if p < float64(wq.Count) {
				return userErr("Cette quête n'est pas encore terminée")
			}
			period, claimID = economy.WeekPeriod(st.day), "weekly:"+wq.ID
			grants = wq.Grants
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&domain.PlayerPeriodClaim{
			PlayerID: player.ID, Period: period, ClaimID: claimID, ClaimedAt: now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return userErr("Tu as déjà pris cette récompense")
		}
		if err := deliverGrants(tx, player.ID, grants); err != nil {
			return err
		}
		if err := deliverWeekShards(tx, player.ID, grants, st.weekCpt); err != nil {
			return err
		}
		st.claims[period+"|"+claimID] = true
		resp = st.response(now)
		resp.Granted = grantLinesFor(grants, st.weekCpt)
		resp.Message = "C'est dans ton Sac !"
		return nil
	})
	var ue errUser
	if errors.As(err, &ue) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
	}
	if err != nil {
		fmt.Printf("[DAILY_QUESTS] claim failed for %s: %v\n", player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	fmt.Printf("[DAILY_QUESTS] player=%s claim=%s\n", player.ID, strings.TrimSpace(fmt.Sprintf("%d %s", req.Chest, req.Weekly)))
	return c.JSON(http.StatusOK, resp)
}
