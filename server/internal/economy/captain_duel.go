package economy

// =============================================================================
//  DUEL DES CAPITAINES  (captain_duel.go)
// =============================================================================
//
// Avant une bataille de flottes, les deux amiraux s'affrontent en duel
// (au plus 5 manches). Chaque manche, chacun frappe une fois, le plus rapide
// en premier ; un capitaine à 0 PV est KO et le duel s'arrête. Score de A :
// 50 % + (part de PV restants de A − part de PV restants de B) / 2.
// Les seconds ajoutent 50 % de leurs stats (même règle que les talents).
// Un camp sans capitaine perd le duel d'office.
//
// Réglages : section "duel" de configs/captain_stats.json.
// =============================================================================

import (
	"math"
	"math/rand"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// DuelConfig : réglages du duel.
type DuelConfig struct {
	Rounds         int     `json:"rounds"`           // manches au plus
	DamageMult     float64 `json:"damage_mult"`      // dégâts = mult × Attaque × K / (K + Défense)
	DefenseK       float64 `json:"defense_k"`        // K ci-dessus
	RandomPct      float64 `json:"random_pct"`       // aléa des dégâts (±)
	CritMult       float64 `json:"crit_mult"`        // dégâts d'un critique
	CritDefIgnore  float64 `json:"crit_def_ignore"`  // part de la Défense ignorée par un critique
	MaxDodge       float64 `json:"max_dodge"`        // esquive maximale (le plus rapide)
	MaxDamageBonus float64 `json:"max_damage_bonus"` // bonus de dégâts de flotte pour un duel écrasant
}

func defaultDuelConfig() DuelConfig {
	return DuelConfig{Rounds: 5, DamageMult: 1.6, DefenseK: 200, RandomPct: 0.15, CritMult: 1.5,
		CritDefIgnore: 0.5, MaxDodge: 0.20, MaxDamageBonus: 0.25}
}

// GetDuelConfig : réglages actuels du duel.
func GetDuelConfig() DuelConfig {
	captainStatsMu.RLock()
	defer captainStatsMu.RUnlock()
	return captainStatsCfg.Duel
}

// DuelHit : un coup du duel.
type DuelHit struct {
	Attacker string `json:"attacker"` // "a" ou "b"
	Damage   int    `json:"damage"`
	Crit     bool   `json:"crit,omitempty"`
	Dodged   bool   `json:"dodged,omitempty"`
	HPAfter  int    `json:"hp_after"` // PV du capitaine touché après le coup
}

// DuelRound : une manche.
type DuelRound struct {
	Number int       `json:"number"`
	Hits   []DuelHit `json:"hits"`
}

// DuelResult : déroulé et score du duel (score du point de vue de A).
type DuelResult struct {
	NameA   string      `json:"name_a,omitempty"`
	NameB   string      `json:"name_b,omitempty"`
	StatsA  StatBlock   `json:"stats_a"`
	StatsB  StatBlock   `json:"stats_b"`
	HPLeftA int         `json:"hp_left_a"`
	HPLeftB int         `json:"hp_left_b"`
	Rounds  []DuelRound `json:"rounds,omitempty"`
	KO      string      `json:"ko,omitempty"` // "a" ou "b" : ce capitaine est tombé
	Score   float64     `json:"score"`        // 0..1 pour A
	// Bonus de dégâts de flotte gagnés grâce au duel (0.10 = +10 %).
	DamageBonusA float64 `json:"damage_bonus_a"`
	DamageBonusB float64 `json:"damage_bonus_b"`
	Note         string  `json:"note,omitempty"`
}

// DuelStats : stats de duel d'un amiral, avec 50 % des stats de ses seconds.
func DuelStats(c *domain.Captain) StatBlock {
	if c == nil {
		return StatBlock{}
	}
	s := ComputeCaptainStats(c).Total
	for i := range c.Seconds {
		o := ComputeCaptainStats(&c.Seconds[i]).Total
		s = s.Add(StatBlock{
			HP: int(float64(o.HP) * SecondShare), Atk: int(float64(o.Atk) * SecondShare),
			Def: int(float64(o.Def) * SecondShare), Spd: int(float64(o.Spd) * SecondShare),
			Crit: math.Floor(o.Crit*SecondShare*10) / 10,
		})
	}
	return s
}

// DuelDamageBonus : bonus de dégâts de flotte de A et B pour un score de A.
func DuelDamageBonus(score float64, cfg DuelConfig) (a, b float64) {
	if score > 0.5 {
		a = cfg.MaxDamageBonus * (2*score - 1)
	} else if score < 0.5 {
		b = cfg.MaxDamageBonus * (1 - 2*score)
	}
	return math.Round(a*1000) / 1000, math.Round(b*1000) / 1000
}

func captainName(c *domain.Captain) string {
	if c == nil {
		return ""
	}
	return c.Name
}

// RunCaptainDuel : duel entre les amiraux a et b (nil = pas de capitaine).
func RunCaptainDuel(a, b *domain.Captain, rng *rand.Rand) DuelResult {
	cfg := GetDuelConfig()
	res := DuelResult{NameA: captainName(a), NameB: captainName(b)}
	switch {
	case a == nil && b == nil:
		res.Score, res.Note = 0.5, "Aucun capitaine : pas de duel"
		return res
	case b == nil:
		res.StatsA, res.HPLeftA = DuelStats(a), DuelStats(a).HP
		res.Score, res.Note = 1, "L'adversaire n'a pas de capitaine"
		res.DamageBonusA, res.DamageBonusB = DuelDamageBonus(res.Score, cfg)
		return res
	case a == nil:
		res.StatsB, res.HPLeftB = DuelStats(b), DuelStats(b).HP
		res.Score, res.Note = 0, "Pas de capitaine : duel perdu d'office"
		res.DamageBonusA, res.DamageBonusB = DuelDamageBonus(res.Score, cfg)
		return res
	}
	sa, sb := DuelStats(a), DuelStats(b)
	res.StatsA, res.StatsB = sa, sb
	hp := map[string]float64{"a": float64(sa.HP), "b": float64(sb.HP)}
	stats := map[string]StatBlock{"a": sa, "b": sb}
	other := map[string]string{"a": "b", "b": "a"}

	order := []string{"a", "b"}
	if sb.Spd > sa.Spd || (sb.Spd == sa.Spd && rng.Intn(2) == 1) {
		order = []string{"b", "a"}
	}
	for n := 1; n <= cfg.Rounds && res.KO == ""; n++ {
		round := DuelRound{Number: n}
		for _, att := range order {
			def := other[att]
			hit := duelHit(stats[att], stats[def], cfg, rng)
			hp[def] = math.Max(0, hp[def]-float64(hit.Damage))
			hit.Attacker, hit.HPAfter = att, int(math.Round(hp[def]))
			round.Hits = append(round.Hits, hit)
			if hp[def] <= 0 {
				res.KO = def
				break
			}
		}
		res.Rounds = append(res.Rounds, round)
	}
	res.HPLeftA, res.HPLeftB = int(math.Round(hp["a"])), int(math.Round(hp["b"]))
	// Même formule avec ou sans KO : le capitaine tombé a 0 PV restant.
	pa, pb := 0.0, 0.0
	if sa.HP > 0 {
		pa = hp["a"] / float64(sa.HP)
	}
	if sb.HP > 0 {
		pb = hp["b"] / float64(sb.HP)
	}
	res.Score = 0.5 + (pa-pb)/2
	res.Score = math.Round(res.Score*1000) / 1000
	res.DamageBonusA, res.DamageBonusB = DuelDamageBonus(res.Score, cfg)
	return res
}

func duelHit(att, def StatBlock, cfg DuelConfig, rng *rand.Rand) DuelHit {
	var h DuelHit
	// Esquive : le plus rapide esquive jusqu'à MaxDodge selon l'écart de Vitesse.
	if tot := float64(att.Spd + def.Spd); tot > 0 {
		dodge := math.Min(cfg.MaxDodge, math.Max(0, float64(def.Spd-att.Spd)/tot))
		if rng.Float64() < dodge {
			h.Dodged = true
			return h
		}
	}
	d := float64(def.Def)
	if rng.Float64() < att.Crit/100 {
		h.Crit = true
		d *= 1 - cfg.CritDefIgnore
	}
	dmg := cfg.DamageMult * float64(att.Atk) * cfg.DefenseK / (cfg.DefenseK + d)
	dmg *= 1 + cfg.RandomPct*(2*rng.Float64()-1)
	if h.Crit {
		dmg *= cfg.CritMult
	}
	h.Damage = int(math.Round(dmg))
	return h
}
