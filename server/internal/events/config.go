// Package events : les événements PvE du serveur (configs/events.json).
//
// Le premier est le boss quotidien (« Capitaine des brumes ») : chaque jour à
// l'heure prévue, un boss commun à tous les joueurs apparaît sur la carte de
// la mer pour une durée limitée. Il ne rend pas les coups. Les flottes
// naviguent jusqu'à lui (état Chasing_PvE, comme une cible PvE normale) et
// l'attaquent à l'arrivée. Chaque joueur a un nombre d'attaques limité. À la
// fin, chaque participant reçoit la récompense du palier atteint (25, 50, 75
// ou 100 % des PV retirés) et le classement des dégâts dans sa messagerie.
//
// Tout passe par la base (tables event_instances et event_attempts), sous le
// verrou du monde : le moteur appelle Due/Run pendant son tick, les routes
// HTTP passent par world.Middleware. Une seule chose à la fois, donc deux
// attaques ne peuvent pas « tuer deux fois » le boss.
package events

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
)

// HPConfig : calcul des PV du boss.
//
//	PV = facteur x somme(dégâts estimés de la meilleure flotte de chaque joueur
//	     actif x attaques par joueur), au moins Floor.
//
// Le facteur s'ajuste tout seul d'un jour à l'autre : boss tué en moins de
// FastKillMinutes -> +Step ; boss raté sous FailBelowPct % -> -Step.
type HPConfig struct {
	FactorStart     float64 `json:"factor_start"`
	FactorMin       float64 `json:"factor_min"`
	FactorMax       float64 `json:"factor_max"`
	Step            float64 `json:"step"`
	FastKillMinutes int     `json:"fast_kill_minutes"`
	FailBelowPct    float64 `json:"fail_below_pct"`
	ActiveDays      int     `json:"active_days"`
	Floor           float64 `json:"floor"`
}

// TierConfig : un palier de récompense (pourcentage de PV retirés).
type TierConfig struct {
	Pct    int             `json:"pct"`
	Grants []economy.Grant `json:"grants"`
}

// WorldBossConfig : le boss quotidien.
type WorldBossConfig struct {
	Enabled               bool         `json:"enabled"`
	Name                  string       `json:"name"`
	Ship                  string       `json:"ship"`
	StartAt               string       `json:"start_at"`              // "12:00" (ancien réglage, un seul créneau)
	StartTimes            []string     `json:"start_times,omitempty"` // 13/12/2026 : plusieurs créneaux par jour ("12:00", "20:00")
	Timezone              string       `json:"timezone"`
	AnnounceMinutesBefore int          `json:"announce_minutes_before"`
	DurationMinutes       int          `json:"duration_minutes"`
	AttemptsPerPlayer     int          `json:"attempts_per_player"`
	SpawnRadius           float64      `json:"spawn_radius"`
	Morale                int          `json:"morale"`
	DamageReduction       float64      `json:"damage_reduction"`
	CrewRotation          []string     `json:"crew_rotation"`
	HP                    HPConfig     `json:"hp"`
	LeaderboardSize       int          `json:"leaderboard_size"`
	Tiers                 []TierConfig `json:"tiers"`

	// Capitaine du boss (07/12/2026) : duel avant chaque attaque
	// (captain_level 0 = pas de capitaine, pas de duel)
	CaptainRarity domain.CaptainRarity `json:"captain_rarity"`
	CaptainLevel  int                  `json:"captain_level"`
	CaptainGear   []string             `json:"captain_gear,omitempty"`
}

// Config : contenu de configs/events.json.
type Config struct {
	WorldBoss WorldBossConfig `json:"world_boss"`
}

func defaultConfig() Config {
	return Config{WorldBoss: WorldBossConfig{
		Enabled: true, Name: "Capitaine des brumes", Ship: "manowar",
		StartAt: "12:00", Timezone: "Europe/Paris", AnnounceMinutesBefore: 15,
		DurationMinutes: 60, AttemptsPerPlayer: 3, SpawnRadius: 600, Morale: 50,
		CaptainRarity: domain.RarityLegendary, CaptainLevel: 80,
		CaptainGear:  []string{"eq_common_weapon", "eq_common_necklace"},
		CrewRotation: []string{economy.CrewGunner, economy.CrewArcher, economy.CrewWarrior},
		HP: HPConfig{FactorStart: 0.6, FactorMin: 0.4, FactorMax: 1.0, Step: 0.1,
			FastKillMinutes: 30, FailBelowPct: 70, ActiveDays: 3, Floor: 20000},
		LeaderboardSize: 10,
		Tiers: []TierConfig{
			{Pct: 25, Grants: []economy.Grant{{Item: "crate_gold_1k", Qty: 1}}},
			{Pct: 50, Grants: []economy.Grant{{Item: "crate_gold_1k", Qty: 2}}},
			{Pct: 75, Grants: []economy.Grant{{Item: "crate_gold_1k", Qty: 3}}},
			{Pct: 100, Grants: []economy.Grant{{Resource: "tickets", Qty: 1}, {Item: "crate_gold_5k", Qty: 1}}},
		},
	}}
}

var (
	cfgMu sync.RWMutex
	cfg   = defaultConfig()
	loc   = time.FixedZone("CET", 3600)
)

// LoadConfig lit configs/events.json (fichier absent = valeurs par défaut).
func LoadConfig(path string) error {
	c := defaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Printf("[EVENTS] %s absent : valeurs par défaut\n", path)
			setConfig(c)
			return nil
		}
		return err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return fmt.Errorf("%s illisible : %w", path, err)
	}
	if err := validate(&c.WorldBoss); err != nil {
		return fmt.Errorf("%s : %w", path, err)
	}
	setConfig(c)
	return nil
}

func setConfig(c Config) {
	l, err := time.LoadLocation(c.WorldBoss.Timezone)
	cfgMu.Lock()
	defer cfgMu.Unlock()
	cfg = c
	if err == nil && l != nil {
		loc = l
	}
}

func validate(b *WorldBossConfig) error {
	if _, _, err := parseClock(b.StartAt); err != nil && len(b.StartTimes) == 0 {
		return err
	}
	for _, st := range b.StartTimes {
		if _, _, err := parseClock(st); err != nil {
			return err
		}
	}
	if b.DurationMinutes <= 0 || b.AttemptsPerPlayer <= 0 {
		return fmt.Errorf("world_boss : duration_minutes et attempts_per_player doivent être > 0")
	}
	if b.Ship == "" {
		b.Ship = "manowar"
	}
	if b.LeaderboardSize <= 0 {
		b.LeaderboardSize = 10
	}
	if b.CaptainLevel > 0 {
		if err := economy.ValidateNpcCaptain(b.CaptainRarity, b.CaptainGear); err != nil {
			return fmt.Errorf("world_boss : %v", err)
		}
	}
	for i := 1; i < len(b.Tiers); i++ {
		if b.Tiers[i].Pct <= b.Tiers[i-1].Pct {
			return fmt.Errorf("world_boss : les paliers doivent être croissants")
		}
	}
	for _, t := range b.Tiers {
		for _, g := range t.Grants {
			if g.Item != "" {
				if _, ok := economy.GetItemDef(g.Item); !ok && len(economy.ItemDefs()) > 0 {
					return fmt.Errorf("world_boss : objet inconnu %q", g.Item)
				}
			} else if g.Resource != "tickets" {
				return fmt.Errorf("world_boss : récompense inconnue (seuls les objets et les tickets sont permis)")
			}
		}
	}
	return nil
}

func parseClock(s string) (int, int, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("heure %q invalide (HH:MM attendu)", s)
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("heure %q invalide (HH:MM attendu)", s)
	}
	return h, m, nil
}

// BossConfig : copie des réglages du boss.
func BossConfig() WorldBossConfig {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfg.WorldBoss
}

func location() *time.Location {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return loc
}

// dayKey : le jour (AAAA-MM-JJ) dans le fuseau de l'événement.
func dayKey(t time.Time) string { return t.In(location()).Format("2006-01-02") }

// slot : un créneau d'apparition du boss (clé « AAAA-MM-JJ HH:MM »).
type slot struct {
	key        string
	start, end time.Time
}

// startTimes : les heures d'apparition (start_times, sinon start_at).
func startTimes(b WorldBossConfig) []string {
	if len(b.StartTimes) > 0 {
		return b.StartTimes
	}
	return []string{b.StartAt}
}

// slotsOn : les créneaux du jour de t, dans l'ordre.
func slotsOn(t time.Time, b WorldBossConfig) []slot {
	lt := t.In(location())
	var out []slot
	for _, st := range startTimes(b) {
		h, m, err := parseClock(st)
		if err != nil {
			continue
		}
		start := time.Date(lt.Year(), lt.Month(), lt.Day(), h, m, 0, 0, location())
		out = append(out, slot{key: start.Format("2006-01-02 15:04"), start: start,
			end: start.Add(time.Duration(b.DurationMinutes) * time.Minute)})
	}
	return out
}

// slotAt : le créneau qui contient t (ok = false hors créneau).
func slotAt(t time.Time, b WorldBossConfig) (slot, bool) {
	for _, s := range slotsOn(t, b) {
		if !t.Before(s.start) && t.Before(s.end) {
			return s, true
		}
	}
	return slot{}, false
}

// slotFor : début et fin du créneau en cours, sinon du premier du jour.
func slotFor(t time.Time, b WorldBossConfig) (time.Time, time.Time) {
	if s, ok := slotAt(t, b); ok {
		return s.start, s.end
	}
	ss := slotsOn(t, b)
	if len(ss) == 0 {
		return t, t
	}
	return ss[0].start, ss[0].end
}

// NextStart : prochaine apparition qui commence après t (celle en cours
// est donnée par le boss en mer, voir InfoFor).
func NextStart(t time.Time) time.Time {
	b := BossConfig()
	for d := 0; d < 3; d++ {
		for _, s := range slotsOn(t.AddDate(0, 0, d), b) {
			if t.Before(s.start) {
				return s.start
			}
		}
	}
	return time.Time{}
}

// NextStartLabel : « aujourd'hui à 20 h », « demain à 12 h » (heure de Paris).
func NextStartLabel(t time.Time) string {
	n := NextStart(t)
	if n.IsZero() {
		return ""
	}
	l := location()
	nl, tl := n.In(l), t.In(l)
	day := "aujourd'hui"
	if nl.Format("2006-01-02") != tl.Format("2006-01-02") {
		day = "demain"
		if nl.Format("2006-01-02") != tl.AddDate(0, 0, 1).Format("2006-01-02") {
			day = "le " + nl.Format("02/01")
		}
	}
	if nl.Minute() == 0 {
		return fmt.Sprintf("%s à %d h", day, nl.Hour())
	}
	return fmt.Sprintf("%s à %d h %02d", day, nl.Hour(), nl.Minute())
}

// StartTimesLabel : « 12 h et 20 h ».
func StartTimesLabel() string {
	var parts []string
	for _, st := range startTimes(BossConfig()) {
		h, m, err := parseClock(st)
		if err != nil {
			continue
		}
		if m == 0 {
			parts = append(parts, fmt.Sprintf("%d h", h))
		} else {
			parts = append(parts, fmt.Sprintf("%d h %02d", h, m))
		}
	}
	return strings.Join(parts, " et ")
}

// crewForDay : l'équipage du boss ce jour-là (tournante du triangle).
func crewForDay(t time.Time, b WorldBossConfig) string {
	if len(b.CrewRotation) == 0 {
		return ""
	}
	lt := t.In(location())
	days := int(time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
	return b.CrewRotation[days%len(b.CrewRotation)]
}

// tierReached : le plus haut palier atteint pour pct (0-100), ou nil.
func tierReached(pct float64, b WorldBossConfig) *TierConfig {
	var best *TierConfig
	for i := range b.Tiers {
		if pct+1e-9 >= float64(b.Tiers[i].Pct) {
			best = &b.Tiers[i]
		}
	}
	return best
}
