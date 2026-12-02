package economy

// Chances d'une flotte contre une cible PvE (étape 2 du rééquilibrage,
// 02/12/2026) : le serveur rejoue le combat PveOddsSims fois avec la vraie
// flotte (capitaine, milice, moral) et la vraie cible. Le combat étant presque
// déterministe, l'estimation est fiable. Les graines sont fixes : la pastille
// ne clignote pas d'une demande à l'autre.

import (
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

const (
	PveOddsSims        = 20
	PveOddsSafePct     = 80 // « Sûr » à partir de 80 % de victoires
	PveOddsSuicidePct  = 30 // « Suicide » sous 30 %
	PveOddsRatingSafe  = "safe"
	PveOddsRatingClose = "close"
	PveOddsRatingDeath = "suicide"
)

// PveOdds : ce que le joueur voit avant d'attaquer.
type PveOdds struct {
	WinPct        int                             `json:"win_pct"`
	Rating        string                          `json:"rating"` // safe, close, suicide
	TierLabel     string                          `json:"tier_label"`
	Ships         []string                        `json:"ships"`
	Loot          map[domain.ResourceType]float64 `json:"loot"`
	TicketPct     int                             `json:"ticket_pct"`
	SinkMinPct    int                             `json:"sink_min_pct"`    // défaite serrée
	SinkMaxPct    int                             `json:"sink_max_pct"`    // raclée
	MilitiaAtRisk int                             `json:"militia_at_risk"` // matelots perdus en cas de défaite
	WinsToday     int                             `json:"wins_today"`      // victoires PvE depuis minuit
	DailyFull     int                             `json:"daily_full"`      // victoires payées en entier par jour
	RewardPct     int                             `json:"reward_pct"`      // part du butin de la prochaine victoire
}

// PveOddsRating : la pastille pour un pourcentage de victoires.
func PveOddsRating(winPct int) string {
	switch {
	case winPct >= PveOddsSafePct:
		return PveOddsRatingSafe
	case winPct >= PveOddsSuicidePct:
		return PveOddsRatingClose
	default:
		return PveOddsRatingDeath
	}
}

// EstimatePveOdds : chances de la flotte contre la cible (ne modifie rien).
// winsToday : victoires PvE du joueur depuis minuit (butin réduit au-delà du
// plafond du jour).
func EstimatePveOdds(fleet *domain.Fleet, captain *domain.Captain, target *PveTarget, winsToday int) PveOdds {
	tc := GetPveTier(target.Tier)
	rules := PveLossRules()
	factor := PveRewardFactor(winsToday)
	loot := PveLoot(target.Tier)
	ScaleLoot(loot, factor)
	out := PveOdds{
		TierLabel:  tc.Label,
		Ships:      append([]string(nil), tc.Ships...),
		Loot:       loot,
		TicketPct:  int(tc.TicketChance*factor*100 + 0.5),
		WinsToday:  winsToday,
		DailyFull:  GetPveConfig().Daily.FullRewards,
		RewardPct:  int(factor*100 + 0.5),
		SinkMinPct: int(rules.SinkChance(0)*100 + 0.5),
		SinkMaxPct: int(rules.SinkChance(1)*100 + 0.5),
	}
	for _, s := range fleet.Ships {
		out.MilitiaAtRisk += s.MilitiaWarriors + s.MilitiaArchers + s.MilitiaGunners
	}
	if len(fleet.Ships) == 0 {
		out.Rating = PveOddsRatingDeath
		return out
	}

	wins := 0
	for i := 0; i < PveOddsSims; i++ {
		a := *fleet
		a.Ships = append([]domain.Ship(nil), fleet.Ships...)
		b := NpcFleetForTarget(target)
		capB := target.Captain
		e := ComputeEngagementMorale(a, b, captain, &capB)
		r, err := ExecuteNavalCombat(&a, &b, captain, &capB, e, int64(i)*7919+1)
		if err == nil && r.Winner == "fleet_a" {
			wins++
		}
	}
	out.WinPct = wins * 100 / PveOddsSims
	out.Rating = PveOddsRating(out.WinPct)
	return out
}
