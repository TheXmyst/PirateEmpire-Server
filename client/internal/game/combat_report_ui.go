package game

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
)

// combatReportFreshness : au lancement, un combat plus ancien que ça est
// considéré comme déjà vu.
const combatReportFreshness = 3 * time.Minute

// checkCombatReports ouvre la fenêtre « Résultat du combat » quand une flotte
// vient de se battre en mer (poursuite PvE, raid, interception).
func (g *Game) checkCombatReports(p *domain.Player) {
	if p == nil || len(p.Islands) == 0 {
		return
	}
	if g.seenCombat == nil {
		g.seenCombat = map[uuid.UUID]time.Time{}
	}
	first := !g.seenCombatInit
	g.seenCombatInit = true
	var newest *domain.FleetCombatReport
	for i, f := range p.Islands[0].Fleets {
		rep := f.LastCombat
		if rep == nil || rep.Result == nil {
			continue
		}
		seen, ok := g.seenCombat[f.ID]
		if ok && !rep.At.After(seen) {
			continue
		}
		g.seenCombat[f.ID] = rep.At
		if first && time.Since(rep.At) > combatReportFreshness {
			continue
		}
		if newest == nil || rep.At.After(newest.At) {
			newest = rep
			newest.Overload = overloadLabel(&p.Islands[0].Fleets[i])
		}
	}
	if newest == nil {
		return
	}
	res := *newest.Result
	res.ReasonMessage = combatReportText(newest)
	g.ui.PveBossReport = newest.Boss
	g.ui.PveCombatResult = &res
	g.ui.PveResultReport = newest
	g.ui.PveResultDetail = false
	g.ui.PveResultScroll = 0
	// D'abord le combat en animation (si le réglage le permet), puis le
	// résultat sur la bannière.
	if !settings.NoCombatAnim && canAnimateCombat(&res) {
		g.ui.ShowPveResultUI = false
		g.startCombatAnim(&res, newest.Boss, newest.Enemy, func() { g.ui.ShowPveResultUI = true })
		return
	}
	g.ui.ShowPveResultUI = true
}

// combatReportText : la phrase sous « Victoire ! / Défaite ».
func combatReportText(rep *domain.FleetCombatReport) string {
	enemy := rep.Enemy
	if enemy == "" {
		enemy = "l'ennemi"
	}
	lost := len(rep.Result.ShipsDestroyedA)
	switch rep.Result.Winner {
	case "fleet_a":
		msg := "Contre " + enemy + "."
		if loot := lootText(rep.Loot); loot != "" {
			msg += " Butin dans la cale : " + loot + "."
		}
		if extra := eliteDropText(rep); extra != "" {
			msg += " Dans ton Sac : " + extra + "."
		}
		if rep.Overload != "" {
			msg += " " + rep.Overload + " au retour."
		}
		if rep.LootLeft >= 1 {
			msg += fmt.Sprintf(" Cale pleine : %.0f laissés sur l'épave.", rep.LootLeft)
		}
		if lost > 0 {
			msg += fmt.Sprintf(" %d navire(s) perdu(s).", lost)
		}
		return msg
	case "fleet_b":
		msg := "Contre " + enemy + " : "
		switch lost {
		case 0:
			msg += "ta flotte a pu s'échapper, aucun navire coulé."
		case 1:
			msg += "1 navire coulé."
		default:
			msg += fmt.Sprintf("%d navires coulés.", lost)
		}
		if rep.MilitiaLost > 0 {
			msg += fmt.Sprintf(" %d matelots perdus.", rep.MilitiaLost)
		}
		if rep.CaptainInjuredUntil != nil {
			name := rep.CaptainName
			if name == "" {
				name = "Ton capitaine"
			}
			msg += fmt.Sprintf(" %s est blessé jusqu'à %s (Infirmerie).", name, rep.CaptainInjuredUntil.Local().Format("15h04"))
		}
		return msg
	default:
		return "Contre " + enemy + " : personne ne l'emporte."
	}
}

func lootText(loot map[string]float64) string {
	if len(loot) == 0 {
		return ""
	}
	keys := make([]string, 0, len(loot))
	for k := range loot {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		name := resourceNameFR[k]
		if k == "captain_ticket" {
			name = "ticket"
		}
		if name == "" {
			name = k
		}
		parts = append(parts, fmt.Sprintf("%.0f %s", loot[k], name))
	}
	return strings.Join(parts, ", ")
}
