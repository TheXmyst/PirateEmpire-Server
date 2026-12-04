package api

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func setupShopDB(t *testing.T) (*domain.Player, *domain.Island) {
	t.Helper()
	p, island := setupQuestDB(t)
	if err := economy.LoadShopConfig("../../configs/shop.json"); err != nil {
		t.Fatal(err)
	}
	if err := economy.LoadDailyRewardsConfig("../../configs/daily_rewards.json"); err != nil {
		t.Fatal(err)
	}
	if err := repository.DB.AutoMigrate(&domain.ShopGift{}, &domain.Mail{}, &domain.CaptainShardWallet{}); err != nil {
		t.Fatal(err)
	}
	return p, island
}

func ticketsOf(t *testing.T, islandID uuid.UUID) float64 {
	t.Helper()
	var isl domain.Island
	if err := repository.DB.First(&isl, "id = ?", islandID).Error; err != nil {
		t.Fatal(err)
	}
	return isl.Resources[domain.CaptainTicket]
}

func reloadPlayer(t *testing.T, id uuid.UUID) domain.Player {
	t.Helper()
	var p domain.Player
	if err := repository.DB.First(&p, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDailyRewardOncePerDay(t *testing.T) {
	p, _ := setupShopDB(t)
	code, out := questCall(t, GetDailyRewards, p, "")
	if code != 200 || out["can_claim"] != true {
		t.Fatalf("GET /daily-rewards : %d %v", code, out)
	}
	code, out = questCall(t, ClaimDailyReward, p, `{}`)
	if code != 200 {
		t.Fatalf("claim : %d %v", code, out)
	}
	if itemQty(t, p, "crate_wood_1k") != 1 || itemQty(t, p, "crate_gold_1k") != 1 {
		t.Errorf("jour 1 pas livré")
	}
	if daily := out["daily"].(map[string]interface{}); daily["can_claim"] != false {
		t.Errorf("can_claim encore vrai après le claim : %v", daily)
	}
	if code, _ := questCall(t, ClaimDailyReward, p, `{}`); code != 400 {
		t.Errorf("deuxième claim le même jour accepté : %d", code)
	}
	if got := reloadPlayer(t, p.ID); got.DailyRewardDay != 1 {
		t.Errorf("case = %d, attendu 1", got.DailyRewardDay)
	}
}

func TestDailyRewardDaySevenAndLoop(t *testing.T) {
	p, _ := setupShopDB(t)
	// 6 cases prises, dernière il y a 3 jours (un jour manqué ne fait rien perdre).
	repository.DB.Model(&domain.Player{}).Where("id = ?", p.ID).UpdateColumns(map[string]interface{}{
		"daily_reward_day": 6, "daily_reward_last_day": economy.ParisDay(time.Now().Add(-72 * time.Hour)),
	})
	code, out := questCall(t, ClaimDailyReward, p, `{}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if itemQty(t, p, "ticket_legendary") != 1 || itemQty(t, p, "ticket_ultra") != 0 {
		t.Errorf("jour 7 : il faut un ticket légendaire et pas d'UL")
	}
	if got := reloadPlayer(t, p.ID); got.DailyRewardDay != 0 {
		t.Errorf("après le jour 7 la case doit revenir à 0, got %d", got.DailyRewardDay)
	}
	// Le calendrier montre le cycle complet jusqu'à minuit.
	daily := out["daily"].(map[string]interface{})
	days := daily["days"].([]interface{})
	last := days[6].(map[string]interface{})
	if last["claimed"] != true || last["today"] != true {
		t.Errorf("case 7 : %v", last)
	}
}

func TestDailyRewardVipBonusAndTickets(t *testing.T) {
	p, island := setupShopDB(t)
	until := time.Now().Add(48 * time.Hour)
	repository.DB.Model(&domain.Player{}).Where("id = ?", p.ID).UpdateColumns(map[string]interface{}{
		"daily_reward_day": 2, "vip_until": until,
	})
	if code, out := questCall(t, ClaimDailyReward, p, `{}`); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if ticketsOf(t, island.ID) != 1 {
		t.Errorf("jour 3 : 1 ticket attendu, got %v", ticketsOf(t, island.ID))
	}
	if itemQty(t, p, "speed_1h") != 1 || itemQty(t, p, "crate_rum_500") != 1 {
		t.Errorf("bonus VIP pas livré")
	}
}

func TestShopBuyRefusedForPlayers(t *testing.T) {
	p, island := setupShopDB(t)
	code, out := questCall(t, ShopBuy, p, `{"pack_id":"tickets_10"}`)
	if code != 402 || out["error"] != msgPaymentUnavailable {
		t.Fatalf("achat d'un joueur normal : %d %v", code, out)
	}
	if ticketsOf(t, island.ID) != 0 {
		t.Errorf("un joueur normal a reçu des tickets")
	}
	other := &domain.Player{ID: uuid.New(), Username: "ami"}
	repository.DB.Create(other)
	repository.DB.Create(&domain.Island{ID: uuid.New(), PlayerID: other.ID, SeaID: uuid.New()})
	if code, _ := questCall(t, ShopGift, p, `{"pack_id":"tickets_10","to":"ami"}`); code != 402 {
		t.Errorf("cadeau d'un joueur normal : %d", code)
	}
	if code, _ := questCall(t, ShopGift, p, `{"pack_id":"tickets_10","to":"personne"}`); code != 404 {
		t.Errorf("cadeau à un joueur inconnu : %d", code)
	}
	var n int64
	repository.DB.Model(&domain.ShopGift{}).Count(&n)
	if n != 0 {
		t.Errorf("%d cadeaux enregistrés pour un joueur normal", n)
	}
}

func TestShopAdminGiftDelivers(t *testing.T) {
	admin, _ := setupShopDB(t)
	admin.IsAdmin = true
	repository.DB.Model(&domain.Player{}).Where("id = ?", admin.ID).Update("is_admin", true)
	other := &domain.Player{ID: uuid.New(), Username: "Matelot"}
	repository.DB.Create(other)
	otherIsland := &domain.Island{ID: uuid.New(), PlayerID: other.ID, SeaID: uuid.New()}
	repository.DB.Create(otherIsland)

	code, out := questCall(t, ShopGift, admin, `{"pack_id":"vip_30","to":"matelot"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	got := reloadPlayer(t, other.ID)
	if got.VipUntil == nil || time.Until(*got.VipUntil) < 29*24*time.Hour {
		t.Errorf("VIP pas activé : %v", got.VipUntil)
	}
	if itemQty(t, other, "speed_1h") != 3 {
		t.Errorf("contenu du pack VIP pas livré")
	}
	var mails []domain.Mail
	repository.DB.Where("player_id = ?", other.ID).Find(&mails)
	if len(mails) != 1 || mails[0].Kind != "gift" || mails[0].Category != "annonce" {
		t.Errorf("message de cadeau : %+v", mails)
	}
	// Un 2e VIP prolonge au lieu de remplacer.
	questCall(t, ShopGift, admin, `{"pack_id":"vip_30","to":"Matelot"}`)
	if got2 := reloadPlayer(t, other.ID); time.Until(*got2.VipUntil) < 59*24*time.Hour {
		t.Errorf("le VIP ne s'est pas prolongé : %v", got2.VipUntil)
	}
	// Tickets livrés sur l'île, ticket UL dans le Sac.
	questCall(t, ShopGift, admin, `{"pack_id":"tickets_10","to":"Matelot"}`)
	questCall(t, ShopGift, admin, `{"pack_id":"ticket_ultra_1","to":"Matelot"}`)
	if ticketsOf(t, otherIsland.ID) != 10 || itemQty(t, other, "ticket_ultra") != 1 {
		t.Errorf("tickets : %v, UL : %d", ticketsOf(t, otherIsland.ID), itemQty(t, other, "ticket_ultra"))
	}
	// L'admin peut aussi se l'offrir à lui-même avec le bouton du prix.
	if code, out := questCall(t, ShopBuy, admin, `{"pack_id":"pass_s1"}`); code != 200 {
		t.Fatalf("achat admin : %d %v", code, out)
	}
	if me := reloadPlayer(t, admin.ID); me.PassPremiumUntil == nil {
		t.Errorf("passe premium pas activé")
	}
	var n int64
	repository.DB.Model(&domain.ShopGift{}).Count(&n)
	if n != 5 {
		t.Errorf("journal des cadeaux : %d lignes, attendu 5", n)
	}
}

func TestSummonGuaranteed(t *testing.T) {
	p, island := setupShopDB(t)
	giveItems(t, p, map[string]int{"ticket_legendary": 1, "ticket_ultra": 1})
	// Sans Taverne : refusé, ticket gardé.
	if code, _ := questCall(t, SummonGuaranteed, p, `{"item_id":"ticket_legendary"}`); code != 400 {
		t.Fatalf("sans Taverne : %d", code)
	}
	if itemQty(t, p, "ticket_legendary") != 1 {
		t.Fatalf("ticket perdu sans Taverne")
	}
	repository.DB.Create(&domain.Building{ID: uuid.New(), IslandID: island.ID, Type: "Tavern", Level: 1})
	repository.DB.Model(&domain.Player{}).Where("id = ?", p.ID).UpdateColumn("pity_legendary_count", 30)

	for _, tc := range []struct{ item, rarity string }{{"ticket_legendary", "legendary"}, {"ticket_ultra", "ultra"}} {
		code, out := questCall(t, SummonGuaranteed, p, `{"item_id":"`+tc.item+`"}`)
		if code != 200 {
			t.Fatalf("%s : %d %v", tc.item, code, out)
		}
		res := out["results"].([]interface{})[0].(map[string]interface{})
		if res["rarity"] != tc.rarity {
			t.Errorf("%s : rareté %v", tc.item, res["rarity"])
		}
		if itemQty(t, p, tc.item) != 0 {
			t.Errorf("%s pas consommé", tc.item)
		}
	}
	if code, _ := questCall(t, SummonGuaranteed, p, `{"item_id":"ticket_legendary"}`); code != 400 {
		t.Errorf("tirage sans ticket accepté")
	}
	if code, _ := questCall(t, SummonGuaranteed, p, `{"item_id":"speed_1h"}`); code != 400 {
		t.Errorf("un accélérateur accepté comme ticket")
	}
	if got := reloadPlayer(t, p.ID); got.PityLegendaryCount != 30 {
		t.Errorf("la pitié des tirages normaux a bougé : %d", got.PityLegendaryCount)
	}
	var caps []domain.Captain
	repository.DB.Where("player_id = ?", p.ID).Find(&caps)
	if len(caps) != 2 {
		t.Errorf("%d capitaines, attendu 2", len(caps))
	}
}

func TestSummonGuaranteedDuplicateGivesShards(t *testing.T) {
	p, island := setupShopDB(t)
	repository.DB.Create(&domain.Building{ID: uuid.New(), IslandID: island.ID, Type: "Tavern", Level: 1})
	// Le joueur possède déjà tous les légendaires : le tirage est forcément un doublon.
	for _, tpl := range economy.GetTemplatesByRarity(domain.RarityLegendary) {
		repository.DB.Create(&domain.Captain{ID: uuid.New(), PlayerID: p.ID, TemplateID: tpl.TemplateID, Rarity: domain.RarityLegendary})
	}
	giveItems(t, p, map[string]int{"ticket_legendary": 1})
	code, out := questCall(t, SummonGuaranteed, p, `{"item_id":"ticket_legendary"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	res := out["results"].([]interface{})[0].(map[string]interface{})
	if res["is_duplicate"] != true || res["shards_granted"].(float64) != float64(economy.ShardsPerDuplicate(domain.RarityLegendary)) {
		t.Errorf("doublon : %v", res)
	}
}

func TestShopAndDailyConfigsValid(t *testing.T) {
	setupShopDB(t)
	if len(economy.DailyRewardDays()) != 7 {
		t.Errorf("le calendrier doit avoir 7 cases")
	}
	day7 := economy.DailyRewardDays()[6]
	if len(day7.Grants) != 1 || day7.Grants[0].Item != "ticket_legendary" {
		t.Errorf("jour 7 : %+v", day7.Grants)
	}
	bad := `{"tabs":[{"id":"a","name":"A"}],"packs":[{"id":"x","tab":"a","name":"X","grants":[{"res":"wood","qty":5}]}]}`
	if err := economy.LoadShopConfigData([]byte(bad)); err == nil {
		t.Errorf("un pack avec des ressources directes doit être refusé")
	}
	if err := economy.LoadShopConfig("../../configs/shop.json"); err != nil {
		t.Fatal(err)
	}
}
