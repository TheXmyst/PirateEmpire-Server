package engine

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/ocean"
	"github.com/google/uuid"
)

// Aller-retour complet : mer -> passage -> océan -> retour au port.
func TestGateRoundTrip(t *testing.T) {
	if err := economy.LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	seaA, seaB := uuid.New(), uuid.New()
	ocean.SetForTests(seaA, seaB)
	gate, _ := ocean.GateOf(seaB)

	gx, gy := ocean.SeaGateX, ocean.SeaGateY
	island := homeTestIsland(domain.Fleet{
		Name: "Test", State: domain.FleetStateMoving, FreeNav: true, GateTransit: true,
		TargetX: &gx, TargetY: &gy,
		Cargo: map[domain.ResourceType]float64{domain.Rum: 1000},
		Ships: []domain.Ship{{Type: "sloop", X: float64(gx), Y: float64(gy) + 5}},
	})
	island.SeaID = seaB

	// 1. Arrivée au passage : la flotte entre dans l'océan devant sa porte.
	UpdateFleetStationing(island, 0.1)
	f := &island.Fleets[0]
	if !f.InOcean() || f.GateTransit || f.State != domain.FleetStateSeaStationed {
		t.Fatalf("après le passage : zone=%q transit=%v état=%s", f.Zone, f.GateTransit, f.State)
	}
	ex, ey := ocean.ExitIntoOcean(gate)
	if f.Ships[0].X != ex || f.Ships[0].Y != ey {
		t.Fatalf("position dans l'océan (%.0f,%.0f), attendu (%.0f,%.0f)", f.Ships[0].X, f.Ships[0].Y, ex, ey)
	}

	// 2. Dans l'océan, passer près des coordonnées de son île ne fait PAS
	// rentrer au port (ce n'est pas la même carte).
	placeFleet(f, float64(island.X), float64(island.Y))
	UpdateFleetStationing(island, 0.1)
	if !f.InOcean() || f.State != domain.FleetStateSeaStationed {
		t.Fatalf("rentré au port depuis l'océan : zone=%q état=%s", f.Zone, f.State)
	}

	// 3. Rappel : la flotte file vers la porte de sa mer, repasse, puis
	// rentre à son île.
	hx, hy := island.X, island.Y
	f.State = domain.FleetStateReturning
	f.TargetX, f.TargetY = &hx, &hy
	placeFleet(f, gate.X+3, gate.Y)
	UpdateFleetStationing(island, 0.1)
	if f.InOcean() || f.State != domain.FleetStateReturning {
		t.Fatalf("après la porte : zone=%q état=%s", f.Zone, f.State)
	}
	sx, sy := ocean.ExitIntoSea()
	if f.Ships[0].X != sx || f.Ships[0].Y != sy {
		t.Fatalf("position dans la mer (%.0f,%.0f), attendu (%.0f,%.0f)", f.Ships[0].X, f.Ships[0].Y, sx, sy)
	}
	for i := 0; i < 20000 && f.State != domain.FleetStateIdle; i++ {
		UpdateFleetStationing(island, 0.5)
	}
	if f.State != domain.FleetStateIdle {
		t.Fatalf("la flotte n'est jamais rentrée : état=%s pos=(%.0f,%.0f)", f.State, f.Ships[0].X, f.Ships[0].Y)
	}
}

func TestGatesNeverMove(t *testing.T) {
	// Les portes déjà posées ne bougent pas quand on ajoute des mers, et
	// restent bien espacées.
	for n := 1; n <= 200; n++ {
		x, y := ocean.GatePosition(n)
		for i := 0; i < n; i++ {
			px, py := ocean.GatePosition(i)
			if (x-px)*(x-px)+(y-py)*(y-py) < 500*500 {
				t.Fatalf("portes %d et %d trop proches", i, n)
			}
		}
	}
}

func TestSameWaters(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	cases := []struct {
		za, zb string
		sa, sb uuid.UUID
		want   bool
	}{
		{"", "", a, a, true},
		{"", "", a, b, false},
		{domain.ZoneOcean, domain.ZoneOcean, a, b, true},
		{domain.ZoneOcean, "", a, a, false},
	}
	for _, c := range cases {
		if got := ocean.SameWaters(c.za, c.sa, c.zb, c.sb); got != c.want {
			t.Errorf("%+v : %v", c, got)
		}
	}
}
