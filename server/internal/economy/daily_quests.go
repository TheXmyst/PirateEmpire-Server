package economy

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"sync"
	"time"
)

// =====================================================================
// Quêtes du jour et de la semaine (07/12/2026)
//
// Chaque jour (minuit, heure de Paris), le joueur reçoit DailyCount quêtes
// tirées dans la réserve (filtrée par l'Hôtel de Ville), plus la quête de
// connexion, toujours offerte. Une quête du jour terminée rapporte ses points
// d'activité tout de suite (pas de bouton) ; les points ouvrent les coffres
// d'activité. Les quêtes de la semaine (lundi -> dimanche) se réclament.
//
// La progression est comptée par période (jour, semaine) à partir des
// compteurs d'événements (paquet counters), voir api/handlers_daily_quests.go.
// =====================================================================

// Compteurs propres aux quêtes du jour (en plus de ceux des quêtes).
const (
	DailyCounterPveWins         = "pve_wins"         // victoires PvE
	DailyCounterBossAttacks     = "boss_attacks"     // attaques du boss
	DailyCounterBuildsStarted   = "builds_started"   // constructions / améliorations lancées
	DailyCounterResearchStarted = "research_started" // recherches lancées
	DailyCounterShipsStarted    = "ships_started"    // navires mis en chantier
	DailyCounterEquips          = "equips"           // pièces équipées
	DailyCounterEliteWins       = "elite_wins"       // élites battues (I, II ou III)
	DailyCounterElite3Wins      = "elite3_wins"      // Élites III battues
	// DailyCounterActivity : points d'activité de la semaine (calculé).
	DailyCounterActivity = "activity_points"
)

// knownDailyCounters : ce qu'une quête du jour ou de la semaine peut compter.
var knownDailyCounters = map[string]bool{
	DailyCounterPveWins: true, DailyCounterBossAttacks: true, DailyCounterBuildsStarted: true,
	DailyCounterResearchStarted: true, DailyCounterShipsStarted: true, DailyCounterEquips: true,
	QuestCounterCaptainPulls: true, QuestCounterMilitiaRecruited: true, QuestCounterFleetsSent: true,
	QuestCounterFleetsStationed: true, QuestCounterChatMessages: true, QuestCounterHarvested: true,
	QuestCounterSpeedupsUsed: true, QuestCounterForgeFusions: true, QuestCounterDuelsWon: true,
	QuestCounterHealSpeedups: true, QuestCounterRumLoads: true, QuestCounterBoostsUsed: true,
	QuestCounterLoginDays: true, DailyCounterEliteWins: true, DailyCounterElite3Wins: true,
}

// IsDailyCounter : ce compteur sert-il aux quêtes du jour ou de la semaine ?
func IsDailyCounter(name string) bool { return knownDailyCounters[name] }

// DailyQuestDef : une quête de la réserve du jour.
type DailyQuestDef struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Counter     string `json:"counter"`
	Count       int    `json:"count"`
	Points      int    `json:"points"`
	MinTownHall int    `json:"min_townhall,omitempty"`
}

// DailyLoginDef : la quête de connexion, offerte chaque jour.
type DailyLoginDef struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Points      int    `json:"points"`
}

// ActivityChest : un coffre d'activité (points à atteindre, table de butin).
type ActivityChest struct {
	Points int    `json:"points"`
	Loot   string `json:"loot"` // table de items.json (tranches d'HdV)
}

// WeeklyQuestDef : une quête de la semaine.
type WeeklyQuestDef struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Counter     string  `json:"counter"`
	Count       int     `json:"count"`
	Grants      []Grant `json:"grants"`
	PassXP      int     `json:"pass_xp"`
}

type dailyQuestFile struct {
	DailyCount int              `json:"daily_count"`
	Login      DailyLoginDef    `json:"login"`
	Pool       []DailyQuestDef  `json:"pool"`
	Chests     []ActivityChest  `json:"chests"`
	Weekly     []WeeklyQuestDef `json:"weekly"`
}

var (
	dailyQMu  sync.RWMutex
	dailyQCfg dailyQuestFile
)

// LoadDailyQuestConfig lit configs/daily_quests.json (après items.json).
func LoadDailyQuestConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read daily quest config: %w", err)
	}
	return LoadDailyQuestConfigData(data)
}

// LoadDailyQuestConfigData : comme LoadDailyQuestConfig, à partir du contenu.
func LoadDailyQuestConfigData(data []byte) error {
	var f dailyQuestFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("failed to parse daily quest config: %w", err)
	}
	if f.DailyCount <= 0 {
		return fmt.Errorf("daily_quests: daily_count must be > 0")
	}
	seen := map[string]bool{f.Login.ID: true}
	for _, q := range f.Pool {
		if q.ID == "" || seen[q.ID] {
			return fmt.Errorf("daily_quests: id vide ou en double %q", q.ID)
		}
		seen[q.ID] = true
		if !knownDailyCounters[q.Counter] || q.Count <= 0 || q.Points <= 0 {
			return fmt.Errorf("daily_quests: quête %q invalide (compteur %q)", q.ID, q.Counter)
		}
	}
	last := 0
	for _, c := range f.Chests {
		if c.Points <= last {
			return fmt.Errorf("daily_quests: les coffres doivent être croissants")
		}
		last = c.Points
		if _, err := OpenChest(c.Loot, 1, func(n float64) float64 { return 0 }); err != nil {
			return fmt.Errorf("daily_quests: coffre %d : %w", c.Points, err)
		}
	}
	for _, w := range f.Weekly {
		if w.ID == "" || seen[w.ID] {
			return fmt.Errorf("daily_quests: id vide ou en double %q", w.ID)
		}
		seen[w.ID] = true
		if (!knownDailyCounters[w.Counter] && w.Counter != DailyCounterActivity) || w.Count <= 0 {
			return fmt.Errorf("daily_quests: quête de la semaine %q invalide", w.ID)
		}
		if err := ValidateGrants(w.Grants); err != nil {
			return fmt.Errorf("daily_quests: %q : %w", w.ID, err)
		}
	}
	dailyQMu.Lock()
	dailyQCfg = f
	dailyQMu.Unlock()
	return nil
}

// DailyLogin renvoie la quête de connexion.
func DailyLogin() DailyLoginDef {
	dailyQMu.RLock()
	defer dailyQMu.RUnlock()
	return dailyQCfg.Login
}

// ActivityChests renvoie les coffres d'activité, dans l'ordre.
func ActivityChests() []ActivityChest {
	dailyQMu.RLock()
	defer dailyQMu.RUnlock()
	return append([]ActivityChest(nil), dailyQCfg.Chests...)
}

// WeeklyQuests renvoie les quêtes de la semaine.
func WeeklyQuests() []WeeklyQuestDef {
	dailyQMu.RLock()
	defer dailyQMu.RUnlock()
	return append([]WeeklyQuestDef(nil), dailyQCfg.Weekly...)
}

// GetDailyQuest renvoie une quête de la réserve.
func GetDailyQuest(id string) (DailyQuestDef, bool) {
	dailyQMu.RLock()
	defer dailyQMu.RUnlock()
	for _, q := range dailyQCfg.Pool {
		if q.ID == id {
			return q, true
		}
	}
	return DailyQuestDef{}, false
}

// PickDailyQuests tire les quêtes du jour d'un joueur : toujours les mêmes
// pour un même joueur et un même jour, jamais deux sur le même compteur.
func PickDailyQuests(playerID string, day string, townHall int) []string {
	dailyQMu.RLock()
	pool := append([]DailyQuestDef(nil), dailyQCfg.Pool...)
	n := dailyQCfg.DailyCount
	dailyQMu.RUnlock()

	var ok []DailyQuestDef
	for _, q := range pool {
		if townHall >= q.MinTownHall {
			ok = append(ok, q)
		}
	}
	h := fnv.New64a()
	h.Write([]byte(playerID + "|" + day))
	rng := rand.New(rand.NewSource(int64(h.Sum64())))
	rng.Shuffle(len(ok), func(i, j int) { ok[i], ok[j] = ok[j], ok[i] })
	used := map[string]bool{}
	var out []string
	for _, q := range ok {
		if len(out) >= n {
			break
		}
		if used[q.Counter] {
			continue
		}
		used[q.Counter] = true
		out = append(out, q.ID)
	}
	return out
}

// DayPeriod / WeekPeriod : clés des compteurs par période.
func DayPeriod(day string) string  { return "d:" + day }
func WeekPeriod(day string) string { return "w:" + weekStart(day) }

// WeekStart : le lundi (AAAA-MM-JJ) de la semaine d'un jour.
func WeekStart(day string) string { return weekStart(day) }

// WeekDays : les jours (AAAA-MM-JJ) de la semaine, du lundi à day compris.
func WeekDays(day string) []string {
	start, err := time.Parse("2006-01-02", weekStart(day))
	if err != nil {
		return []string{day}
	}
	var out []string
	for i := 0; i < 7; i++ {
		d := start.AddDate(0, 0, i).Format("2006-01-02")
		out = append(out, d)
		if d == day {
			break
		}
	}
	return out
}

// DailyPoints : points d'activité d'une journée, à partir des quêtes tirées
// et de l'avancement de chaque compteur ce jour-là (connexion comprise si le
// joueur est venu ce jour-là, ce qu'indique la présence des quêtes tirées).
func DailyPoints(picks []string, progress map[string]float64) int {
	pts := DailyLogin().Points
	for _, id := range picks {
		if q, ok := GetDailyQuest(id); ok && progress[q.Counter] >= float64(q.Count) {
			pts += q.Points
		}
	}
	return pts
}
