package api

import (
	"fmt"
	"gorm.io/gorm/clause"
	"net/http"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

type RecruitMilitiaRequest struct {
	IslandID string `json:"island_id"`
	Warriors int    `json:"warriors"`
	Archers  int    `json:"archers"`
	Gunners  int    `json:"gunners"`
}

type RecruitMilitiaResponse struct {
	IslandID     string                  `json:"island_id"`
	MilitiaStock map[domain.UnitType]int `json:"militia_stock"`
	DoneAt       time.Time               `json:"done_at"`
}

// RecruitMilitia handles the militia recruitment request
// NOTE: Due to "no DB migration" constraint, we implement this as INSTANT recruitment for now.
func RecruitMilitia(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non authentifié"})
	}

	req := new(RecruitMilitiaRequest)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}

	if req.Warriors < 0 || req.Archers < 0 || req.Gunners < 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Quantités invalides"})
	}
	// Plafond par type : sans lui, un nombre géant fait « déborder » le calcul
	// du coût, qui devient négatif (le joueur GAGNAIT de l'or et du rhum).
	if req.Warriors > MaxRecruitPerType || req.Archers > MaxRecruitPerType || req.Gunners > MaxRecruitPerType {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("Maximum %d unités de chaque type par recrutement", MaxRecruitPerType)})
	}
	totalUnits := req.Warriors + req.Archers + req.Gunners
	if totalUnits <= 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Aucune unité à recruter"})
	}

	islandID, err := uuid.Parse(req.IslandID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "ID d'île invalide"})
	}

	db := repository.GetDB()

	var island domain.Island
	// Buildings préchargés : sans eux, le niveau de la Milice valait toujours 0
	// et son bonus de vitesse de recrutement n'était jamais appliqué.
	if err := db.Preload("Buildings").First(&island, "id = ? AND player_id = ?", islandID, player.ID).Error; err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Île introuvable ou accès refusé"})
	}

	goldCost, rumCost := militiaRecruitCost(req.Warriors, req.Archers, req.Gunners)

	if island.Resources[domain.Gold] < goldCost {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Pas assez d'Or"})
	}
	if island.Resources[domain.Rum] < rumCost {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Pas assez de Rhum"})
	}

	// Calculate duration (base 15s + 3s per unit, with bonus)
	// Same logic as client for consistency
	// TODO: Get Militia Building Level for bonus (assuming 0 for now or fetch building)
	baseDuration := 15.0
	perUnitDuration := 3.0
	rawDuration := baseDuration + float64(totalUnits)*perUnitDuration

	// Loading building for bonus would require another query or preload
	// For now, simplify or do the query if needed.
	// Let's do a quick check for Militia building level
	militiaLevel := 0
	for _, b := range island.Buildings {
		if b.Type == "Milice" {
			militiaLevel = b.Level
			break
		}
	}

	bonusPct := float64(militiaLevel) * 0.005
	if bonusPct > 0.30 {
		bonusPct = 0.30
	}
	durationSeconds := rawDuration * (1.0 - bonusPct)
	if durationSeconds < 10.0 {
		durationSeconds = 10.0
	}

	// Deduct resources
	island.Resources[domain.Gold] -= goldCost
	island.Resources[domain.Rum] -= rumCost

	// Start recruitment timer
	doneAt := time.Now().Add(time.Duration(durationSeconds) * time.Second)
	island.MilitiaRecruiting = true
	island.MilitiaRecruitDoneAt = &doneAt
	island.MilitiaRecruitWarriors = req.Warriors
	island.MilitiaRecruitArchers = req.Archers
	island.MilitiaRecruitGunners = req.Gunners

	if err := db.Omit(clause.Associations).Save(&island).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur sauvegarde"})
	}

	fmt.Printf("[MILITIA_RECRUIT] player=%s island=%s qty=%d duration=%.1fs -> started\n", player.ID, island.ID, totalUnits, durationSeconds)
	BumpQuestCounter(db, player.ID, economy.QuestCounterMilitiaRecruited, float64(totalUnits))

	return c.JSON(http.StatusOK, RecruitMilitiaResponse{
		IslandID:     island.ID.String(),
		MilitiaStock: island.Crew, // Stock hasn't changed yet
		DoneAt:       doneAt,
	})
}

// CheckIslandRecruitment checks if recruitment is finished and applies changes
// Returns true if changes were made and saved
func CheckIslandRecruitment(db *gorm.DB, island *domain.Island) bool {
	if !island.MilitiaRecruiting || island.MilitiaRecruitDoneAt == nil {
		return false
	}

	if time.Now().After(*island.MilitiaRecruitDoneAt) {
		// Apply recruitment
		island.Crew[domain.Warrior] += island.MilitiaRecruitWarriors
		island.Crew[domain.Archer] += island.MilitiaRecruitArchers
		island.Crew[domain.Gunner] += island.MilitiaRecruitGunners

		// Reset state
		island.MilitiaRecruiting = false
		island.MilitiaRecruitDoneAt = nil
		island.MilitiaRecruitWarriors = 0
		island.MilitiaRecruitArchers = 0
		island.MilitiaRecruitGunners = 0

		if err := db.Save(island).Error; err != nil {
			fmt.Printf("[CheckIslandRecruitment] Failed to save island: %v\n", err)
			return false
		}

		fmt.Printf("[MILITIA_RECRUIT] COMPLETED for island %s\n", island.ID)
		return true
	}
	return false
}

// MaxRecruitPerType : unités maximum de chaque type par recrutement (le
// curseur du jeu monte à 200).
const MaxRecruitPerType = 1000

// militiaRecruitCost : coût d'un recrutement (même formule que l'écran Milice).
// Or : 10 / 12 / 15 par guerrier / archer / canonnier. Rhum : 2 / 2 / 3.
func militiaRecruitCost(warriors, archers, gunners int) (gold, rum float64) {
	gold = float64(warriors)*10 + float64(archers)*12 + float64(gunners)*15
	rum = float64(warriors)*2 + float64(archers)*2 + float64(gunners)*3
	return gold, rum
}
