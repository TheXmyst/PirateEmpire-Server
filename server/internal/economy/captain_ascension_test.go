package economy

import (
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
	if m := TalentMultiplier(&c); m != 1.2 {
		t.Fatalf("multiplicateur %.2f", m)
	}
	if got := ComputeCaptainEffects(&c).SeaDecayReduction; got != base*1.2 {
		t.Fatalf("talent %.3f, attendu %.3f", got, base*1.2)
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
