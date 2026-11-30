package api

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/engine"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"gorm.io/gorm"
)

// Une victoire PvE est enregistrée (dans la transaction du combat) et
// compte pour la quête « Premier sang ».
func TestPveVictoryCountsForQuest(t *testing.T) {
	p, island := setupQuestDB(t)
	sqlDB, _ := repository.DB.DB()
	sqlDB.SetMaxOpenConns(1) // comme en production
	err := repository.DB.Transaction(func(tx *gorm.DB) error {
		_, err := engine.RecordPvEVictory(tx, p.ID, 1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_, st, err := loadQuestState(repository.DB, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.PveWins[1] != 1 {
		t.Fatalf("victoires tier 1 = %d, attendu 1", st.PveWins[1])
	}
	var got domain.Player
	repository.DB.First(&got, "id = ?", p.ID)
	if got.Reputation <= 0 {
		t.Errorf("réputation = %d", got.Reputation)
	}
	_ = island
}
