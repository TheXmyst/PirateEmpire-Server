package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// Un bâtiment en amélioration garde son niveau pour les prérequis : pendant
// que l'HdV passe de 4 à 5, on peut construire ce qui demande l'HdV 4.
func TestUpgradingBuildingStillCountsForPrerequisites(t *testing.T) {
	if err := LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatal(err)
	}
	p := &domain.Player{Islands: []domain.Island{{Buildings: []domain.Building{
		{Type: "Hôtel de Ville", Level: 4, Constructing: true},
		{Type: "Académie", Level: 2, Constructing: true},
	}}}}
	if err := CheckPrerequisites(p, "Milice", 1); err != nil {
		t.Errorf("Milice refusée pendant l'amélioration de l'HdV : %v", err)
	}
	if err := CheckPrerequisites(p, "Infirmary", 1); err != nil {
		t.Errorf("Infirmerie refusée pendant l'amélioration de l'HdV : %v", err)
	}
	// Un premier chantier (niveau 0) ne compte pas encore.
	p.Islands[0].Buildings[1] = domain.Building{Type: "Académie", Level: 0, Constructing: true}
	if err := CheckPrerequisites(p, "Milice", 1); err == nil {
		t.Errorf("Milice acceptée avec une Académie pas encore construite")
	}
}
