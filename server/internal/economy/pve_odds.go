package economy

// Chances d'une flotte contre une cible PvE (étape 2 du rééquilibrage,
// 02/12/2026) : le serveur rejoue le combat PveOddsSims fois avec la vraie
// flotte (capitaine, milice, moral) et la vraie cible. Le combat étant presque
// déterministe, l'estimation est fiable. Les graines sont fixes : la pastille
// ne clignote pas d'une demande à l'autre.

import (
	"fmt"
	"sort"
	"strings"
	"time"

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
	SinkMinPct    int                             `json:"sink_min_pct"`         // défaite serrée
	SinkMaxPct    int                             `json:"sink_max_pct"`         // raclée
	MilitiaAtRisk int                             `json:"militia_at_risk"`      // matelots perdus en cas de défaite
	RewardPct     int                             `json:"reward_pct"`           // part du butin touchée (25 si flotte trop forte)
	EliteLoot     string                          `json:"elite_loot,omitempty"` // élite : son butin en une phrase
	Crates        string                          `json:"crates,omitempty"`     // caisses du palier (Sac), en une phrase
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
func EstimatePveOdds(fleet *domain.Fleet, captain *domain.Captain, target *PveTarget) PveOdds {
	return EstimatePveOddsWithTech(fleet, captain, target, NewTechModifiers())
}

// EstimatePveOddsWithTech : idem avec les technologies du joueur (technos Combat).
func EstimatePveOddsWithTech(fleet *domain.Fleet, captain *domain.Captain, target *PveTarget, tech TechModifiers) PveOdds {
	tc := GetPveTier(target.Tier)
	rules := PveLossRules()
	out := PveOdds{
		TierLabel:  tc.Label,
		Ships:      append([]string(nil), tc.Ships...),
		Loot:       PveLoot(target.Tier),
		TicketPct:  int(tc.TicketChance*100 + 0.5),
		SinkMinPct: int(rules.SinkChance(0)*100 + 0.5),
		SinkMaxPct: int(rules.SinkChance(1)*100 + 0.5),
	}
	factor := 1.0
	if !target.Wreck {
		factor = PveRewardFactor(fleet, target.Tier)
	}
	ScaleLoot(out.Loot, factor)
	out.Crates = PveCratesText(PveLootItems(target.Tier, 1, nil))
	out.TicketPct = int(tc.TicketChance*factor*100 + 0.5)
	if e, ok := GetPveElite(target.Elite); ok {
		// Élite : ni ressources ni ticket, mais équipement, Larmes, fragments.
		out.TierLabel = "Élite " + []string{"", "I", "II", "III"}[min(max(e.Level, 0), 3)]
		out.Ships = append([]string(nil), e.Ships...)
		out.Loot, out.TicketPct = map[domain.ResourceType]float64{}, 0
		out.Crates = ""
		week := globalWeekCaptain(time.Now())
		if target.Captain.TemplateID != "" {
			if t, ok := GetCaptainTemplateByID(target.Captain.TemplateID); ok {
				week = t
			}
		}
		out.EliteLoot = EliteLootSummary(e, week, factor)
	}
	out.RewardPct = int(factor*100 + 0.5)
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
		r, err := ExecuteNavalCombatWithTech(&a, &b, captain, &capB, e, int64(i)*7919+1, tech, NewTechModifiers())
		if err == nil && r.Winner == "fleet_a" {
			wins++
		}
	}
	out.WinPct = wins * 100 / PveOddsSims
	out.Rating = PveOddsRating(out.WinPct)
	return out
}

// PveCratesText : « 2 x Coffret d'or (5 k), Caisse de bois (5 k) », dans un
// ordre stable.
func PveCratesText(items map[string]int) string {
	ids := make([]string, 0, len(items))
	for id := range items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		name := id
		if d, ok := GetItemDef(id); ok {
			name = d.Name
		}
		if items[id] > 1 {
			name = fmt.Sprintf("%d x %s", items[id], name)
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, ", ")
}
