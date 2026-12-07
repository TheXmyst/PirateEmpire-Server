package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

func loadGearConfigs(t *testing.T) {
	t.Helper()
	if err := LoadItemsConfig("../../configs/items.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadCaptainStatsConfig("../../configs/captain_stats.json"); err != nil {
		t.Fatal(err)
	}
}

func TestCommonEquipmentInCatalog(t *testing.T) {
	loadGearConfigs(t)
	seen := map[string]bool{}
	for _, d := range ItemDefs() {
		if d.Category != ItemCategoryEquipment {
			continue
		}
		if d.Equipment.Rarity == "common" {
			seen[d.Equipment.Slot] = true
		}
		if len(EquipmentLines(d.Equipment)) == 0 {
			t.Errorf("%s : aucune ligne de bonus", d.ID)
		}
	}
	for _, s := range EquipmentSlots {
		if !seen[s] {
			t.Errorf("pas de pièce commune pour l'emplacement %s", s)
		}
	}
}

func TestEquipmentValidation(t *testing.T) {
	bad := `{"items":[{"id":"x","name":"X","category":"equipment","equipment":{"slot":"hat","rarity":"common"}}]}`
	if err := LoadItemsConfigData([]byte(bad)); err == nil {
		t.Fatal("emplacement inconnu accepté")
	}
	loadGearConfigs(t) // remet le vrai catalogue
}

func TestCaptainStatsGrowAndGear(t *testing.T) {
	loadGearConfigs(t)
	c1 := &domain.Captain{TemplateID: "sailor_john", Rarity: domain.RarityCommon, Level: 1}
	s1 := ComputeCaptainStats(c1)
	if s1.Base.HP != 400 || s1.Base.Atk != 40 || s1.Profile != "Équilibré" {
		t.Fatalf("niveau 1 commun : %+v", s1)
	}
	c80 := &domain.Captain{TemplateID: "sailor_john", Rarity: domain.RarityCommon, Level: 80, Stars: 5}
	s80 := ComputeCaptainStats(c80)
	if s80.Base.HP != 1920 { // 400 x 4 x 1,20
		t.Fatalf("niveau 80, 5 étoiles : PV %d", s80.Base.HP)
	}
	ul := ComputeCaptainStats(&domain.Captain{TemplateID: "storm_king", Rarity: domain.RarityUltra, Level: 1})
	if ul.Profile != "Bretteur" || ul.Base.Atk <= s1.Base.Atk {
		t.Fatalf("UL bretteur : %+v", ul)
	}

	c1.Equipment = map[string]string{SlotWeapon: "eq_common_weapon", SlotNecklace: "eq_common_necklace"}
	g := ComputeCaptainStats(c1)
	if g.Gear.Atk != 10 || g.Gear.HP != 100 || g.Total.Atk != 50 || g.Total.HP != 500 {
		t.Fatalf("équipement : %+v", g)
	}
	if len(g.EquipSlots) != 2 || g.EquipSlots[0] != SlotWeapon || g.Power <= s1.Power {
		t.Fatalf("emplacements / puissance : %+v", g)
	}
}

func TestEquipmentFleetBonusAndSeconds(t *testing.T) {
	loadGearConfigs(t)
	gear := map[string]string{
		SlotWeapon: "eq_common_weapon", SlotArms: "eq_common_arms", SlotLegs: "eq_common_legs",
		SlotNecklace: "eq_common_necklace", SlotEarrings: "eq_common_earrings",
	}
	// Talent sans effet sur ces bonus, pour ne voir que l'équipement.
	adm := &domain.Captain{SkillID: "departure_morale_bonus", Level: 1, Equipment: gear}
	e := ComputeCaptainEffects(adm)
	if !near(e.FleetDamagePct, 0.02) || !near(e.DamageTakenReduction, 0.02) || !near(e.SpeedPct, 0.02) ||
		!near(e.HPPct, 0.03) || !near(e.LootPct, 0.03) || !near(e.HarvestPct, 0.03) {
		t.Fatalf("amiral équipé : %+v", e)
	}
	// Un second équipé ne donne que la moitié (arrondie à l'inférieur).
	bare := &domain.Captain{SkillID: "departure_morale_bonus", Level: 1}
	bare.Seconds = []domain.Captain{{SkillID: "departure_morale_bonus", Level: 1, Equipment: gear}}
	e2 := ComputeCaptainEffects(bare)
	if !near(e2.FleetDamagePct, 0.01) || !near(e2.HPPct, 0.01) || !near(e2.LootPct, 0.01) {
		t.Fatalf("second équipé : %+v", e2)
	}
}

func TestTalentLinesIgnoreEquipment(t *testing.T) {
	loadGearConfigs(t)
	c := &domain.Captain{SkillID: "departure_morale_bonus", Level: 1}
	before := len(CaptainEffectLines(c))
	c.Equipment = map[string]string{SlotWeapon: "eq_common_weapon"}
	if got := len(CaptainEffectLines(c)); got != before {
		t.Fatalf("l'équipement apparaît dans le talent : %d lignes au lieu de %d", got, before)
	}
}
