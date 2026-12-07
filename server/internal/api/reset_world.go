package api

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"gorm.io/gorm"
)

// WipeAllProgress remet TOUS les joueurs au départ, en gardant les comptes
// (pseudo, mot de passe, droits admin), les îles (position) , les amis et le
// chat. Utilisé par `admin_tool wipe-progress` quand l'économie change trop
// pour garder les anciennes progressions. À lancer serveur ARRÊTÉ : le serveur
// garde le monde en mémoire et réécrirait l'ancien état par-dessus.
//
// Renvoie le nombre de joueurs remis à zéro.
func WipeAllProgress(db *gorm.DB) (int, error) {
	now := time.Now()
	startJSON, err := json.Marshal(economy.StartingResources())
	if err != nil {
		return 0, err
	}

	var players []domain.Player
	err = db.Transaction(func(tx *gorm.DB) error {
		// 1. Tout ce qui se gagne en jouant disparaît.
		for _, model := range []interface{}{
			&domain.Building{}, &domain.Ship{}, &domain.Fleet{}, &domain.Captain{},
			&domain.CaptainShardWallet{}, &domain.PvPInterceptCooldown{}, &domain.PvEVictory{},
			&domain.PvPVictory{}, &domain.PlayerQuestClaim{}, &domain.PlayerCounter{}, &domain.PlayerPeriodCounter{}, &domain.PlayerDailyPicks{}, &domain.PlayerPeriodClaim{}, &domain.PlayerItem{},
			&domain.GuildMember{}, &domain.Guild{}, &domain.GuildInvite{},
		} {
			if err := tx.Where("1 = 1").Delete(model).Error; err != nil {
				return fmt.Errorf("delete %T: %w", model, err)
			}
		}

		// 2. Les îles repartent de zéro, au même endroit.
		if err := tx.Model(&domain.Island{}).Where("1 = 1").Updates(map[string]interface{}{
			"level":                    1,
			"resources":                startJSON,
			"crew":                     []byte("{}"),
			"last_updated":             now,
			"protected_until":          nil,
			"active_fleet_id":          nil,
			"militia_recruiting":       false,
			"militia_recruit_done_at":  nil,
			"militia_recruit_warriors": 0,
			"militia_recruit_archers":  0,
			"militia_recruit_gunners":  0,
		}).Error; err != nil {
			return fmt.Errorf("reset islands: %w", err)
		}

		// 3. Les joueurs aussi (le compte reste, la protection débutant repart).
		if err := tx.Model(&domain.Player{}).Where("1 = 1").Updates(map[string]interface{}{
			"created_at":                      now,
			"unlocked_techs":                  []byte("[]"),
			"researching_tech_id":             "",
			"research_finish_time":            time.Time{},
			"research_total_duration_seconds": 0,
			"pity_legendary_count":            0,
			"pity_rare_count":                 0,
			"pity_ultra_count":                0,
			"last_reset_at":                   nil,
			"daily_shard_exchange_count":      0,
			"daily_shard_exchange_day":        "",
			"beginner_protection_forfeited":   false,
			"last_daily_ticket_day":           "",
			"town_hall_tickets_level":         0,
			"guild_ticket":                    1,
			"guild_id":                        nil,
			"reputation":                      0,
			"quest_captain_pulls":             0,
			"quest_militia_recruited":         0,
			"quest_fleets_sent":               0,
			"quest_fleets_stationed":          0,
			"quest_chat_messages":             0,
			"quest_harvested":                 0,
			"quest_speedups_used":             0,
			"tutorial_step":                   1,
			"tutorial_done":                   false,
		}).Error; err != nil {
			return fmt.Errorf("reset players: %w", err)
		}

		// 4. Le cadeau de départ, comme pour un nouveau compte.
		if err := tx.Find(&players).Error; err != nil {
			return err
		}
		for _, p := range players {
			if err := addItems(tx, p.ID, economy.StartingItems()); err != nil {
				return fmt.Errorf("starting items for %s: %w", p.Username, err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}

	// 5. Les 3 flottes vides de départ.
	var islands []domain.Island
	if err := db.Find(&islands).Error; err != nil {
		return len(players), err
	}
	for i := range islands {
		if err := ensurePlayerFleets(db, &islands[i]); err != nil {
			return len(players), fmt.Errorf("fleets for island %s: %w", islands[i].ID, err)
		}
	}
	return len(players), nil
}
