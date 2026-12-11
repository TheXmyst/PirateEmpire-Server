package economy

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/ocean"
	"github.com/google/uuid"
)

func loadPveTestConfigs(t *testing.T) {
	t.Helper()
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadPveConfig("../../configs/pve.json"); err != nil {
		t.Fatal(err)
	}
}

// Nombre de cibles : 0,6 par île, entre 20 et 36, réparti sur 9 paliers
// (30/22/15/10/8/6/4/3/2 %, au moins 1 par palier).
func TestSeaTargetCounts(t *testing.T) {
	loadPveTestConfigs(t)
	cases := map[int]int{0: 20, 10: 20, 30: 20, 50: 30, 80: 36}
	for islands, want := range cases {
		if got := SeaTargetCount(islands); got != want {
			t.Errorf("%d îles : %d cibles, attendu %d", islands, got, want)
		}
	}
	for n, want := range map[int][]int{
		20: {6, 4, 3, 2, 1, 1, 1, 1, 1},
		30: {11, 6, 4, 3, 2, 1, 1, 1, 1},
		36: {14, 7, 5, 3, 2, 2, 1, 1, 1},
	} {
		if got := SeaTierCounts(n); !reflect.DeepEqual(got, want) {
			t.Errorf("répartition de %d : %v, attendu %v", n, got, want)
		}
	}
}

// Deux joueurs de la même mer voient les mêmes cibles ; un joueur d'une autre
// mer en voit d'autres. Les cibles sont écartées ; gros paliers et élites en haute mer.
func TestSharedSeaTargets(t *testing.T) {
	loadPveTestConfigs(t)
	sea, other := uuid.New(), uuid.New()
	var islands []IslandPos
	islands = append(islands, seaSlotsForTest()[:50]...) // mer pleine (50 îles)
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	ta := GetSeaPveTargets(a, sea, islands)
	tb := GetSeaPveTargets(b, sea, nil)
	tc := GetSeaPveTargets(c, other, nil)
	want := SeaTargetCount(len(islands)) + ElitesPerSea()
	if len(ta) != want || len(ta) != len(tb) {
		t.Fatalf("cibles : %d et %d, attendu %d", len(ta), len(tb), want)
	}
	for i := range ta {
		if ta[i].ID != tb[i].ID {
			t.Fatalf("les deux joueurs ne voient pas les mêmes cibles")
		}
	}
	if len(tc) > 0 && tc[0].ID == ta[0].ID {
		t.Errorf("une autre mer partage les cibles")
	}
	sc := GetPveConfig().Sea
	close := 0
	for i, x := range ta {
		ring := math.Max(math.Abs(x.RealX), math.Abs(x.RealY))
		if isHighSea(x.Tier, x.Elite != "") {
			// haute mer (11/12/2026) : anneau autour des îles, loin du passage
			if ring < sc.HighSeaInner-1 || ring > sc.HighSeaOuter+1 {
				t.Errorf("palier %d (élite %q) hors de la haute mer : %.0f, %.0f", x.Tier, x.Elite, x.RealX, x.RealY)
			}
			if math.Hypot(x.RealX-ocean.SeaGateX, x.RealY-ocean.SeaGateY) < 0.6*sc.GateClearance {
				t.Errorf("cible collée au passage : %.0f, %.0f", x.RealX, x.RealY)
			}
		} else if ring > sc.HalfSize {
			t.Errorf("cible hors de la mer : %.0f, %.0f", x.RealX, x.RealY)
		}
		if z := GetPveTier(x.Tier).ZoneRadius; z > 0 && math.Hypot(x.RealX, x.RealY) > z+1 {
			t.Errorf("palier %d hors de sa zone (%.0f > %.0f)", x.Tier, math.Hypot(x.RealX, x.RealY), z)
		}
		for _, y := range ta[i+1:] {
			// écart visé = spacing ; relâché au pire à 60 % quand la mer est pleine
			if math.Hypot(x.RealX-y.RealX, x.RealY-y.RealY) < 0.6*sc.Spacing {
				close++
			}
		}
	}
	if close > 0 {
		t.Errorf("%d paires de cibles à moins de %.0f", close, 0.6*sc.Spacing)
	}
	// Un joueur d'une autre mer ne peut pas viser une cible de cette mer.
	if GetPveTargetByUUID(c, ta[0].ID) != nil {
		t.Errorf("cible visible depuis une autre mer")
	}
}

// Premier arrivé, premier servi : une cible coulée disparaît pour tous,
// on sait qui l'a coulée, et elle réapparaît après respawn_minutes.
func TestConsumeSharedTarget(t *testing.T) {
	loadPveTestConfigs(t)
	sea := uuid.New()
	a, b := uuid.New(), uuid.New()
	targets := GetSeaPveTargets(a, sea, nil)
	GetSeaPveTargets(b, sea, nil)
	victim := targets[0]
	ConsumePveTargetBy(a, victim.ID.String(), "Barbe-Grise")
	if GetPveTargetByUUID(b, victim.ID) != nil {
		t.Fatalf("la cible coulée par A est encore visible par B")
	}
	if by := SunkBy(b, victim.ID); by != "Barbe-Grise" {
		t.Errorf("coulée par %q, attendu Barbe-Grise", by)
	}
	if n := len(GetSeaPveTargets(b, sea, nil)); n != len(targets)-1 {
		t.Errorf("%d cibles juste après, attendu %d (réapparition différée)", n, len(targets)-1)
	}
	// On avance le temps : la cible réapparaît.
	pveCacheMutex.Lock()
	p := pvePools[sea]
	for i := range p.Pending {
		p.Pending[i].At = time.Now().Add(-time.Second)
	}
	pveCacheMutex.Unlock()
	if n := len(GetSeaPveTargets(b, sea, nil)); n != len(targets) {
		t.Errorf("%d cibles après le délai, attendu %d", n, len(targets))
	}
}

// Une flotte bien trop forte pour le palier ne touche que 25 % du butin.
func TestPveRewardFactor(t *testing.T) {
	loadPveTestConfigs(t)
	fleet := func(types ...string) *domain.Fleet {
		f := &domain.Fleet{}
		for _, s := range types {
			f.Ships = append(f.Ships, domain.Ship{Type: s})
		}
		return f
	}
	cases := []struct {
		f    *domain.Fleet
		tier int
		want float64
	}{
		{fleet("sloop", "sloop"), 1, 1},
		{fleet("brigantine"), 1, 1},
		{fleet("sloop", "frigate"), 1, 0.25},
		{fleet("galleon"), 2, 0.25},
		{fleet("galleon"), 3, 1},
		{fleet("manowar"), 3, 0.25},
		{fleet("manowar"), 4, 1},
		// paliers 5+ : navire conseillé galion (5, 6) puis vaisseau de guerre
		{fleet("manowar"), 5, 1},
		{fleet("manowar"), 9, 1},
		{fleet("frigate"), 9, 1},
	}
	for _, c := range cases {
		if got := PveRewardFactor(c.f, c.tier); got != c.want {
			t.Errorf("%v sur palier %d : %.2f, attendu %.2f", c.f.Ships, c.tier, got, c.want)
		}
	}
	loot := map[domain.ResourceType]float64{domain.Gold: 1000, domain.Wood: 500, domain.CaptainTicket: 1}
	ScaleLoot(loot, 0.25)
	if loot[domain.Gold] != 250 || loot[domain.Wood] != 125 || loot[domain.CaptainTicket] != 1 {
		t.Errorf("butin réduit : %v", loot)
	}
}

// seaSlotsForTest : une mer pleine (nid d'abeille de 220 sur ±800, comme
// api/sea_slots.go), soit environ 50 îles.
func seaSlotsForTest() []IslandPos {
	var out []IslandPos
	row := 0
	for y := -800.0; y <= 800; y += 220 * math.Sqrt(3) / 2 {
		off := 0.0
		if row%2 == 1 {
			off = 110
		}
		for x := -800 + off; x <= 800; x += 220 {
			out = append(out, IslandPos{X: x, Y: y})
		}
		row++
	}
	return out
}
