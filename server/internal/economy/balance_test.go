package economy

import (
	"math"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

func TestIsBeginnerProtected(t *testing.T) {
	now := time.Now()
	fresh := &domain.Player{CreatedAt: now.Add(-1 * time.Hour)}
	old := &domain.Player{CreatedAt: now.Add(-73 * time.Hour)}
	forfeited := &domain.Player{CreatedAt: now.Add(-1 * time.Hour), BeginnerProtectionForfeited: true}

	cases := []struct {
		name string
		p    *domain.Player
		th   int
		want bool
	}{
		{"nouveau joueur, HdV 3", fresh, 3, true},
		{"nouveau joueur, HdV 7", fresh, 7, true},
		{"nouveau joueur, HdV 8", fresh, 8, false},
		{"compte de plus de 72 h", old, 2, false},
		{"protection perdue en attaquant", forfeited, 2, false},
		{"joueur nil", nil, 1, false},
	}
	for _, c := range cases {
		if got := IsBeginnerProtected(c.p, c.th, now); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestComputePvpLoot(t *testing.T) {
	res := map[domain.ResourceType]float64{
		domain.Wood:          12000,
		domain.Gold:          3000, // sous la réserve (HdV 2 -> 4 000)
		domain.Rum:           8000,
		domain.CaptainTicket: 50, // jamais pillé
	}
	// Cale assez grande : 25 % de (ressource - 4 000)
	loot := ComputePvpLoot(res, 2, 100000)
	if loot[domain.Wood] != 2000 || loot[domain.Rum] != 1000 {
		t.Errorf("butin inattendu: %v", loot)
	}
	if _, ok := loot[domain.Gold]; ok {
		t.Errorf("l'or sous la réserve ne doit pas être pillé: %v", loot)
	}
	if _, ok := loot[domain.CaptainTicket]; ok {
		t.Errorf("les tickets ne doivent jamais être pillés")
	}

	// Cale limitée à 1 500 : le butin est réduit au prorata
	capped := ComputePvpLoot(res, 2, 1500)
	total := capped[domain.Wood] + capped[domain.Rum]
	if total > 1500 || total < 1498 {
		t.Errorf("butin plafonné attendu ~1500, obtenu %.0f (%v)", total, capped)
	}
	if math.Abs(capped[domain.Wood]-2*capped[domain.Rum]) > 2 {
		t.Errorf("la répartition doit rester proportionnelle: %v", capped)
	}

	// Cale pleine : rien
	if len(ComputePvpLoot(res, 2, 0)) != 0 {
		t.Errorf("cale pleine: aucun butin attendu")
	}
}

func TestComputeTicketRewards(t *testing.T) {
	// Nouveau compte, premier jour, HdV 1 : ticket quotidien seulement
	r := ComputeTicketRewards("", "2026-11-25", 0, 1)
	if r.Daily != 1 || r.TownHall != 0 || r.NewTownHallL != 1 || r.NewDailyDay != "2026-11-25" {
		t.Errorf("cas 1: %+v", r)
	}
	// Même jour, HdV passé de 1 à 4 : 3 niveaux x 2 tickets
	r = ComputeTicketRewards("2026-11-25", "2026-11-25", 1, 4)
	if r.Daily != 0 || r.TownHall != 6 || r.NewTownHallL != 4 {
		t.Errorf("cas 2: %+v", r)
	}
	// Compte existant jamais récompensé, HdV 10 : rattrapage des niveaux 2 à 10
	r = ComputeTicketRewards("", "2026-11-26", 0, 10)
	if r.Daily != 1 || r.TownHall != 18 || r.Total() != 19 {
		t.Errorf("cas 3: %+v", r)
	}
	// Rien de nouveau
	r = ComputeTicketRewards("2026-11-26", "2026-11-26", 10, 10)
	if r.Total() != 0 {
		t.Errorf("cas 4: %+v", r)
	}
}

func TestRumConsumptionRebalance(t *testing.T) {
	perHour := ComputeRumConsumption(1, false) * 3600
	if math.Abs(perHour-72) > 0.01 {
		t.Errorf("conso par navire attendue 72/h, obtenu %.2f", perHour)
	}
}

func TestShippedConfigsProgressionPlan(t *testing.T) {
	if err := LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatalf("buildings.json: %v", err)
	}
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatalf("ships.json: %v", err)
	}

	// Plan de progression (novembre 2026) : production x1,15 par niveau,
	// coûts et chronos en tables (tools/balance/generate_buildings.py).
	d, _ := GetBuildingStats("Distillerie", 10)
	if d.Production != 106 {
		t.Errorf("Distillerie niv. 10: attendu 106/h, obtenu %.0f", d.Production)
	}
	s, _ := GetBuildingStats("Scierie", 1)
	if s.Production != 240 {
		t.Errorf("Scierie niv. 1: attendu 240/h, obtenu %.0f", s.Production)
	}
	th, _ := GetBuildingStats("Hôtel de Ville", 10)
	if th.Cost[domain.Gold] != 13000 {
		t.Errorf("HdV niv. 10: attendu 13000 or, obtenu %.0f", th.Cost[domain.Gold])
	}
	if th.BuildTime != 6*time.Hour {
		t.Errorf("HdV niv. 10: attendu 6 h, obtenu %s", th.BuildTime)
	}
	th1, _ := GetBuildingStats("Hôtel de Ville", 1)
	if th1.BuildTime != 10*time.Second {
		t.Errorf("HdV niv. 1: attendu 10 s, obtenu %s", th1.BuildTime)
	}
	th30, err := GetBuildingStats("Hôtel de Ville", 30)
	if err != nil || th30.BuildTime != 6*24*time.Hour {
		t.Errorf("HdV niv. 30: attendu 6 jours, obtenu %v (%v)", th30, err)
	}
	// Chaque niveau coûte plus que le précédent, pour tous les bâtiments.
	for _, b := range BuildingTypes() {
		prev := 0.0
		for lvl := 1; lvl <= 30; lvl++ {
			st, err := GetBuildingStats(b, lvl)
			if err != nil {
				break
			}
			tot := st.Cost[domain.Wood] + st.Cost[domain.Stone] + st.Cost[domain.Gold]
			if tot < prev {
				t.Errorf("%s niv. %d moins cher que le niveau précédent", b, lvl)
			}
			prev = tot
		}
	}
	// Le Sloop est désormais le navire le plus rapide
	sloop, _ := GetShipStats("sloop")
	frigate, _ := GetShipStats("frigate")
	if sloop.BaseSpeed <= frigate.BaseSpeed {
		t.Errorf("le Sloop (%.1f) doit être plus rapide que la Frégate (%.1f)", sloop.BaseSpeed, frigate.BaseSpeed)
	}
	if ShipCargoCapacity("frigate") != frigate.CargoCapacity {
		t.Errorf("la cale doit venir de ships.json")
	}
}

func TestNodeHarvestRate(t *testing.T) {
	cases := []struct {
		res      domain.ResourceType
		richness float64
		minutes  float64
		want     float64
	}{
		{domain.Wood, 1.0, 0, 0.3},
		{domain.Gold, 1.0, 0, 0.2},
		{domain.Rum, 1.0, 0, 0.2},
		{domain.Gold, 1.5, 200, 0.6}, // richesse max x bonus max (x2)
		{domain.Stone, 0, 50, 0.45},  // richesse inconnue = 1,0 ; bonus x1,5
	}
	for _, c := range cases {
		if got := NodeHarvestRatePerSec(c.res, c.richness, c.minutes); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s richesse=%.1f min=%.0f : attendu %.3f, obtenu %.3f", c.res, c.richness, c.minutes, c.want, got)
		}
	}
	// Un nœud d'or rapporte au moins 720 or/h par point de force de récolte
	if h := NodeHarvestRatePerSec(domain.Gold, 1.0, 0) * 3600; math.Abs(h-720) > 1e-6 {
		t.Errorf("or/h minimum attendu 720, obtenu %.0f", h)
	}
}

func TestPvpTargetBlockReason(t *testing.T) {
	now := time.Now()
	target := &domain.Island{
		Player:    domain.Player{CreatedAt: now.Add(-time.Hour)},
		Buildings: []domain.Building{{Type: "Hôtel de Ville", Level: 3}},
	}
	attacker := &domain.Player{}
	if PvpTargetBlockReason(attacker, target, now) == "" {
		t.Errorf("un débutant doit être protégé")
	}
	if PvpTargetBlockReason(&domain.Player{IsAdmin: true}, target, now) != "" {
		t.Errorf("un admin doit pouvoir tester")
	}
	target.Player.CreatedAt = now.Add(-100 * time.Hour)
	if PvpTargetBlockReason(attacker, target, now) != "" {
		t.Errorf("après 72 h, la cible doit être attaquable")
	}
	shield := now.Add(time.Hour)
	target.ProtectedUntil = &shield
	if PvpTargetBlockReason(attacker, target, now) == "" {
		t.Errorf("le bouclier de paix doit bloquer")
	}
}
