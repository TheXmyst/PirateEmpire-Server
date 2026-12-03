package engine

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
)

// Au retour au port, le rhum reste à bord (jusqu'à RumReserveHours heures de
// mer) ; le reste de la cargaison et le surplus de rhum sont déchargés.
func TestArriveHomeKeepsRumReserve(t *testing.T) {
	island := &domain.Island{X: 0, Y: 0, Resources: map[domain.ResourceType]float64{}}
	ships := []domain.Ship{{}, {}} // 2 navires : réserve = 0,04 x 3600 x 4 = 576
	cap := economy.RumReserveCap(len(ships))
	if cap != 576 {
		t.Fatalf("réserve attendue 576, obtenu %.0f", cap)
	}

	f := &domain.Fleet{Ships: ships, State: domain.FleetStateReturning,
		Cargo: map[domain.ResourceType]float64{domain.Rum: 100, domain.Wood: 300}}
	arriveHome(island, f)
	if f.Cargo[domain.Rum] != 100 || island.Resources[domain.Rum] != 0 {
		t.Fatalf("le rhum doit rester à bord : flotte %.0f, île %.0f", f.Cargo[domain.Rum], island.Resources[domain.Rum])
	}
	if f.Cargo[domain.Wood] != 0 || island.Resources[domain.Wood] == 0 {
		t.Fatalf("le bois doit être déchargé : flotte %.0f, île %.0f", f.Cargo[domain.Wood], island.Resources[domain.Wood])
	}

	// Rhum récolté sur un spot : seul le surplus au-delà de la réserve descend.
	f2 := &domain.Fleet{Ships: ships, State: domain.FleetStateReturning,
		Cargo: map[domain.ResourceType]float64{domain.Rum: 800}}
	island2 := &domain.Island{Resources: map[domain.ResourceType]float64{}}
	arriveHome(island2, f2)
	if f2.Cargo[domain.Rum] != 576 {
		t.Fatalf("réserve gardée : %.0f, attendu 576", f2.Cargo[domain.Rum])
	}
}
