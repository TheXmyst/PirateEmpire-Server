package economy

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"strings"
	"sync"
)

// week_event.go : l'événement « Capitaine de la semaine » (13/12/2026).
// Chaque semaine, une liste d'objectifs tirée d'une réserve (configs/
// week_event.json) rapporte des fragments du capitaine de la semaine ; tous
// les objectifs accomplis donnent un gros bonus. Les objectifs « tous les
// jours » (kind days) rapportent le plus.

// Compteurs de l'événement (comptés par jour et par semaine comme les quêtes
// du jour, voir knownDailyCounters).
const (
	CounterWeekCptSeaWins     = "wc_sea_wins"     // combat en mer gagné avec le capitaine de la semaine dans la flotte
	CounterWeekCptEliteWins   = "wc_elite_wins"   // élite battue avec lui
	CounterWeekCptElite2Wins  = "wc_elite2_wins"  // Élite II ou III battue avec lui
	CounterElite2Wins         = "elite2_wins"     // Élite II ou III battue
	CounterWeekCptDuelsWon    = "wc_duels_won"    // duel gagné par lui
	CounterWeekCptBossAttacks = "wc_boss_attacks" // attaque du boss avec lui dans la flotte
	CounterWeekCptEquips      = "wc_equips"       // pièce équipée sur lui
	CounterWeekCptStarUps     = "wc_star_ups"     // étoile ou demi-étoile gagnée par lui
	CounterEventLogin         = "event_login"     // présence du jour (marquée par GET /week-event)
)

func init() {
	for _, c := range []string{CounterWeekCptSeaWins, CounterWeekCptEliteWins, CounterWeekCptElite2Wins,
		CounterElite2Wins, CounterWeekCptDuelsWon, CounterWeekCptBossAttacks, CounterWeekCptEquips,
		CounterWeekCptStarUps, CounterEventLogin} {
		knownDailyCounters[c] = true
	}
}

// WeekObjectiveDef : un objectif de la réserve.
type WeekObjectiveDef struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"` // "days" ou "total"
	Counter         string `json:"counter"`
	Count           int    `json:"count"`
	Shards          int    `json:"shards"`
	Title           string `json:"title"`
	FallbackCounter string `json:"fallback_counter,omitempty"`
	FallbackTitle   string `json:"fallback_title,omitempty"`
	FallbackCount   int    `json:"fallback_count,omitempty"`
}

// WeekEventBonus : la récompense quand tous les objectifs sont accomplis.
type WeekEventBonus struct {
	Shards int     `json:"shards"`
	Grants []Grant `json:"grants"`
}

// WeekEventConfig : contenu de configs/week_event.json.
type WeekEventConfig struct {
	DailyPicks    int                `json:"daily_picks"`
	OtherPicks    int                `json:"other_picks"`
	CompleteBonus WeekEventBonus     `json:"complete_bonus"`
	Objectives    []WeekObjectiveDef `json:"objectives"`
}

var (
	weekEventMu  sync.RWMutex
	weekEventCfg WeekEventConfig
)

// LoadWeekEventConfig lit configs/week_event.json (après items.json).
func LoadWeekEventConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("week_event: %w", err)
	}
	return LoadWeekEventConfigData(data)
}

// LoadWeekEventConfigData : comme LoadWeekEventConfig, à partir du contenu.
func LoadWeekEventConfigData(data []byte) error {
	var c WeekEventConfig
	if err := json.Unmarshal(data, &c); err != nil {
		return fmt.Errorf("week_event illisible : %w", err)
	}
	seen := map[string]bool{}
	days, others := 0, 0
	for _, o := range c.Objectives {
		if o.ID == "" || seen[o.ID] {
			return fmt.Errorf("week_event : id vide ou en double %q", o.ID)
		}
		seen[o.ID] = true
		if o.Kind != "days" && o.Kind != "total" {
			return fmt.Errorf("week_event : %q : kind doit valoir days ou total", o.ID)
		}
		if o.Kind == "days" && o.Count > 7 {
			return fmt.Errorf("week_event : %q : au plus 7 jours", o.ID)
		}
		if !knownDailyCounters[o.Counter] || o.Count <= 0 || o.Shards <= 0 || o.Title == "" {
			return fmt.Errorf("week_event : objectif %q invalide (compteur %q)", o.ID, o.Counter)
		}
		if o.FallbackCounter != "" && !knownDailyCounters[o.FallbackCounter] {
			return fmt.Errorf("week_event : %q : compteur de secours inconnu %q", o.ID, o.FallbackCounter)
		}
		if o.Kind == "days" {
			days++
		} else {
			others++
		}
	}
	if c.DailyPicks < 0 || c.OtherPicks < 0 || c.DailyPicks > days || c.OtherPicks > others || c.DailyPicks+c.OtherPicks == 0 {
		return fmt.Errorf("week_event : daily_picks / other_picks impossibles (%d jours, %d autres)", days, others)
	}
	if err := ValidateGrants(c.CompleteBonus.Grants); err != nil {
		return fmt.Errorf("week_event : bonus : %w", err)
	}
	weekEventMu.Lock()
	weekEventCfg = c
	weekEventMu.Unlock()
	return nil
}

// WeekEvent : les réglages de l'événement.
func WeekEvent() WeekEventConfig {
	weekEventMu.RLock()
	defer weekEventMu.RUnlock()
	return weekEventCfg
}

// PickWeekObjectives : les objectifs de la semaine (même tirage pour tous),
// les « tous les jours » d'abord, puis les autres, dans l'ordre de la réserve.
func PickWeekObjectives(weekStart string) []WeekObjectiveDef {
	c := WeekEvent()
	var days, others []WeekObjectiveDef
	for _, o := range c.Objectives {
		if o.Kind == "days" {
			days = append(days, o)
		} else {
			others = append(others, o)
		}
	}
	h := fnv.New64a()
	h.Write([]byte("week-event|" + weekStart))
	rng := rand.New(rand.NewSource(int64(h.Sum64())))
	pick := func(pool []WeekObjectiveDef, n int) []WeekObjectiveDef {
		idx := rng.Perm(len(pool))
		chosen := map[int]bool{}
		used := map[string]bool{}
		for _, i := range idx {
			if len(chosen) >= n {
				break
			}
			// Pas deux objectifs sur le même compteur la même semaine.
			ctr := strings.TrimPrefix(pool[i].Counter, "wc_")
			if used[ctr] {
				continue
			}
			used[ctr] = true
			chosen[i] = true
		}
		for _, i := range idx { // pas assez de compteurs différents : on complète
			if len(chosen) >= n {
				break
			}
			chosen[i] = true
		}
		var out []WeekObjectiveDef
		for i, o := range pool {
			if chosen[i] {
				out = append(out, o)
			}
		}
		return out
	}
	return append(pick(days, c.DailyPicks), pick(others, c.OtherPicks)...)
}

// WeekObjectiveFor : l'objectif tel que le joueur le voit. owns = il a le
// capitaine de la semaine ; sinon un objectif « avec lui » prend sa version
// de secours.
func WeekObjectiveFor(o WeekObjectiveDef, captainName string, owns bool) (title, counter string, count int) {
	title, counter, count = o.Title, o.Counter, o.Count
	if !owns && o.FallbackCounter != "" {
		counter = o.FallbackCounter
		if o.FallbackTitle != "" {
			title = o.FallbackTitle
		}
		if o.FallbackCount > 0 {
			count = o.FallbackCount
		}
	}
	return strings.ReplaceAll(title, "{cpt}", captainName), counter, count
}

// ShortCaptainName : « Ophélie « Dame Corail » » -> « Ophélie ».
func ShortCaptainName(name string) string {
	if i := strings.Index(name, " «"); i > 0 {
		return name[:i]
	}
	return name
}
