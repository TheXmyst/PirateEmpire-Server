package economy

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

func TestIslandDefenseAllDockedFleetsPlusGarrison(t *testing.T) {
	island := &domain.Island{ID: uuid.New(), Crew: map[domain.UnitType]int{
		domain.Warrior: 30, domain.Archer: 10, domain.Gunner: 0,
	}}
	low := &domain.Captain{Level: 5, SkillID: "loot_bonus"}
	high := &domain.Captain{Level: 40, SkillID: "loot_bonus"}
	f1, c1 := fleetWith(low, nil)
	f2, c2 := fleetWith(high)
	f3, c3 := fleetWith(nil)
	f1.Name, f2.Name, f3.Name = "Flotte 1", "Flotte 2", "Flotte 3"
	f1.State, f2.State = domain.FleetStateIdle, ""
	f3.State = domain.FleetStateChasingPvE // en mer : ne défend pas
	caps := append(append(c1, c2...), c3...)

	def := BuildIslandDefense(island, []domain.Fleet{*f1, *f2, *f3}, caps, time.Now())

	if len(def.Fleets) != 2 {
		t.Fatalf("flottes engagées = %d, attendu 2 (la flotte en mer ne compte pas)", len(def.Fleets))
	}
	// 3 navires des flottes 1 et 2 + 2 unités de garnison (40 hommes).
	if len(def.Fleet.Ships) != 5 || len(def.Garrison) != 2 {
		t.Fatalf("navires = %d, garnison = %d ; attendu 5 et 2", len(def.Fleet.Ships), len(def.Garrison))
	}
	if def.Captain == nil || def.Captain.Level != 40 {
		t.Fatalf("le meilleur capitaine (niveau 40) doit commander, obtenu %+v", def.Captain)
	}
	if len(def.Captain.Seconds) != 1 || def.Captain.Seconds[0].Level != 5 {
		t.Fatalf("l'autre capitaine doit être second, obtenu %+v", def.Captain.Seconds)
	}
	men := map[domain.UnitType]int{}
	for _, s := range def.Fleet.Ships {
		if !def.IsGarrison(s.ID) {
			continue
		}
		if s.FleetID == nil {
			t.Fatal("une garnison sans FleetID donnerait le bonus « contre PNJ » à l'attaquant")
		}
		men[domain.Warrior] += s.MilitiaWarriors
		men[domain.Archer] += s.MilitiaArchers
		if s.MaxHealth != float64((s.MilitiaWarriors+s.MilitiaArchers+s.MilitiaGunners)*garrisonHPPerMan) {
			t.Fatalf("PV de garnison = %v", s.MaxHealth)
		}
	}
	if men[domain.Warrior] != 30 || men[domain.Archer] != 10 {
		t.Fatalf("hommes engagés = %v, attendu 30 guerriers et 10 archers", men)
	}
	var ids []uuid.UUID
	for id := range def.Garrison {
		ids = append(ids, id)
	}
	lost := def.GarrisonLosses(ids[:1])
	if lost[domain.Warrior]+lost[domain.Archer] != 20 {
		t.Fatalf("une unité détruite = 20 hommes perdus, obtenu %v", lost)
	}
}

func TestIslandDefenseGarrisonCapped(t *testing.T) {
	island := &domain.Island{ID: uuid.New(), Crew: map[domain.UnitType]int{domain.Gunner: 1000, domain.Warrior: 500}}
	def := BuildIslandDefense(island, nil, nil, time.Now())
	if len(def.Garrison) != GarrisonMaxUnits {
		t.Fatalf("unités = %d, attendu %d", len(def.Garrison), GarrisonMaxUnits)
	}
	total := 0
	for _, u := range def.Garrison {
		for _, n := range u {
			total += n
		}
	}
	if total != GarrisonMenPerUnit*GarrisonMaxUnits {
		t.Fatalf("hommes engagés = %d", total)
	}
}

func TestIslandDefenseNobody(t *testing.T) {
	island := &domain.Island{ID: uuid.New()}
	def := BuildIslandDefense(island, nil, nil, time.Now())
	if len(def.Fleet.Ships) != 0 || def.Captain != nil {
		t.Fatalf("personne au port et pas de milice : aucun défenseur, obtenu %d navires", len(def.Fleet.Ships))
	}
}
