package engine

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
)

// Le butin d'une élite arrive dans le Sac et le portefeuille de fragments,
// et s'ajoute à ce qu'on a déjà.
func TestGrantEliteDrop(t *testing.T) {
	db := newTestDB(t)
	if err := db.AutoMigrate(&domain.PlayerItem{}, &domain.CaptainShardWallet{}); err != nil {
		t.Fatal(err)
	}
	pid := uuid.New()
	d := economy.EliteDrop{Items: map[string]int{"mat_kraken_tear": 6}, ShardsTpl: "sailor_john", Shards: 6}
	for i := 0; i < 2; i++ {
		if err := grantEliteDrop(db, pid, &d); err != nil {
			t.Fatal(err)
		}
	}
	var it domain.PlayerItem
	if err := db.Where("player_id = ? AND item_id = ?", pid, "mat_kraken_tear").First(&it).Error; err != nil || it.Qty != 12 {
		t.Fatalf("Larmes : %d %v", it.Qty, err)
	}
	var w domain.CaptainShardWallet
	if err := db.Where("player_id = ? AND template_id = ?", pid, "sailor_john").First(&w).Error; err != nil || w.Shards != 12 {
		t.Fatalf("fragments : %d %v", w.Shards, err)
	}
}
