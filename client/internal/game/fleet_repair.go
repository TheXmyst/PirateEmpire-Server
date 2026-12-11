package game

import (
	"fmt"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
)

// Réparation des coques (audit du 11/12/2026) : les dégâts restent après un
// combat. Au port, la coque se répare seule (1 %/min) ; le bouton « Réparer »
// du menu Flotte répare tout de suite contre des ressources
// (POST /ships/repair) : 1er clic = prix, 2e clic (dans les 10 s) = payer.

// fleetRepairRect : bouton « Réparer », à droite de « Ajouter un navire ».
func fleetRepairRect(x, y float64) hudRect { return hudRect{x + 312, y + 4, 300, 36} }

// fleetHullDamage : part de coque manquante sur toute la flotte (0-1).
func fleetHullDamage(f *domain.Fleet) float64 {
	if f == nil {
		return 0
	}
	var have, max float64
	for _, s := range f.Ships {
		if s.MaxHealth <= 0 || s.State == "Destroyed" {
			continue
		}
		have += s.Health
		max += s.MaxHealth
	}
	if max <= 0 || have >= max-0.5 {
		return 0
	}
	return 1 - have/max
}

func (g *Game) repairFleetClick(fleetID uuid.UUID) {
	id := fleetID.String()
	confirm := g.ui.RepairQuoteFleet == id && g.ui.RepairQuote != "" && time.Since(g.ui.RepairQuoteAt) < 10*time.Second
	if confirm {
		g.ui.RepairQuote, g.ui.RepairQuoteFleet = "", ""
		g.fleetAction("Flotte réparée", func() error {
			_, err := g.api.RepairFleet(fleetID, true)
			return err
		})
		return
	}
	if g.ui.FleetBusy {
		return
	}
	g.ui.FleetBusy = true
	go func() {
		defer func() { g.ui.FleetBusy = false }()
		res, err := g.api.RepairFleet(fleetID, false)
		if err != nil {
			g.ui.FleetMessage, g.ui.FleetMessageErr = "Erreur : "+friendlyError(err), true
			return
		}
		if res.Ships == 0 {
			g.ui.FleetMessage, g.ui.FleetMessageErr = "Rien à réparer", false
			return
		}
		quote := formatRepairCost(res.Cost)
		if len(res.Missing) > 0 {
			g.ui.FleetMessage, g.ui.FleetMessageErr = "Réparation : "+quote+". Il manque "+formatRepairCost(res.Missing), true
			return
		}
		g.ui.RepairQuoteFleet, g.ui.RepairQuote, g.ui.RepairQuoteAt = id, quote, time.Now()
		g.ui.FleetMessage, g.ui.FleetMessageErr = "Clique encore sur le bouton pour payer la réparation", false
	}()
}

// formatRepairCost : « 1 200 bois, 600 pierre, 600 or ».
func formatRepairCost(cost map[domain.ResourceType]float64) string {
	names := []struct {
		r    domain.ResourceType
		name string
	}{{domain.Wood, "bois"}, {domain.Stone, "pierre"}, {domain.Gold, "or"}, {domain.Rum, "rhum"}}
	var parts []string
	for _, n := range names {
		if v := cost[n.r]; v > 0 {
			parts = append(parts, fmt.Sprintf("%s %s", formatThousands(v), n.name))
		}
	}
	if len(parts) == 0 {
		return "rien"
	}
	return strings.Join(parts, ", ")
}
