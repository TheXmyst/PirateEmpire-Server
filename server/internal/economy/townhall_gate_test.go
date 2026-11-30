package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// Règle de Kevin : un bâtiment ne dépasse jamais l'HdV, et l'HdV N+1
// demande tous les bâtiments construits au niveau N (Taverne exceptée).
func TestTownHallGate(t *testing.T) {
	if err := LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatal(err)
	}
	mk := func(scierie int) *domain.Player {
		return &domain.Player{Islands: []domain.Island{{Buildings: []domain.Building{
			{Type: "Hôtel de Ville", Level: 6},
			{Type: "Scierie", Level: scierie},
			{Type: "Tavern", Level: 1},
		}}}}
	}

	if err := CheckPrerequisites(mk(5), "Hôtel de Ville", 7); err == nil {
		t.Error("HdV 7 accepté avec une Scierie niveau 5")
	}
	if lag := TownHallLaggingBuildings(mk(5), 7); len(lag) != 1 || lag[0].Type != "Scierie" {
		t.Errorf("retards attendus [Scierie], obtenu %+v", lag)
	}
	if lag := TownHallLaggingBuildings(mk(6), 7); len(lag) != 0 {
		t.Errorf("Taverne niveau 1 ne doit pas bloquer, obtenu %+v", lag)
	}

	// Un bâtiment plafonné ne bloque pas une fois à son niveau max.
	capped := &domain.Player{Islands: []domain.Island{{Buildings: []domain.Building{
		{Type: "Hôtel de Ville", Level: 6},
		{Type: "Scierie", Level: 6},
		{Type: "Infirmary", Level: 6},
	}}}}
	if cfg, ok := GetBuildingConfig("Infirmary"); ok {
		cfg.Levels = cfg.Levels[:3]
		mu.Lock()
		config.Buildings["Infirmary"] = cfg
		mu.Unlock()
		capped.Islands[0].Buildings[2].Level = 3
		if lag := TownHallLaggingBuildings(capped, 7); len(lag) != 0 {
			t.Errorf("bâtiment au max ne doit pas bloquer, obtenu %+v", lag)
		}
		if err := LoadConfig("../../configs/buildings.json"); err != nil {
			t.Fatal(err)
		}
	}

	// Un bâtiment retiré du jeu, déjà construit, ne bloque pas.
	old := mk(6)
	old.Islands[0].Buildings = append(old.Islands[0].Buildings, domain.Building{Type: "La Chambre des Plans", Level: 1})
	if lag := TownHallLaggingBuildings(old, 7); len(lag) != 0 {
		t.Errorf("Chambre des Plans retirée : ne doit pas bloquer, obtenu %+v", lag)
	}
	if err := CheckPrerequisites(old, "La Chambre des Plans", 2); err == nil {
		t.Log("note : CheckPrerequisites ne refuse pas un type inconnu (le handler /build le fait)")
	}

	// Un bâtiment ne peut pas dépasser l'HdV.
	if err := CheckPrerequisites(mk(6), "Scierie", 7); err == nil {
		t.Error("Scierie 7 acceptée avec un HdV 6")
	}
}
