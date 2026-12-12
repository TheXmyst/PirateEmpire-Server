package economy

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

func loadAscensionForTest(t *testing.T) {
	t.Helper()
	if err := LoadItemsConfig("../../configs/items.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadCaptainStatsConfig("../../configs/captain_stats.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadAscensionConfig("../../configs/captain_ascension.json"); err != nil {
		t.Fatal(err)
	}
}

// Chaque capitaine passe une fois par cycle de 40 semaines, jamais deux
// semaines de suite (même au changement de cycle), et le tirage ne change pas
// d'un appel à l'autre.
func TestWeekCaptainRotation(t *testing.T) {
	loadAscensionForTest(t)
	n := len(AllCaptainTemplatesSorted())
	if n != 40 {
		t.Fatalf("capitaines : %d, attendu 40", n)
	}
	prev := ""
	for cycle := 0; cycle < 5; cycle++ {
		seen := map[string]bool{}
		for i := 0; i < n; i++ {
			w := cycle*n + i
			c, ok := WeekCaptainByIndex(w)
			if !ok {
				t.Fatal("pas de capitaine")
			}
			again, _ := WeekCaptainByIndex(w)
			if again.TemplateID != c.TemplateID {
				t.Fatal("tirage non reproductible")
			}
			if seen[c.TemplateID] {
				t.Fatalf("cycle %d : %s deux fois", cycle, c.TemplateID)
			}
			if c.TemplateID == prev {
				t.Fatalf("semaine %d : %s deux semaines de suite", w, c.TemplateID)
			}
			seen[c.TemplateID], prev = true, c.TemplateID
		}
	}
}

// La semaine change le lundi à 0 h, heure de Paris.
func TestAscensionWeekBoundaries(t *testing.T) {
	loadAscensionForTest(t)
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("fuseau Europe/Paris absent")
	}
	sun := time.Date(2026, 12, 13, 23, 59, 0, 0, paris)
	mon := time.Date(2026, 12, 14, 0, 1, 0, 0, paris)
	a, _, endA := AscensionWeek(sun)
	b, startB, _ := AscensionWeek(mon)
	if a != 0 || b != 1 {
		t.Fatalf("semaines %d / %d, attendu 0 / 1", a, b)
	}
	if !endA.Equal(startB) || startB.Weekday() != time.Monday || startB.Hour() != 0 {
		t.Fatalf("fin %v, début %v", endA, startB)
	}
	// Été : toujours 7 jours calendaires par semaine.
	j, _, _ := AscensionWeek(time.Date(2027, 7, 5, 0, 30, 0, 0, paris))
	if j != 30 {
		t.Fatalf("5 juillet 2027 : semaine %d, attendu 30", j)
	}
}

// Monter ne fait jamais baisser les stats ni le bonus de flotte, et chaque
// demi-étoile les fait monter.
func TestAscensionNeverLowersStats(t *testing.T) {
	loadAscensionForTest(t)
	c := domain.Captain{TemplateID: "sailor_john", Rarity: domain.RarityCommon, Level: 40, Stars: 5}
	prevHP, prevNaval := ComputeCaptainStats(&c).Base.HP, ComputeNavalBonuses(c).NavalHPBonusPct
	for {
		to, ok := NextRarity(c.Rarity)
		if !ok {
			break
		}
		c.Rarity, c.AscStars = to, 0
		for h := 0; h <= MaxAscStars; h++ {
			c.AscStars = h
			hp, naval := ComputeCaptainStats(&c).Base.HP, ComputeNavalBonuses(c).NavalHPBonusPct
			if hp <= prevHP && !(h == 0 && hp == prevHP) {
				t.Fatalf("%s %d demi-étoiles : PV %d <= %d", to, h, hp, prevHP)
			}
			if naval < prevNaval {
				t.Fatalf("%s %d demi-étoiles : bonus de flotte %.4f < %.4f", to, h, naval, prevNaval)
			}
			prevHP, prevNaval = hp, naval
		}
	}
	if c.Rarity != domain.RarityLR || prevNaval > MaxNavalHPBonusPct+1e-9 {
		t.Fatalf("fin : %s, bonus %.4f", c.Rarity, prevNaval)
	}
	// Un UL à 5 étoiles garde exactement son bonus d'avant (12,5 %).
	ul := domain.Captain{TemplateID: "scarlet_widow", Rarity: domain.RarityUltra, Stars: 5}
	if got := ComputeNavalBonuses(ul).NavalHPBonusPct; got != 0.125 {
		t.Fatalf("UL 5 étoiles : %.4f", got)
	}
}

func TestTalentMultiplierAndHalfStarCost(t *testing.T) {
	loadAscensionForTest(t)
	c := domain.Captain{TemplateID: "sailor_john", Rarity: domain.RarityCommon, Level: 80, SkillID: "nav_morale_decay_reduction"}
	base := ComputeCaptainEffects(&c).SeaDecayReduction
	c.Rarity = domain.RarityRare // 2 raretés gagnées
	if m := TalentMultiplier(&c); math.Abs(m-1.3) > 1e-9 {
		t.Fatalf("multiplicateur %.2f", m)
	}
	if got := ComputeCaptainEffects(&c).SeaDecayReduction; math.Abs(got-math.Round(base*1.3*1000)/1000) > 1e-9 {
		t.Fatalf("talent %.3f, attendu %.3f", got, base*1.3)
	}
	// Chaque demi-étoile de couleur ajoute 1,5 %.
	c.AscStars = 4
	if m := TalentMultiplier(&c); math.Abs(m-1.36) > 1e-9 {
		t.Fatalf("multiplicateur avec 4 demi-étoiles %.3f", m)
	}
	// Un rare d'origine n'a pas de bonus.
	native := domain.Captain{TemplateID: "red_isabella", Rarity: domain.RarityRare}
	if TalentMultiplier(&native) != 1 || IsAscended(&native) {
		t.Fatal("un rare d'origine n'est pas monté")
	}
	// Demi-étoiles d'un LR : 45, 45, 90, 90, ... 225, 225 = 1350 au total.
	total := 0
	for h := 0; h < MaxAscStars; h++ {
		n, err := HalfStarCost(domain.RarityLR, h)
		if err != nil {
			t.Fatal(err)
		}
		total += n
	}
	if total != 1350 {
		t.Fatalf("total LR %d", total)
	}
	if _, err := HalfStarCost(domain.RarityLR, MaxAscStars); err == nil {
		t.Fatal("au maximum : erreur attendue")
	}
}

// Tous les talents ont une famille, et l'Éveil grandit à chaque rareté.
func TestAwakening(t *testing.T) {
	loadAscensionForTest(t)
	n := 0
	for _, templates := range captainTemplates {
		for _, tpl := range templates {
			n++
			if TalentFamily(tpl.SkillID) == "" {
				t.Fatalf("talent %q sans famille", tpl.SkillID)
			}
		}
	}
	if n < 40 {
		t.Fatalf("%d modèles seulement", n)
	}
	c := domain.Captain{TemplateID: "sailor_john", Rarity: domain.RarityCommon, Level: 80, SkillID: "warrior_damage_bonus"}
	if AwakeningLines(&c) != nil || AwakeningEffects(&c).FleetDamagePct != 0 {
		t.Fatal("pas d'Éveil sans montée")
	}
	before := ComputeCaptainEffects(&c).FleetDamagePct
	c.Rarity = domain.RarityLR // 6 raretés gagnées
	if got := AwakeningEffects(&c).FleetDamagePct; math.Abs(got-0.06) > 1e-9 {
		t.Fatalf("Éveil combat LR %.3f", got)
	}
	if got := ComputeCaptainEffects(&c).FleetDamagePct; math.Abs(got-before-0.06) > 1e-9 {
		t.Fatalf("Éveil pas compté dans les effets : %.3f", got)
	}
	lines := AwakeningLines(&c)
	if len(lines) != 1 || lines[0] != "Dégâts de toute la flotte +6 %" {
		t.Fatalf("lignes d'Éveil : %v", lines)
	}
	// Le talent (lignes) n'inclut pas l'Éveil.
	for _, l := range CaptainEffectLines(&c) {
		if strings.Contains(l, "toute la flotte") {
			t.Fatalf("l'Éveil apparaît dans le talent : %v", l)
		}
	}
	// Second : la moitié.
	adm := domain.Captain{TemplateID: "red_isabella", Rarity: domain.RarityRare, SkillID: "loot_bonus", Level: 1}
	adm.Seconds = []domain.Captain{c}
	if got := ComputeCaptainEffects(&adm).FleetDamagePct; math.Abs(got-halfPct(before+0.06)) > 1e-9 {
		t.Fatalf("second : %.3f", got)
	}
}

// Monter (10 demi-étoiles -> 0 dans la rareté suivante) ne fait jamais
// baisser le talent.
func TestTalentNeverDropsWhenAscending(t *testing.T) {
	loadAscensionForTest(t)
	c := domain.Captain{TemplateID: "sailor_john", Rarity: domain.RarityUncommon, AscStars: MaxAscStars}
	full := TalentMultiplier(&c)
	c.Rarity, c.AscStars = domain.RarityRare, 0
	if TalentMultiplier(&c) < full-1e-9 {
		t.Fatalf("le talent baisse à la montée : %.3f -> %.3f", full, TalentMultiplier(&c))
	}
}

func TestPctFormat(t *testing.T) {
	for v, want := range map[float64]string{0.12: "12 %", 0.115: "11,5 %", 0.1365: "13,7 %", 0.06: "6 %"} {
		if got := pct(v); got != want {
			t.Fatalf("pct(%v) = %q, attendu %q", v, got, want)
		}
	}
}
