package api

import (
	"strings"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/events"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func setupBossDB(t *testing.T) (*domain.Player, *domain.Island, *domain.Fleet) {
	t.Helper()
	p, island := setupQuestDB(t)
	if err := repository.DB.AutoMigrate(&domain.Mail{}, &domain.EventInstance{}, &domain.EventAttempt{},
		&domain.PlayerActivity{}, &domain.ChatMessage{}); err != nil {
		t.Fatal(err)
	}
	if err := events.LoadConfig("../../configs/events.json"); err != nil {
		t.Fatal(err)
	}
	events.Deliver = DeliverGrants
	events.Init(repository.DB)
	t.Cleanup(func() {
		if events.Current() != nil {
			_ = events.End(repository.DB, time.Now())
		}
	})
	f := &domain.Fleet{ID: uuid.New(), IslandID: island.ID, Name: "Flotte 1", State: domain.FleetStateIdle}
	if err := repository.DB.Create(f).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		s := domain.Ship{ID: uuid.New(), IslandID: island.ID, FleetID: &f.ID, Type: "frigate", Health: 500, MaxHealth: 500, State: "Ready"}
		if err := repository.DB.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
		f.Ships = append(f.Ships, s)
	}
	return p, island, f
}

func fleetOf(types []string, crew string) *domain.Fleet {
	f := &domain.Fleet{ID: uuid.New(), Name: "test"}
	for _, ty := range types {
		s := domain.Ship{ID: uuid.New(), FleetID: &f.ID, Type: ty, State: "Ready"}
		switch crew {
		case economy.CrewWarrior:
			s.MilitiaWarriors = 20
		case economy.CrewArcher:
			s.MilitiaArchers = 20
		case economy.CrewGunner:
			s.MilitiaGunners = 20
		}
		f.Ships = append(f.Ships, s)
	}
	return f
}

// Les dégâts suivent la progression et la tournante d'équipage compte.
func TestBossDamageScalesAndCrewRotation(t *testing.T) {
	boss := economy.BossSetup{Ship: "manowar", Crew: economy.CrewGunner, Morale: 50}
	sloops := economy.EstimateBossDamage(fleetOf([]string{"sloop", "sloop", "sloop"}, ""), nil, boss)
	galleons := economy.EstimateBossDamage(fleetOf([]string{"galleon", "galleon", "galleon"}, ""), nil, boss)
	t.Logf("3 sloops : %.0f / attaque, 3 galions : %.0f / attaque", sloops, galleons)
	if sloops <= 0 || galleons < sloops*5 { // 5x depuis le combat du 11/12/2026 (puissance de feu propre au navire)
		t.Fatalf("dégâts incohérents : sloops %.0f, galions %.0f", sloops, galleons)
	}
	strong := economy.EstimateBossDamage(fleetOf([]string{"frigate", "frigate"}, economy.CrewWarrior), nil, boss)
	weak := economy.EstimateBossDamage(fleetOf([]string{"frigate", "frigate"}, economy.CrewArcher), nil, boss)
	if strong <= weak*1.2 {
		t.Fatalf("la faiblesse du jour ne compte pas : guerriers %.0f, archers %.0f", strong, weak)
	}
	if economy.CrewBeating(economy.CrewGunner) != economy.CrewWarrior {
		t.Fatal("triangle : les guerriers battent les canonniers")
	}
}

// 3 attaques par joueur, le boss tombe, tout le monde reçoit le palier 100 %
// et le classement arrive dans la messagerie.
func TestBossFullFlowKill(t *testing.T) {
	p, island, f := setupBossDB(t)
	db := repository.DB
	now := time.Now()
	inst, err := events.Spawn(db, now, now.Add(time.Hour), true)
	if err != nil {
		t.Fatal(err)
	}
	if inst.HPMax < events.BossConfig().HP.Floor {
		t.Fatalf("PV sous le plancher : %.0f", inst.HPMax)
	}
	if economy.GetPveTargetByUUID(p.ID, inst.ID) == nil {
		t.Fatal("le boss doit être trouvable comme cible PvE")
	}
	if err := events.CanLaunch(db, p.ID, island.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		rep, _, err := events.Attack(db, p.ID, p.Username, f, nil, now)
		if err != nil || rep == nil || rep.Damage <= 0 {
			t.Fatalf("attaque %d : %v %+v", i+1, err, rep)
		}
	}
	tickets0 := ticketsOf(t, island.ID)
	// Dernière attaque : le boss n'a presque plus de PV.
	if err := events.SetHP(db, 10); err != nil {
		t.Fatal(err)
	}
	rep, _, err := events.Attack(db, p.ID, p.Username, f, nil, now)
	if err != nil || !rep.Killed || rep.AttemptsUsed != 3 {
		t.Fatalf("le boss devait tomber : %v %+v", err, rep)
	}
	if events.Current() != nil {
		t.Fatal("l'événement doit être terminé")
	}
	if got := ticketsOf(t, island.ID); got != tickets0+1 {
		t.Fatalf("ticket du palier 100 %% : %.0f -> %.0f", tickets0, got)
	}
	var item domain.PlayerItem
	if err := db.Where("player_id = ? AND item_id = ?", p.ID, "crate_gold_5k").First(&item).Error; err != nil || item.Qty != 1 {
		t.Fatalf("caisse d'or 5k attendue : %v %+v", err, item)
	}
	var m domain.Mail
	if err := db.Where("player_id = ? AND kind = ?", p.ID, "event_boss").First(&m).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.Body, "Classement des dégâts") || !strings.Contains(m.Body, "1. kevin") {
		t.Fatalf("classement absent du message :\n%s", m.Body)
	}
	// Plus de boss : plus d'attaque possible.
	if err := events.CanLaunch(db, p.ID, island.ID); err == nil {
		t.Fatal("pas de boss : l'envoi doit être refusé")
	}
}

// 4e attaque refusée ; fin au temps écoulé avec le palier atteint.
func TestBossAttemptsAndPartialTier(t *testing.T) {
	p, island, f := setupBossDB(t)
	db := repository.DB
	now := time.Now()
	if _, err := events.Spawn(db, now, now.Add(time.Hour), true); err != nil {
		t.Fatal(err)
	}
	if err := events.SetHP(db, 1_000_000); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, _, err := events.Attack(db, p.ID, p.Username, f, nil, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := events.CanLaunch(db, p.ID, island.ID); err == nil {
		t.Fatal("4e attaque : doit être refusée")
	}
	if _, _, err := events.Attack(db, p.ID, p.Username, f, nil, now); err == nil {
		t.Fatal("4e attaque à l'arrivée : doit être refusée")
	}
	// On amène le boss à 40 % de PV restants (60 % retirés) : palier 50 %.
	cur := events.Current()
	db.Model(&domain.EventInstance{}).Where("id = ?", cur.ID).Update("hp", 400_000)
	if err := events.SetHP(db, 400_000); err != nil {
		t.Fatal(err)
	}
	if events.Due(cur.EndsAt.Add(time.Second)) != events.ActEnd {
		t.Fatal("après l'heure, le boss doit se terminer")
	}
	if err := events.End(db, cur.EndsAt); err != nil {
		t.Fatal(err)
	}
	var item domain.PlayerItem
	if err := db.Where("player_id = ? AND item_id = ?", p.ID, "crate_gold_1k").First(&item).Error; err != nil || item.Qty != 2 {
		t.Fatalf("palier 50 %% : 2 caisses d'or 1k attendues : %v %+v", err, item)
	}
	var m domain.Mail
	db.Where("player_id = ? AND kind = ?", p.ID, "event_boss").First(&m)
	if !strings.Contains(m.Subject, "palier 50") {
		t.Fatalf("objet : %q", m.Subject)
	}
}
