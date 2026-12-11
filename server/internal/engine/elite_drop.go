package engine

import (
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// grantEliteDrop : met le butin spécial d'une élite battue dans le Sac
// (objets) et le portefeuille de fragments du capitaine de la semaine.
func grantEliteDrop(db *gorm.DB, playerID uuid.UUID, d *economy.EliteDrop) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for id, n := range d.Items {
			if n <= 0 {
				continue
			}
			row := domain.PlayerItem{PlayerID: playerID, ItemID: id, Qty: n}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "player_id"}, {Name: "item_id"}},
				DoUpdates: clause.Assignments(map[string]interface{}{"qty": gorm.Expr("qty + ?", n)}),
			}).Create(&row).Error; err != nil {
				return err
			}
		}
		if d.Shards <= 0 || d.ShardsTpl == "" {
			return nil
		}
		var w domain.CaptainShardWallet
		if tx.Where("player_id = ? AND template_id = ?", playerID, d.ShardsTpl).First(&w).Error != nil {
			w = domain.CaptainShardWallet{ID: uuid.New(), PlayerID: playerID, TemplateID: d.ShardsTpl, Shards: d.Shards, UpdatedAt: time.Now()}
			return tx.Create(&w).Error
		}
		return tx.Model(&domain.CaptainShardWallet{}).Where("id = ?", w.ID).
			Updates(map[string]interface{}{"shards": gorm.Expr("shards + ?", d.Shards), "updated_at": time.Now()}).Error
	})
}
