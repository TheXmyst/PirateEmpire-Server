package engine

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
)

func TestCountPvEVictoriesToday(t *testing.T) {
	db := newTestDB(t)
	if err := db.AutoMigrate(&domain.PvEVictory{}); err != nil {
		t.Fatal(err)
	}
	me, other := uuid.New(), uuid.New()
	start := economy.PveDayStart(time.Now())
	add := func(p uuid.UUID, at time.Time) {
		v := domain.PvEVictory{ID: uuid.New(), PlayerID: p, Tier: 2, CreatedAt: at}
		if err := db.Create(&v).Error; err != nil {
			t.Fatal(err)
		}
	}
	add(me, start.Add(-time.Minute))      // hier soir
	add(me, start.Add(time.Minute).UTC()) // ce matin (enregistré en UTC)
	add(me, time.Now())                   // maintenant
	add(other, time.Now())                // un autre joueur
	if n := CountPvEVictoriesToday(db, me); n != 2 {
		t.Errorf("victoires du jour : %d, attendu 2", n)
	}
	if n := CountPvEVictoriesToday(db, uuid.Nil); n != 0 {
		t.Errorf("joueur inconnu : %d", n)
	}
}
