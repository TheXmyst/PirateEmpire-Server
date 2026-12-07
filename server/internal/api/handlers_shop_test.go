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
	if err := repository.DB.AutoMigrate(&domain.ShopGift{}, &domain.Mail{}, &domain.CaptainShardWallet{}, &domain.PlayerPeriodCounter{}, &domain.PlayerPeriodClaim{}); err != nil {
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

// atParis : fixe l'heure du calendrier (midi à Paris, le jour donné).
func atParis(t *testing.T, day string) {
	t.Helper()
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		t.Fatal(err)
	}
	old := shopNow
	shopNow = func() time.Time { return d.Add(11 * time.Hour) } // 12 h à Paris en hiver
	t.Cleanup(func() { shopNow = old })
}

func setDaily(t *testing.T, p *domain.Player, taken int, last string) {
	t.Helper()
	repository.DB.Model(&domain.Player{}).Where("id = ?", p.ID).UpdateColumns(map[string]interface{}{
		"daily_reward_day": taken, "daily_reward_last_day": last,
	})
}

func TestDailyRewardOncePerDay(t *testing.T) {
	p, _ := setupShopDB(t)
	atParis(t, "2026-12-07") // lundi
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

func TestDailyRewardSevenDaysInARow(t *testing.T) {
	p, _ := setupShopDB(t)
	// Lundi 07/12 -> dimanche 13/12, une connexion par jour.
	for i := 0; i < 7; i++ {
		atParis(t, time.Date(2026, 12, 7+i, 0, 0, 0, 0, time.UTC).Format("2006-01-02"))
		if code, out := questCall(t, ClaimDailyReward, p, `{}`); code != 200 {
			t.Fatalf("jour %d : %d %v", i+1, code, out)
		}
	}
	if itemQty(t, p, "ticket_legendary") != 1 || itemQty(t, p, "ticket_ultra") != 0 {
		t.Errorf("7 jours d'affilée : il faut un ticket légendaire et pas d'UL")
	}
	_, out := questCall(t, GetDailyRewards, p, "")
	days := out["days"].([]interface{})
	if last := days[6].(map[string]interface{}); last["claimed"] != true {
		t.Errorf("case 7 : %v", last)
	}
	// Lundi suivant : le calendrier repart à la case 1.
	atParis(t, "2026-12-14")
	if code, _ := questCall(t, ClaimDailyReward, p, `{}`); code != 200 {
		t.Fatalf("lundi suivant refusé")
	}
	if got := reloadPlayer(t, p.ID); got.DailyRewardDay != 1 {
		t.Errorf("après la remise à zéro : case %d, attendu 1", got.DailyRewardDay)
	}
}

func TestDailyRewardMissedDayLosesLegendary(t *testing.T) {
	p, _ := setupShopDB(t)
	// Lundi et mardi, puis mercredi sauté, puis jeudi -> dimanche.
	for _, d := range []int{7, 8, 10, 11, 12, 13} {
		atParis(t, time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02"))
		if code, out := questCall(t, ClaimDailyReward, p, `{}`); code != 200 {
			t.Fatalf("%d/12 : %d %v", d, code, out)
		}
		if d == 10 {
			_, out := questCall(t, GetDailyRewards, p, "")
			if out["last_reachable"] != false {
				t.Errorf("après un jour sauté, le jour 7 ne doit plus être atteignable : %v", out["last_reachable"])
			}
		}
	}
	if got := reloadPlayer(t, p.ID); got.DailyRewardDay != 6 {
		t.Errorf("dimanche : case %d, attendu 6", got.DailyRewardDay)
	}
	if itemQty(t, p, "ticket_legendary") != 0 {
		t.Errorf("ticket légendaire donné malgré un jour sauté")
	}
}

func TestDailyRewardVipBonusAndTickets(t *testing.T) {
	p, island := setupShopDB(t)
	atParis(t, "2026-12-09") // mercredi, cases 1 et 2 prises lundi et mardi
	setDaily(t, p, 2, "2026-12-08")
	repository.DB.Model(&domain.Player{}).Where("id = ?", p.ID).Update("vip_until", shopNow().Add(48*time.Hour))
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

func TestDailyRewardStatePure(t *testing.T) {
	// Semaine précédente : remise à zéro.
	st := economy.ComputeDailyRewardState(5, "2026-12-06", "2026-12-07", 7)
	if st.Taken != 0 || st.Next != 1 || !st.CanClaim || st.DaysLeft != 7 || !st.LastReachable {
		t.Errorf("lundi après une semaine : %+v", st)
	}
	// Jeudi, rien de pris : 4 jours restants, jour 7 impossible.
	st = economy.ComputeDailyRewardState(0, "", "2026-12-10", 7)
	if st.DaysLeft != 4 || st.LastReachable {
		t.Errorf("jeudi sans case : %+v", st)
	}
	// Dimanche, 6 cases prises jusqu'à samedi : le jour 7 est possible.
	st = economy.ComputeDailyRewardState(6, "2026-12-12", "2026-12-13", 7)
	if !st.CanClaim || st.Next != 7 || !st.LastReachable {
		t.Errorf("dimanche avec 6 cases : %+v", st)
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
	hasLegendary := false
	for _, g := range economy.DailyRewardGrants(7, 1, nil) {
		hasLegendary = hasLegendary || g.Item == "ticket_legendary"
	}
	if !hasLegendary {
		t.Errorf("jour 7 : %+v", economy.DailyRewardGrants(7, 1, nil))
	}
	// Le contenu grandit avec l'Hôtel de Ville.
	if gs := economy.DailyRewardGrants(1, 30, nil); len(gs) == 0 || gs[0].Item != "crate_wood_25k" || gs[0].Qty != 2 {
		t.Errorf("jour 1 à HdV 30 : %+v", gs)
	}
	if len(economy.MonthlyMilestones()) != 4 {
		t.Errorf("carnet du mois : 4 paliers attendus")
	}
	bad := `{"tabs":[{"id":"a","name":"A"}],"packs":[{"id":"x","tab":"a","name":"X","grants":[{"res":"wood","qty":5}]}]}`
	if err := economy.LoadShopConfigData([]byte(bad)); err == nil {
		t.Errorf("un pack avec des ressources directes doit être refusé")
	}
	if err := economy.LoadShopConfig("../../configs/shop.json"); err != nil {
		t.Fatal(err)
	}
}

func TestProductionBoostItem(t *testing.T) {
	p, island := setupShopDB(t)
	var saw domain.Building
	repository.DB.Where("island_id = ? AND type = ?", island.ID, "Scierie").First(&saw)
	var th domain.Building
	repository.DB.Where("island_id = ? AND type = ?", island.ID, "Hôtel de Ville").First(&th)
	giveItems(t, p, map[string]int{"boost_prod_24h": 2, "boost_prod_48h": 1})

	if code, _ := questCall(t, UseItem, p, `{"item_id":"boost_prod_24h"}`); code != 400 {
		t.Errorf("boost sans bâtiment accepté : %d", code)
	}
	if code, _ := questCall(t, UseItem, p, `{"item_id":"boost_prod_24h","building_id":"`+th.ID.String()+`"}`); code != 400 {
		t.Errorf("boost sur l'Hôtel de Ville accepté : %d", code)
	}
	if itemQty(t, p, "boost_prod_24h") != 2 {
		t.Fatalf("boost consommé malgré un refus")
	}
	code, out := questCall(t, UseItem, p, `{"item_id":"boost_prod_24h","building_id":"`+saw.ID.String()+`"}`)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	var got domain.Building
	repository.DB.First(&got, "id = ?", saw.ID)
	if got.BoostUntil == nil || got.BoostPercent != 50 {
		t.Fatalf("boost pas posé : %+v", got)
	}
	left := time.Until(*got.BoostUntil)
	if left < 23*time.Hour || left > 25*time.Hour {
		t.Errorf("boost de %v, attendu 24 h", left)
	}
	// Un 48 h en plus : le temps s'ajoute, le bonus reste à 50 %.
	questCall(t, UseItem, p, `{"item_id":"boost_prod_48h","building_id":"`+saw.ID.String()+`"}`)
	repository.DB.First(&got, "id = ?", saw.ID)
	if left := time.Until(*got.BoostUntil); left < 71*time.Hour || left > 73*time.Hour || got.BoostPercent != 50 {
		t.Errorf("après 24 h + 48 h : %v à %v %%", left, got.BoostPercent)
	}
	if itemQty(t, p, "boost_prod_24h") != 1 || itemQty(t, p, "boost_prod_48h") != 0 {
		t.Errorf("objets mal retirés")
	}
}

func TestDailyRewardFollowsTownHall(t *testing.T) {
	p, island := setupShopDB(t)
	repository.DB.Model(&domain.Building{}).Where("island_id = ? AND type = ?", island.ID, "Hôtel de Ville").Update("level", 12)
	var th domain.Building
	if repository.DB.Where("island_id = ? AND type = ?", island.ID, "Hôtel de Ville").First(&th).Error != nil {
		repository.DB.Create(&domain.Building{ID: uuid.New(), IslandID: island.ID, Type: "Hôtel de Ville", Level: 12})
	}
	atParis(t, "2026-12-07")
	_, out := questCall(t, GetDailyRewards, p, "")
	day1 := out["days"].([]interface{})[0].(map[string]interface{})["grants"].([]interface{})[0].(map[string]interface{})
	if day1["item"] != "crate_wood_5k" || day1["qty"].(float64) != 2 {
		t.Errorf("aperçu jour 1 à HdV 12 : %v", day1)
	}
	if code, out := questCall(t, ClaimDailyReward, p, `{}`); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if itemQty(t, p, "crate_wood_5k") != 2 {
		t.Errorf("jour 1 à HdV 12 : 2 caisses de 5k attendues")
	}
}

func TestMonthlyLogbook(t *testing.T) {
	p, island := setupShopDB(t)
	// 7 connexions du 1er au 7 décembre (deux semaines du calendrier).
	for d := 1; d <= 7; d++ {
		atParis(t, time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02"))
		if d == 6 {
			if code, _ := questCall(t, ClaimMonthlyReward, p, `{"days":7}`); code != 400 {
				t.Errorf("palier 7 pris avec 5 jours : %d", code)
			}
		}
		if code, out := questCall(t, ClaimDailyReward, p, `{}`); code != 200 {
			t.Fatalf("%d/12 : %d %v", d, code, out)
		}
	}
	_, out := questCall(t, GetDailyRewards, p, "")
	if out["month_days"].(float64) != 7 || out["month"] != "2026-12" {
		t.Fatalf("carnet : %v %v", out["month"], out["month_days"])
	}
	before := ticketsOf(t, island.ID)
	code, out := questCall(t, ClaimMonthlyReward, p, `{"days":7}`)
	if code != 200 {
		t.Fatalf("palier 7 : %d %v", code, out)
	}
	if ticketsOf(t, island.ID)-before != 3 {
		t.Errorf("palier 7 : 3 tickets attendus")
	}
	if code, _ := questCall(t, ClaimMonthlyReward, p, `{"days":7}`); code != 400 {
		t.Errorf("palier 7 pris deux fois")
	}
	if code, _ := questCall(t, ClaimMonthlyReward, p, `{"days":14}`); code != 400 {
		t.Errorf("palier 14 pris avec 7 jours")
	}
	// Janvier : le carnet repart de zéro.
	atParis(t, "2027-01-01")
	_, out = questCall(t, GetDailyRewards, p, "")
	if out["month_days"].(float64) != 0 {
		t.Errorf("janvier : %v jours", out["month_days"])
	}
}
