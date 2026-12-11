package economy

import (
	"math"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

func fleetOf(types ...string) *domain.Fleet {
	f := &domain.Fleet{}
	for _, t := range types {
		f.Ships = append(f.Ships, domain.Ship{Type: t})
	}
	return f
}

// La force de récolte s'additionne : 3 sloops récoltent 3 x 0,6 = 1,8 fois le débit de base.
func TestFleetHarvestPower(t *testing.T) {
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		f    *domain.Fleet
		want float64
	}{
		{fleetOf("sloop"), 0.6},
		{fleetOf("sloop", "sloop", "sloop"), 1.8},
		{fleetOf("brigantine", "frigate"), 1.55},
		{fleetOf("galleon", "manowar"), 2.4},
	}
	for _, c := range cases {
		if got := FleetHarvestPower(c.f); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("force attendue %.2f, obtenu %.2f", c.want, got)
		}
	}
}

// Le rhum de réserve (4 h) ne prend pas de place dans la cale ; au-delà, il en prend.
func TestRumReserveOutsideHold(t *testing.T) {
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	f := fleetOf("sloop", "sloop", "sloop")
	reserve := FleetRumReserveCap(f) // 3 sloops x 20 rhum/h x 4 h = 240 (rhum par type, 11/12/2026)
	if math.Abs(reserve-240) > 1e-6 {
		t.Fatalf("réserve attendue 240, obtenu %.0f", reserve)
	}
	f.Cargo = map[domain.ResourceType]float64{domain.Rum: reserve, domain.Wood: 1000}
	capacity, used, free := ComputeFleetPayload(f)
	if capacity != 4500 || used != 1000 || free != 3500 { // 3 sloops x 1 500
		t.Errorf("cale 4500/1000/3500 attendue, obtenu %.0f/%.0f/%.0f", capacity, used, free)
	}
	f.Cargo[domain.Rum] = reserve + 100
	if got := CargoUsed(f); math.Abs(got-1100) > 1e-6 {
		t.Errorf("rhum en trop : 1100 attendu, obtenu %.0f", got)
	}
	// Les tickets ne prennent pas de place.
	f.Cargo = map[domain.ResourceType]float64{domain.CaptainTicket: 5}
	if got := CargoUsed(f); got != 0 {
		t.Errorf("tickets : 0 attendu, obtenu %.0f", got)
	}
}
