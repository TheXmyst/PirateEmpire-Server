package economy

// Conséquences d'une défaite en mer (règle de Kevin, 30/11/2026) :
//   - chaque navire est coulé avec une probabilité qui dépend de l'intensité
//     de la défaite (PvP : 30 % + 60 % x part de l'ennemi encore debout ;
//     PvE : 10 % + 40 % depuis le 02/12/2026, voir configs/pve.json) ;
//   - toute la milice à bord est perdue ;
//   - le capitaine du navire amiral est blessé (durée selon sa rareté,
//     réduite par l'Infirmerie).
// Égalité : seuls les navires tombés à 0 PV sont coulés. Victoire : pareil en
// PvP, mais en PvE aucun navire ne coule (sink_on_victory dans pve.json).

import (
	"math"
	"math/rand"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

// LossRules : règles de naufrage après un combat.
type LossRules struct {
	SinkBase      float64 // probabilité minimale de couler (défaite serrée)
	SinkIntensity float64 // + x intensité (part de l'ennemi encore debout)
	SinkOnVictory bool    // en victoire, un navire tombé à 0 PV coule-t-il ?
	// CrewKeep : part de la milice des navires rescapés gardée après une
	// défaite (technos Blindage et Insubmersible, 11/12/2026).
	CrewKeep float64
}

// PvpLossRules : règles du PvP (inchangées depuis le 30/11/2026). Le PvE a
// ses propres règles dans configs/pve.json (PveLossRules).
var PvpLossRules = LossRules{SinkBase: 0.30, SinkIntensity: 0.60, SinkOnVictory: true}

var (
	InfirmaryHealPerLvl = 0.03 // -3 % de durée de blessure par niveau d'Infirmerie
	InfirmaryHealMax    = 0.60 // au plus -60 %
)

// SinkChance : probabilité de couler pour chaque navire du perdant.
func (r LossRules) SinkChance(enemyHealthLeft float64) float64 {
	i := math.Max(0, math.Min(1, enemyHealthLeft))
	return r.SinkBase + r.SinkIntensity*i
}

// DefeatLosses : ce que la flotte A perd au combat.
type DefeatLosses struct {
	Defeat      bool
	Sunk        []uuid.UUID // navires coulés (à effacer)
	MilitiaLost int         // matelots perdus (navires coulés compris)
}

// ResolveFleetLosses décide quels navires de la flotte A sont coulés et, en
// cas de défaite, vide la milice des survivants (dans fleet.Ships, à
// sauvegarder par l'appelant). res.ShipsDestroyedA est remplacé par la liste
// des navires réellement coulés.
func ResolveFleetLosses(res *CombatResult, fleet *domain.Fleet, rng *rand.Rand, rules LossRules) DefeatLosses {
	out := DefeatLosses{Defeat: res.Winner == "fleet_b"}
	if res.Winner == "fleet_a" && !rules.SinkOnVictory {
		// Victoire : les navires tombés à 0 PV rentrent avec la flotte.
		res.ShipsDestroyedA = []uuid.UUID{}
		return out
	}
	if !out.Defeat {
		out.Sunk = res.ShipsDestroyedA
		for _, id := range out.Sunk {
			for _, s := range fleet.Ships {
				if s.ID == id {
					out.MilitiaLost += s.MilitiaWarriors + s.MilitiaArchers + s.MilitiaGunners
				}
			}
		}
		return out
	}
	p := rules.SinkChance(res.EnemyHealthLeftA)
	for i := range fleet.Ships {
		s := &fleet.Ships[i]
		if rng.Float64() < p {
			out.Sunk = append(out.Sunk, s.ID)
		}
	}
	keep := math.Max(0, math.Min(0.9, rules.CrewKeep))
	// La milice des survivants est perdue aussi. On garde les chiffres sur
	// les navires coulés : le talent « matelots sauvés » les lit encore.
	sunk := map[uuid.UUID]bool{}
	for _, id := range out.Sunk {
		sunk[id] = true
	}
	for i := range fleet.Ships {
		s := &fleet.Ships[i]
		before := s.MilitiaWarriors + s.MilitiaArchers + s.MilitiaGunners
		if sunk[s.ID] {
			out.MilitiaLost += before // coulé : tout l'équipage est perdu
			continue
		}
		{
			s.MilitiaWarriors = int(math.Floor(float64(s.MilitiaWarriors) * keep))
			s.MilitiaArchers = int(math.Floor(float64(s.MilitiaArchers) * keep))
			s.MilitiaGunners = int(math.Floor(float64(s.MilitiaGunners) * keep))
		}
		out.MilitiaLost += before - (s.MilitiaWarriors + s.MilitiaArchers + s.MilitiaGunners)
	}
	res.ShipsDestroyedA = out.Sunk
	if out.Sunk == nil {
		res.ShipsDestroyedA = []uuid.UUID{}
	}
	return out
}

// CaptainInjuryDuration : durée de blessure après une défaite, réduite par
// le niveau de l'Infirmerie.
func CaptainInjuryDuration(rarity domain.CaptainRarity, infirmaryLevel int) time.Duration {
	cut := math.Min(InfirmaryHealMax, float64(infirmaryLevel)*InfirmaryHealPerLvl)
	d := float64(GetCaptainInjuryDuration(rarity)) * (1 - cut)
	return time.Duration(d).Round(time.Minute)
}

// InfirmaryLevel : niveau de l'Infirmerie d'une île (0 si absente).
func InfirmaryLevel(buildings []domain.Building) int {
	lvl := 0
	for _, b := range buildings {
		if b.Type == "Infirmary" && b.Level > lvl {
			lvl = b.Level
		}
	}
	return lvl
}
