package economy

import (
	"fmt"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// CheckPrerequisites verifies if a player can build/upgrade a building to the target level
func CheckPrerequisites(player *domain.Player, buildingType string, targetLevel int) error {
	cfg, ok := GetBuildingConfig(buildingType)
	if !ok {
		return fmt.Errorf("Bâtiment inconnu : %s", buildingType)
	}

	// 0. Base Check: TownHall Cap
	// "TownHall determines max level of other buildings"
	// TH1->3, TH3->5, TH6->10, TH11->15, TH16->20, TH21->25, TH26->30
	// This logic handles all buildings EXCEPT TownHall itself (implied, or TH checks are just specific PRs)
	// Actually, TownHall upgrades usually depend on Resources, but user said "TH6 -> Tech Construction I".

	// Determine Player's TH Level
	// Level = dernier niveau terminé : un HdV en amélioration garde son
	// niveau actuel (un premier chantier est au niveau 0).
	thLevel := 0
	if len(player.Islands) > 0 {
		for _, b := range player.Islands[0].Buildings {
			if b.Type == "Hôtel de Ville" {
				thLevel = b.Level
				break
			}
		}
	}

	// Skip MaxLevel check for TownHall itself (it limits itself via specific reqs or just hardcoded logic)
	if buildingType != "Hôtel de Ville" {
		maxLvl := GetMaxLevelAllowedByTH(thLevel)
		if targetLevel > maxLvl {
			return fmt.Errorf("Hôtel de Ville niveau %d requis pour monter ce bâtiment au niveau %d (niveau maximum actuel : %d)", RequiredTHForLevel(targetLevel), targetLevel, maxLvl)
		}
	}

	// 1. Specific Prerequisites from Config
	for _, req := range cfg.Prerequisites {
		// Only check if we are reaching/passing the requirement level
		// E.g. Require Tech at Level 8. If going 7->8, check. If 8->9, check (requirement persists? usually yes).
		// User rule: "LVL 8 -> Tech X". Means to HAVE Level 8, you must have Tech X.
		// So if targetLevel >= req.Level, you must satisfy it.
		if targetLevel >= req.Level {
			if err := validateReq(player, req, thLevel); err != nil {
				return err
			}
		}
	}

	// Hôtel de Ville N : tous les bâtiments construits au niveau N-1.
	if buildingType == "Hôtel de Ville" {
		if lag := TownHallLaggingBuildings(player, targetLevel); len(lag) > 0 {
			return fmt.Errorf("Monte d'abord tous tes bâtiments au niveau %d (%s niveau %d)",
				targetLevel-1, BuildingDisplayName(lag[0].Type), lag[0].Level)
		}
	}

	return nil
}

func validateReq(player *domain.Player, req Requirement, currentTH int) error {
	// a) TownHall Level
	if req.ReqTownHall > 0 {
		if currentTH < req.ReqTownHall {
			return fmt.Errorf("Hôtel de Ville niveau %d requis", req.ReqTownHall)
		}
	}

	// b) Tech
	if req.ReqTech != "" {
		hasTech := false
		for _, t := range player.UnlockedTechs {
			if t == req.ReqTech {
				hasTech = true
				break
			}
		}
		if !hasTech {
			return fmt.Errorf("Technologie requise : %s (à rechercher à l'Académie)", TechNameFR(req.ReqTech))
		}
	}

	// c) Building
	if req.ReqBuilding != "" {
		minLvl := 1
		if req.ReqMinLevel > 0 {
			minLvl = req.ReqMinLevel
		}

		found := false
		if len(player.Islands) > 0 {
			for _, b := range player.Islands[0].Buildings {
				// Un bâtiment en amélioration compte à son niveau actuel
				// (Level ne monte qu'à la fin du chantier).
				if b.Type == req.ReqBuilding && b.Level >= minLvl {
					found = true
					break
				}
			}
		}
		if !found {
			return fmt.Errorf("%s niveau %d requis", req.ReqBuilding, minLvl)
		}
	}

	return nil
}

// GetMaxLevelAllowedByTH : un bâtiment ne dépasse jamais le niveau de
// l'Hôtel de Ville (règle de Kevin, 30/11/2026). Avant : paliers
// (HdV 6 -> niveau 10), qui laissaient les bâtiments filer devant l'HdV.
func GetMaxLevelAllowedByTH(thLevel int) int {
	if thLevel < 0 {
		return 0
	}
	return thLevel
}

// IsSingleLevel : bâtiment à un seul niveau (Taverne, Forge), qui ne
// s'améliore pas : un seul niveau dans buildings.json.
func IsSingleLevel(btype string) bool {
	cfg, ok := GetBuildingConfig(btype)
	return ok && len(cfg.Levels) == 1
}

// townHallUpgradeExempt : bâtiments qui ne bloquent pas l'Hôtel de Ville
// (la Taverne ne s'améliore pas).
var townHallUpgradeExempt = map[string]bool{"Hôtel de Ville": true, "Tavern": true}

// TownHallLaggingBuildings : pour monter l'HdV au niveau target, chaque
// bâtiment déjà construit (ou en premier chantier) doit être au niveau
// target-1. Renvoie ceux qui sont en retard, avec leur niveau actuel.
func TownHallLaggingBuildings(player *domain.Player, target int) []domain.Building {
	need := target - 1
	if need < 1 || len(player.Islands) == 0 {
		return nil
	}
	low := map[string]int{}
	var order []string
	for _, b := range player.Islands[0].Buildings {
		if townHallUpgradeExempt[b.Type] || IsSingleLevel(b.Type) {
			continue
		}
		// Bâtiment retiré du jeu (Chambre des Plans, Nid du Flibustier) : ignoré.
		if _, known := GetBuildingConfig(b.Type); !known {
			continue
		}
		if cur, seen := low[b.Type]; !seen {
			order = append(order, b.Type)
			low[b.Type] = b.Level
		} else if b.Level < cur {
			low[b.Type] = b.Level
		}
	}
	var out []domain.Building
	for _, t := range order {
		want := need
		// Un bâtiment plafonné (ex. Taverne niveau 1) ne bloque pas au-delà de son max.
		if cfg, ok := GetBuildingConfig(t); ok && len(cfg.Levels) > 0 && want > len(cfg.Levels) {
			want = len(cfg.Levels)
		}
		if low[t] < want {
			out = append(out, domain.Building{Type: t, Level: low[t]})
		}
	}
	return out
}
