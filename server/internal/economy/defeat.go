package economy

// Conséquences d'une défaite en mer (règle de Kevin, 30/11/2026) :
//   - chaque navire est coulé avec une probabilité qui dépend de l'intensité
//     de la défaite (30 % + 60 % x part de l'ennemi encore debout) ;
//   - toute la milice à bord est perdue ;
//   - le capitaine du navire amiral est blessé (durée selon sa rareté,
//     réduite par l'Infirmerie).
// Une victoire ou une égalité ne change pas : seuls les navires tombés à 0 PV
// sont coulés.

import (
	"math"
	"math/rand"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

var (
	DefeatSinkBase      = 0.30 // probabilité minimale de couler (défaite serrée)
	DefeatSinkIntensity = 0.60 // + 60 % x intensité (raclée : 90 %)
	InfirmaryHealPerLvl = 0.03 // -3 % de durée de blessure par niveau d'Infirmerie
	InfirmaryHealMax    = 0.60 // au plus -60 %
)

// DefeatSinkChance : probabilité de couler pour chaque navire du perdant.
func DefeatSinkChance(enemyHealthLeft float64) float64 {
	i := math.Max(0, math.Min(1, enemyHealthLeft))
	return DefeatSinkBase + DefeatSinkIntensity*i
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
func ResolveFleetLosses(res *CombatResult, fleet *domain.Fleet, rng *rand.Rand) DefeatLosses {
	out := DefeatLosses{Defeat: res.Winner == "fleet_b"}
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
	p := DefeatSinkChance(res.EnemyHealthLeftA)
	for i := range fleet.Ships {
		s := &fleet.Ships[i]
		out.MilitiaLost += s.MilitiaWarriors + s.MilitiaArchers + s.MilitiaGunners
		if rng.Float64() < p {
			out.Sunk = append(out.Sunk, s.ID)
		}
	}
	// La milice des survivants est perdue aussi. On garde les chiffres sur
	// les navires coulés : le talent « matelots sauvés » les lit encore.
	sunk := map[uuid.UUID]bool{}
	for _, id := range out.Sunk {
		sunk[id] = true
	}
	for i := range fleet.Ships {
		s := &fleet.Ships[i]
		if !sunk[s.ID] {
			s.MilitiaWarriors, s.MilitiaArchers, s.MilitiaGunners = 0, 0, 0
		}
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
