package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// handlers_tutorial.go : le tutoriel d'introduction.
//   GET  /tutorial          → l'étape en cours (et fait avancer le tuto si
//                             l'objectif est atteint : récompenses comprises)
//   POST /tutorial/advance  → valider une étape « manuelle » ({"id": "..."})
//   POST /tutorial/skip     → passer le tuto (toutes les récompenses restantes)

// TutorialStepDTO : l'étape telle que la voit le client.
type TutorialStepDTO struct {
	ID      string                 `json:"id"`
	Phase   int                    `json:"phase"`
	Text    string                 `json:"text"`
	Targets []string               `json:"targets"`
	Manual  bool                   `json:"manual,omitempty"`
	Reward  economy.TutorialReward `json:"reward"`
}

// TutorialResponse : où en est le joueur.
type TutorialResponse struct {
	Done  bool             `json:"done"`
	Guide string           `json:"guide"`
	Index int              `json:"index"` // étape en cours, à partir de 1
	Total int              `json:"total"`
	Step  *TutorialStepDTO `json:"step,omitempty"`
	// Completed : étapes validées par cet appel (pour le message « Bravo »).
	Completed []string `json:"completed,omitempty"`
	// Granted : récompenses données par cet appel.
	Granted *economy.TutorialReward `json:"granted,omitempty"`
}

func tutorialStepDTO(s economy.TutorialStep) *TutorialStepDTO {
	t := s.Targets
	if t == nil {
		t = []string{}
	}
	return &TutorialStepDTO{ID: s.ID, Phase: s.Phase, Text: s.Text, Targets: t, Manual: s.Manual(), Reward: s.Reward}
}

// loadTutorialState : l'état des quêtes plus le Sac et la recherche en cours.
func loadTutorialState(tx *gorm.DB, playerID uuid.UUID) (*domain.Island, *economy.TutorialPlayerState, error) {
	island, qs, err := loadQuestState(tx, playerID)
	if err != nil {
		return nil, nil, err
	}
	var rows []domain.PlayerItem
	if err := tx.Where("player_id = ? AND qty > 0", playerID).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	items := map[string]int{}
	for _, r := range rows {
		items[r.ItemID] = r.Qty
	}
	return island, &economy.TutorialPlayerState{
		QuestPlayerState: qs,
		Items:            items,
		Researching:      island.Player.ResearchingTechID,
	}, nil
}

// grantTutorialReward donne une récompense d'étape : ressources, tickets,
// objets du Sac et navire offert.
func grantTutorialReward(tx *gorm.DB, island *domain.Island, rw economy.TutorialReward) error {
	if rw.Empty() {
		return nil
	}
	if res := rw.Resources(); len(res) > 0 {
		if island.Resources == nil {
			island.Resources = map[domain.ResourceType]float64{}
		}
		for r, v := range res {
			island.Resources[r] += v
		}
		if err := saveIslandResources(tx, island); err != nil {
			return err
		}
	}
	if err := addItems(tx, island.PlayerID, rw.Items); err != nil {
		return err
	}
	if rw.Ship != "" {
		return giftShip(tx, island, rw.Ship)
	}
	return nil
}

// giftShip : un navire prêt à naviguer, rangé dans la Flotte 1.
func giftShip(tx *gorm.DB, island *domain.Island, shipType string) error {
	stats, err := economy.GetShipStats(shipType)
	if err != nil {
		return err
	}
	if err := ensurePlayerFleets(tx, island); err != nil {
		return err
	}
	var fleet domain.Fleet
	if err := tx.Where("island_id = ? AND name = ?", island.ID, "Flotte 1").First(&fleet).Error; err != nil {
		return err
	}
	ship := domain.Ship{
		ID:        uuid.New(),
		PlayerID:  island.PlayerID,
		IslandID:  island.ID,
		FleetID:   &fleet.ID,
		Name:      stats.Name,
		Type:      shipType,
		Health:    stats.MaxHealth,
		MaxHealth: stats.MaxHealth,
		State:     "Ready",
		X:         float64(island.X),
		Y:         float64(island.Y),
	}
	if err := tx.Create(&ship).Error; err != nil {
		return err
	}
	if fleet.FlagshipShipID == nil {
		if err := tx.Model(&domain.Fleet{}).Where("id = ?", fleet.ID).Update("flagship_ship_id", ship.ID).Error; err != nil {
			return err
		}
	}
	// Sans flotte active, la mer refuse d'attaquer : la Flotte 1 le devient.
	return tx.Model(&domain.Island{}).Where("id = ? AND active_fleet_id IS NULL", island.ID).
		Update("active_fleet_id", fleet.ID).Error
}

func saveTutorialProgress(tx *gorm.DB, playerID uuid.UUID, step int, done bool) error {
	return tx.Model(&domain.Player{}).Where("id = ?", playerID).
		Updates(map[string]interface{}{"tutorial_step": step, "tutorial_done": done}).Error
}

// syncTutorial fait avancer le tuto du joueur et renvoie où il en est.
func syncTutorial(tx *gorm.DB, playerID uuid.UUID) (TutorialResponse, error) {
	steps := economy.TutorialSteps()
	resp := TutorialResponse{Guide: economy.TutorialGuide(), Total: len(steps)}
	var p domain.Player
	if err := tx.Select("id", "tutorial_step", "tutorial_done").First(&p, "id = ?", playerID).Error; err != nil {
		return resp, err
	}
	if p.TutorialDone || len(steps) == 0 {
		resp.Done = true
		resp.Index = len(steps)
		return resp, nil
	}
	island, st, err := loadTutorialState(tx, playerID)
	if err != nil {
		return resp, err
	}

	var idx int
	if p.TutorialStep <= 0 {
		// Compte d'avant le tuto : il reprend à l'étape qui correspond à
		// son île, sans les récompenses des étapes déjà faites.
		idx, _ = economy.TutorialAdvance(0, st)
	} else {
		var passed []economy.TutorialStep
		idx, passed = economy.TutorialAdvance(p.TutorialStep-1, st)
		var total economy.TutorialReward
		for _, s := range passed {
			total = total.Merge(s.Reward)
			resp.Completed = append(resp.Completed, s.ID)
		}
		if err := grantTutorialReward(tx, island, total); err != nil {
			return resp, err
		}
		if !total.Empty() {
			resp.Granted = &total
		}
	}
	done := idx >= len(steps)
	if idx+1 != p.TutorialStep || done {
		if err := saveTutorialProgress(tx, playerID, idx+1, done); err != nil {
			return resp, err
		}
	}
	resp.Done = done
	if done {
		resp.Index = len(steps)
		return resp, nil
	}
	resp.Index = idx + 1
	resp.Step = tutorialStepDTO(steps[idx])
	return resp, nil
}

func tutorialPlayer(c echo.Context) (uuid.UUID, error) {
	p := auth.GetAuthenticatedPlayer(c)
	if p == nil {
		return uuid.Nil, c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	return p.ID, nil
}

// GetTutorial : GET /tutorial
func GetTutorial(c echo.Context) error {
	pid, err := tutorialPlayer(c)
	if pid == uuid.Nil {
		return err
	}
	var resp TutorialResponse
	err = repository.GetDB().Transaction(func(tx *gorm.DB) error {
		var e error
		resp, e = syncTutorial(tx, pid)
		return e
	})
	if err != nil {
		fmt.Printf("[TUTORIAL] sync failed for %s: %v\n", pid, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, resp)
}

// AdvanceTutorialRequest : l'étape que le client valide.
type AdvanceTutorialRequest struct {
	ID string `json:"id"`
}

var errTutorialNotManual = errors.New("tutorial step not manual")

// AdvanceTutorial : POST /tutorial/advance (étapes « manuelles » seulement).
func AdvanceTutorial(c echo.Context) error {
	pid, err := tutorialPlayer(c)
	if pid == uuid.Nil {
		return err
	}
	req := new(AdvanceTutorialRequest)
	if err := c.Bind(req); err != nil || req.ID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	var resp TutorialResponse
	err = repository.GetDB().Transaction(func(tx *gorm.DB) error {
		cur, err := syncTutorial(tx, pid)
		if err != nil {
			return err
		}
		if cur.Done || cur.Step == nil || cur.Step.ID != req.ID || !cur.Step.Manual {
			return errTutorialNotManual
		}
		island, _, err := loadTutorialState(tx, pid)
		if err != nil {
			return err
		}
		rw := cur.Step.Reward
		if err := grantTutorialReward(tx, island, rw); err != nil {
			return err
		}
		next := cur.Index + 1
		if err := saveTutorialProgress(tx, pid, next, next > cur.Total); err != nil {
			return err
		}
		resp, err = syncTutorial(tx, pid)
		resp.Completed = append(cur.Completed, req.ID)
		total := rw
		if cur.Granted != nil {
			total = cur.Granted.Merge(rw)
		}
		if !total.Empty() {
			resp.Granted = &total
		}
		return err
	})
	if errors.Is(err, errTutorialNotManual) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Cette étape n'est pas encore terminée"})
	}
	if err != nil {
		fmt.Printf("[TUTORIAL] advance failed for %s: %v\n", pid, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, resp)
}

// SkipTutorial : POST /tutorial/skip. Le joueur garde toutes les récompenses
// des étapes restantes (le Sloop compris).
func SkipTutorial(c echo.Context) error {
	pid, err := tutorialPlayer(c)
	if pid == uuid.Nil {
		return err
	}
	var resp TutorialResponse
	err = repository.GetDB().Transaction(func(tx *gorm.DB) error {
		cur, err := syncTutorial(tx, pid)
		if err != nil {
			return err
		}
		resp = cur
		if cur.Done {
			return nil
		}
		island, _, err := loadTutorialState(tx, pid)
		if err != nil {
			return err
		}
		var total economy.TutorialReward
		steps := economy.TutorialSteps()
		for i := cur.Index - 1; i < len(steps); i++ {
			total = total.Merge(steps[i].Reward)
		}
		if err := grantTutorialReward(tx, island, total); err != nil {
			return err
		}
		if err := saveTutorialProgress(tx, pid, len(steps)+1, true); err != nil {
			return err
		}
		if cur.Granted != nil {
			total = cur.Granted.Merge(total)
		}
		resp = TutorialResponse{Done: true, Guide: cur.Guide, Index: len(steps), Total: len(steps), Completed: cur.Completed}
		if !total.Empty() {
			resp.Granted = &total
		}
		return nil
	})
	if err != nil {
		fmt.Printf("[TUTORIAL] skip failed for %s: %v\n", pid, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, resp)
}

// tutorialWantsWreck : le joueur suit le tuto et n'a encore gagné aucun
// combat PvE : le « Navire perdu » l'attend près de son île.
func tutorialWantsWreck(db *gorm.DB, playerID uuid.UUID) bool {
	var p domain.Player
	if err := db.Select("id", "tutorial_done").First(&p, "id = ?", playerID).Error; err != nil || p.TutorialDone {
		return false
	}
	var wins int64
	if err := db.Model(&domain.PvEVictory{}).Where("player_id = ?", playerID).Count(&wins).Error; err != nil {
		return false
	}
	return wins == 0
}
