package economy

import (
	"math/rand"
	"os"
	"reflect"
	"testing"
)

func loadForgeTestConfigs(t *testing.T) {
	t.Helper()
	if err := LoadItemsConfig("../../configs/items.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadForgeConfig("../../configs/forge.json"); err != nil {
		t.Fatal(err)
	}
}

// Le fichier livré = les valeurs par défaut (règles de Kevin, 07/12/2026).
func TestForgeConfigFile(t *testing.T) {
	data, err := os.ReadFile("../../configs/forge.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { forgeConfig = defaultForgeConfig() }()
	if err := LoadForgeConfigData(data); err != nil {
		t.Fatal(err)
	}
	if got, want := GetForgeConfig(), defaultForgeConfig(); !reflect.DeepEqual(got, want) {
		t.Errorf("forge.json diffère des valeurs par défaut :\n%+v\n%+v", got, want)
	}
	want := map[string]struct {
		to     string
		chance float64
		pearls int
	}{
		EquipCommon: {EquipUncommon, 1, 10}, EquipUncommon: {EquipRare, 0.9, 30},
		EquipRare: {EquipEpic, 0.75, 90}, EquipEpic: {EquipLegendary, 0.15, 270},
	}
	for from, w := range want {
		r, ok := ForgeRule(from)
		if !ok || r.To != w.to || r.Chance != w.chance || r.Pearls != w.pearls {
			t.Errorf("%s : %+v", from, r)
		}
	}
	if _, ok := ForgeRule(EquipLegendary); ok {
		t.Error("une légendaire ne doit pas se fusionner")
	}
	for name, js := range map[string]string{
		"rareté inconnue": `{"building":"Forge","min_level":1,"fusions":[{"from":"ultra","chance":1,"pearls":1}]}`,
		"légendaire":      `{"building":"Forge","min_level":1,"fusions":[{"from":"legendary","chance":1,"pearls":1}]}`,
		"chance > 1":      `{"building":"Forge","min_level":1,"fusions":[{"from":"common","chance":1.5,"pearls":1}]}`,
		"doublon":         `{"building":"Forge","min_level":1,"fusions":[{"from":"common","chance":1,"pearls":1},{"from":"common","chance":1,"pearls":1}]}`,
	} {
		if err := LoadForgeConfigData([]byte(js)); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
}

// Catalogue : 6/5/4/3/2 pièces par emplacement, du commun au légendaire, et
// toutes les pièces d'une rareté ont la même force (à l'arrondi près).
func TestEquipmentCatalog(t *testing.T) {
	loadForgeTestConfigs(t)
	want := map[string]int{EquipCommon: 6, EquipUncommon: 5, EquipRare: 4, EquipEpic: 3, EquipLegendary: 2}
	count := map[[2]string]int{}
	power := map[[2]string][]float64{}
	for _, d := range ItemDefs() {
		if d.Category != ItemCategoryEquipment {
			continue
		}
		k := [2]string{d.Equipment.Slot, d.Equipment.Rarity}
		count[k]++
		power[k] = append(power[k], float64(StatPower(d.Equipment.Stats)))
	}
	for _, s := range EquipmentSlots {
		prev := 0.0
		for _, r := range EquipmentRarities {
			k := [2]string{s, r}
			if count[k] != want[r] {
				t.Errorf("%s %s : %d pièces, attendu %d", s, r, count[k], want[r])
			}
			lo, hi := power[k][0], power[k][0]
			for _, p := range power[k] {
				if p < lo {
					lo = p
				}
				if p > hi {
					hi = p
				}
			}
			if hi > lo*1.15 {
				t.Errorf("%s %s : forces de %.0f à %.0f", s, r, lo, hi)
			}
			if lo <= prev {
				t.Errorf("%s %s : pas plus fort que la rareté d'avant (%.0f <= %.0f)", s, r, lo, prev)
			}
			prev = lo
		}
	}
	// Les 5 pièces d'origine sont toujours là, inchangées.
	if d, ok := EquipmentOf("eq_common_weapon"); !ok || d.Name != "Sabre rouillé" || d.Equipment.Stats.Atk != 10 {
		t.Errorf("Sabre rouillé : %+v", d)
	}
}

// Une fusion donne une pièce du même emplacement à la rareté au-dessus, avec
// la bonne chance de réussite.
func TestForgeRoll(t *testing.T) {
	loadForgeTestConfigs(t)
	rng := rand.New(rand.NewSource(1))
	for id, chance := range map[string]float64{"eq_common_weapon": 1, "eq_uncommon_arms_1": 0.9, "eq_rare_legs_1": 0.75, "eq_epic_necklace_1": 0.15} {
		src, _ := EquipmentOf(id)
		ok, n := 0, 4000
		seen := map[string]bool{}
		for i := 0; i < n; i++ {
			got, err := ForgeRoll(id, rng)
			if err != nil {
				t.Fatal(err)
			}
			if got == "" {
				continue
			}
			ok++
			seen[got] = true
			d, _ := EquipmentOf(got)
			if d.Equipment.Slot != src.Equipment.Slot || d.Equipment.Rarity != NextEquipmentRarity(src.Equipment.Rarity) {
				t.Fatalf("%s -> %s (%s %s)", id, got, d.Equipment.Slot, d.Equipment.Rarity)
			}
		}
		if r := float64(ok) / float64(n); r < chance-0.03 || r > chance+0.03 {
			t.Errorf("%s : %.2f de réussite, attendu %.2f", id, r, chance)
		}
		if len(seen) != len(ForgeCandidates(id)) {
			t.Errorf("%s : %d pièces différentes obtenues sur %d possibles", id, len(seen), len(ForgeCandidates(id)))
		}
	}
	if _, err := ForgeRoll("eq_legendary_weapon_1", rng); err == nil {
		t.Error("fusion d'une légendaire acceptée")
	}
}
