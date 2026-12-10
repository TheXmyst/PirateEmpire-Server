package api

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func setupAscension(t *testing.T) (*domain.Player, *domain.Island, *domain.Captain) {
	t.Helper()
	p, island := setupQuestDB(t)
	db := repository.GetDB()
	if err := db.AutoMigrate(&domain.CaptainShardWallet{}); err != nil {
		t.Fatal(err)
	}
	if err := economy.LoadCaptainStatsConfig("../../configs/captain_stats.json"); err != nil {
		t.Fatal(err)
	}
	if err := economy.LoadAscensionConfig("../../configs/captain_ascension.json"); err != nil {
		t.Fatal(err)
	}
	cpt := &domain.Captain{ID: uuid.New(), PlayerID: p.ID, TemplateID: "sailor_john", Name: "John le Matelot",
		Rarity: domain.RarityCommon, Level: 1, Stars: 5, SkillID: "nav_morale_decay_reduction"}
	if err := db.Create(cpt).Error; err != nil {
		t.Fatal(err)
	}
	economy.SetDevWeekCaptain(p.ID, "sailor_john")
	t.Cleanup(func() { economy.SetDevWeekCaptain(p.ID, "") })
	return p, island, cpt
}

func setShards(t *testing.T, p *domain.Player, tpl string, n int) {
	t.Helper()
	db := repository.GetDB()
	var w domain.CaptainShardWallet
	if db.Where("player_id = ? AND template_id = ?", p.ID, tpl).First(&w).Error != nil {
		w = domain.CaptainShardWallet{ID: uuid.New(), PlayerID: p.ID, TemplateID: tpl}
	}
	w.Shards = n
	if err := db.Save(&w).Error; err != nil {
		t.Fatal(err)
	}
}

func shardsOf(p *domain.Player, tpl string) int {
	var w domain.CaptainShardWallet
	repository.GetDB().Where("player_id = ? AND template_id = ?", p.ID, tpl).First(&w)
	return w.Shards
}

func reloadCaptain(t *testing.T, id uuid.UUID) domain.Captain {
	t.Helper()
	var c domain.Captain
	if err := repository.GetDB().First(&c, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAscendCaptainFlow(t *testing.T) {
	p, island, cpt := setupAscension(t)
	db := repository.GetDB()
	body := `{"captain_id":"` + cpt.ID.String() + `"}`

	// Rien en poche : refusé, rien ne bouge.
	if code, out := questCall(t, AscendCaptain, p, body); code != 400 {
		t.Fatalf("sans matériaux : %d %v", code, out)
	}

	// Commun -> peu commun : 80 fragments, 30 Larmes, 20 000 or.
	setShards(t, p, "sailor_john", 85)
	giveItems(t, p, map[string]int{"mat_kraken_tear": 31})
	var is domain.Island
	db.First(&is, "id = ?", island.ID)
	is.Resources[domain.Gold] = 25000
	if err := saveIslandResources(db, &is); err != nil {
		t.Fatal(err)
	}
	if code, out := questCall(t, AscendCaptain, p, body); code != 200 {
		t.Fatalf("montée : %d %v", code, out)
	}
	c := reloadCaptain(t, cpt.ID)
	if c.Rarity != domain.RarityUncommon || c.Stars != 5 || c.AscStars != 0 {
		t.Fatalf("après montée : %s %d %d", c.Rarity, c.Stars, c.AscStars)
	}
	if shardsOf(p, "sailor_john") != 5 || itemQty(t, p, "mat_kraken_tear") != 1 {
		t.Fatalf("coût : %d fragments, %d Larmes", shardsOf(p, "sailor_john"), itemQty(t, p, "mat_kraken_tear"))
	}
	db.First(&is, "id = ?", island.ID)
	if is.Resources[domain.Gold] != 5000 {
		t.Fatalf("or : %.0f", is.Resources[domain.Gold])
	}

	// Pas de nouvelle montée sans les 5 étoiles de couleur.
	setShards(t, p, "sailor_john", 10000)
	giveItems(t, p, map[string]int{"mat_kraken_tear": 1000})
	if code, _ := questCall(t, AscendCaptain, p, body); code != 400 {
		t.Fatalf("étoiles de couleur vides : %d", code)
	}

	// Demi-étoiles : 8, 8, 15, 15, 23, 23, 30, 30, 38, 38 fragments (base 15).
	up := `{"captain_id":"` + cpt.ID.String() + `"}`
	spent := 0
	for i := 0; i < economy.MaxAscStars; i++ {
		before := shardsOf(p, "sailor_john")
		if code, out := questCall(t, UpgradeCaptainStars, p, up); code != 200 {
			t.Fatalf("demi-étoile %d : %d %v", i+1, code, out)
		}
		spent += before - shardsOf(p, "sailor_john")
	}
	if spent != 228 {
		t.Fatalf("demi-étoiles : %d fragments", spent)
	}
	if code, _ := questCall(t, UpgradeCaptainStars, p, up); code != 400 {
		t.Fatal("11e demi-étoile acceptée")
	}

	// Plus le capitaine de la semaine : refusé.
	economy.SetDevWeekCaptain(p.ID, "old_salt")
	db.First(&is, "id = ?", island.ID)
	is.Resources[domain.Gold] = 1e7
	saveIslandResources(db, &is)
	if code, out := questCall(t, AscendCaptain, p, body); code != 400 {
		t.Fatalf("pas capitaine de la semaine : %d %v", code, out)
	}
	economy.SetDevWeekCaptain(p.ID, "sailor_john")
	if code, out := questCall(t, AscendCaptain, p, body); code != 200 {
		t.Fatalf("peu commun -> rare : %d %v", code, out)
	}
	if c := reloadCaptain(t, cpt.ID); c.Rarity != domain.RarityRare || c.AscStars != 0 {
		t.Fatalf("rare attendu : %s %d", c.Rarity, c.AscStars)
	}
}

// Un capitaine d'origine (non monté) garde ses étoiles jaunes classiques.
func TestUpgradeStarsNativeUnchanged(t *testing.T) {
	p, _, cpt := setupAscension(t)
	repository.GetDB().Model(cpt).Update("stars", 0)
	setShards(t, p, "sailor_john", 10)
	if code, out := questCall(t, UpgradeCaptainStars, p, `{"captain_id":"`+cpt.ID.String()+`"}`); code != 200 {
		t.Fatalf("étoile : %d %v", code, out)
	}
	if c := reloadCaptain(t, cpt.ID); c.Stars != 1 || c.AscStars != 0 || shardsOf(p, "sailor_john") != 0 {
		t.Fatalf("étoile jaune : %d %d", c.Stars, c.AscStars)
	}
}
