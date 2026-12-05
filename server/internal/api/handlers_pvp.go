package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/ocean"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// PvpTargetDTO matches the client-side PveTarget struct expectations
type PvpTargetDTO struct {
	ID      string   `json:"id"`
	X       float64  `json:"x"`
	Y       float64  `json:"y"`
	Tier    int      `json:"tier"`
	Name    string   `json:"name"`
	Speed   float64  `json:"speed,omitempty"`
	IsFleet bool     `json:"is_fleet"`
	FleetID string   `json:"fleet_id,omitempty"`
	TargetX *float64 `json:"target_x,omitempty"`
	TargetY *float64 `json:"target_y,omitempty"`
	// Protected : visible mais pas attaquable (protection débutant, bouclier,
	// membre de ma guilde).
	Protected bool `json:"protected,omitempty"`
	// Ally : "guild" (même guilde, jamais attaquable) ou "friend" (ami, reste
	// attaquable). Vide sinon.
	Ally string `json:"ally,omitempty"`
	// SeaName : mer d'origine (seulement dans l'océan primordial).
	SeaName string `json:"sea_name,omitempty"`
}

// GetPvpTargetsResponse response structure
type GetPvpTargetsResponse struct {
	Targets []PvpTargetDTO `json:"targets"`
}

// GetPvpTargets returns a list of attackable players near the user
func GetPvpTargets(c echo.Context) error {
	// Get authenticated player
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non authentifié"})
	}

	// Load player's island to get coordinates
	db := repository.GetDB()
	var island domain.Island
	if err := db.Where("player_id = ?", player.ID).First(&island).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}

	// Get targets : ?zone=ocean pour la vue de l'océan primordial.
	var targets []economy.PvpTarget
	var err error
	if c.QueryParam("zone") == domain.ZoneOcean {
		my, _ := ocean.GateOf(island.SeaID)
		names := map[uuid.UUID]string{}
		for _, g := range ocean.Gates() {
			names[g.SeaID] = g.SeaName
		}
		targets, err = economy.GetOceanTargets(player.ID, my.X, my.Y, names)
	} else {
		targets, err = economy.GetPvpTargets(player.ID, island.SeaID, island.X, island.Y)
	}
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur lors de la recherche de cibles"})
	}

	// Alliés : mes amis et les membres de ma guilde.
	var myGuild *uuid.UUID
	var me domain.Player
	if err := db.Select("id, guild_id").First(&me, "id = ?", player.ID).Error; err == nil {
		myGuild = me.GuildID
	}
	var friendIDs []uuid.UUID
	db.Model(&domain.Friend{}).Where("player_id = ?", player.ID).Pluck("friend_id", &friendIDs)
	isFriend := make(map[uuid.UUID]bool, len(friendIDs))
	for _, id := range friendIDs {
		isFriend[id] = true
	}

	// Map to DTO for client compatibility (Client uses PveTarget struct with specific JSON tags)
	dtos := make([]PvpTargetDTO, len(targets))
	for i, t := range targets {
		id := t.IslandID.String()
		if t.IsFleet && t.FleetID != nil {
			id = t.FleetID.String()
		}
		dtos[i] = PvpTargetDTO{
			ID:        id,
			X:         float64(t.X),
			Y:         float64(t.Y),
			Tier:      t.TownHallLvl, // Map TH Level to Tier
			Name:      t.PlayerName,  // Map PlayerName to Name
			IsFleet:   t.IsFleet,
			TargetX:   t.TargetX,
			TargetY:   t.TargetY,
			Speed:     t.Speed,
			Protected: t.Protected,
			SeaName:   t.SeaName,
		}
		if t.FleetID != nil {
			dtos[i].FleetID = t.FleetID.String()
		}
		switch {
		case myGuild != nil && t.GuildID != nil && *t.GuildID == *myGuild:
			dtos[i].Ally = "guild"
			dtos[i].Protected = true
		case isFriend[t.PlayerID]:
			dtos[i].Ally = "friend"
		}
	}

	// Diagnostic log
	ids := make([]string, 0, len(dtos))
	for _, t := range dtos {
		ids = append(ids, t.ID)
	}
	fmt.Printf("[DIAGNOSTIC] requester=%s (admin=%v), count_islands_returned=%d, ids=%v\n",
		player.ID.String(), player.IsAdmin, len(dtos), ids)

	return c.JSON(http.StatusOK, GetPvpTargetsResponse{
		Targets: dtos,
	})
}

// AttackPvpRequest request structure
type AttackPvpRequest struct {
	TargetIslandID string `json:"target_island_id"`
	FleetID        string `json:"fleet_id"`
}

// AttackPvpResponse response structure
type AttackPvpResponse struct {
	CombatResult dto.CombatResultDTO `json:"combat_result"`
	Loot         map[string]float64  `json:"loot"`
}

// AttackPvp handles PvP combat initiation
func AttackPvp(c echo.Context) error {
	// 1. Auth & Input Validation
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non authentifié"})
	}

	var req AttackPvpRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}

	attackerFleetID, err := uuid.Parse(req.FleetID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "ID de flotte invalide"})
	}

	targetIslandID, err := uuid.Parse(req.TargetIslandID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "ID d'île cible invalide"})
	}

	db := repository.GetDB()
	tx := db.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// 2. Load Attacker Fleet (Must own it)
	var fromIsland domain.Island
	if err := tx.Where("player_id = ?", player.ID).First(&fromIsland).Error; err != nil {
		tx.Rollback()
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Votre île est introuvable"})
	}

	var attackerFleet domain.Fleet
	if err := tx.Preload("Ships").Where("id = ? AND island_id = ?", attackerFleetID, fromIsland.ID).First(&attackerFleet).Error; err != nil {
		tx.Rollback()
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Flotte introuvable ou ne vous appartient pas"})
	}

	// Validate Attacker
	if isValid, _, msg := economy.ValidateFleetForCombat(&attackerFleet); !isValid {
		tx.Rollback()
		return c.JSON(http.StatusBadRequest, map[string]string{"error": msg})
	}

	// 3. Load Defender Island & Fleet (with Buildings for protection check)
	var targetIsland domain.Island
	if err := tx.Preload("Player").Preload("Buildings").First(&targetIsland, "id = ?", targetIslandID).Error; err != nil {
		tx.Rollback()
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Cible introuvable"})
	}

	// Self-attack check
	if targetIsland.PlayerID == player.ID {
		tx.Rollback()
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Vous ne pouvez pas vous attaquer vous-même"})
	}

	if msg := crossSeaBlock(&fromIsland, &attackerFleet, &targetIsland); msg != "" {
		tx.Rollback()
		return c.JSON(http.StatusForbidden, map[string]string{"error": msg})
	}

	// Protections (bouclier de paix + protection débutant)
	if status, msg, ok := checkPvpTargetable(player, &targetIsland); !ok {
		tx.Rollback()
		return c.JSON(status, map[string]string{"error": msg})
	}

	// Niveau d'HdV du défenseur (réserve protégée du pillage)
	defenderTH := economy.TownHallLevel(&targetIsland)

	// Attaquer un joueur fait perdre sa propre protection débutant
	forfeitBeginnerProtection(tx, player)

	// 4. Determine Defender Logic
	// Check for Active Fleet docked at home
	var defenderFleet domain.Fleet
	var defenderCaptain *domain.Captain
	hasDefenderFleet := false

	if targetIsland.ActiveFleetID != nil {
		var f domain.Fleet
		if err := tx.Preload("Ships").First(&f, "id = ?", *targetIsland.ActiveFleetID).Error; err == nil {
			// Check if fleet is available (not locked, not away)
			if f.LockedUntil == nil || time.Now().After(*f.LockedUntil) {
				// Fleet defends!
				defenderFleet = f
				hasDefenderFleet = true

				// Get Captain
				var caps []domain.Captain
				tx.Where("player_id = ?", targetIsland.PlayerID).Find(&caps)
				defenderCaptain = economy.FleetCaptain(&f, caps)
			}
		}
	}

	// If no fleet, generate Militia Fleet (Abstract representation)
	if !hasDefenderFleet {
		// Verify militia count
		// For now simple implementation: Tier 1 NPC Fleet equivalent if Militia > 0
		// Better: Generate Militia Fleet based on targetIsland.MilitiaWarriors...
		// V1 Simplification: Generate Weak Militia Fleet based on TH level
		defenderFleet = economy.GenerateNpcFleet(1, "militia_"+targetIslandID.String())
		defenderFleet.Name = "Milice locale"
	}

	// 5. Execute Combat
	// Get Attacker Captain
	var attackerCaps []domain.Captain
	tx.Where("player_id = ?", player.ID).Find(&attackerCaps)
	attackerCaptain := economy.FleetCaptain(&attackerFleet, attackerCaps)

	// Simulate Engagement
	engResult := economy.ComputeEngagementMorale(attackerFleet, defenderFleet, attackerCaptain, defenderCaptain)

	// Fight!
	combatRes, err := economy.ExecuteNavalCombat(&attackerFleet, &defenderFleet, attackerCaptain, defenderCaptain, engResult, time.Now().UnixNano())
	if err != nil {
		tx.Rollback()
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur combat"})
	}

	// 6. Apply Results
	// Destroy ships hard deletion (Attacker only - Defender real ships only if fleet defended)
	for _, id := range combatRes.ShipsDestroyedA {
		economy.DestroyShipHard(tx, id)
	}
	if hasDefenderFleet {
		for _, id := range combatRes.ShipsDestroyedB {
			economy.DestroyShipHard(tx, id)
		}
	}

	// 7. Loot Logic (Winner = Fleet A)
	loot := make(map[string]float64)
	if combatRes.Winner == "fleet_a" {
		// Butin : 25 % au-dessus de la réserve, plafonné par la cale libre
		_, _, freeCargo := economy.ComputeFleetPayload(&attackerFleet)
		for res, stolen := range economy.ComputePvpLoot(targetIsland.Resources, defenderTH, freeCargo) {
			loot[string(res)] = stolen
			targetIsland.Resources[res] -= stolen
			fromIsland.Resources[res] += stolen
		}

		// Apply Peace Shield to Defender (4 hours)
		shieldEnd := time.Now().Add(4 * time.Hour)
		targetIsland.ProtectedUntil = &shieldEnd

		// Fleet locking removed - fleets are immediately available after combat
	}

	// Save everything
	if err := tx.Save(&targetIsland).Error; err != nil {
		tx.Rollback()
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur sauvegarde cible"})
	}
	if err := tx.Save(&fromIsland).Error; err != nil {
		tx.Rollback()
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur sauvegarde attaquant"})
	}

	tx.Commit()

	return c.JSON(http.StatusOK, AttackPvpResponse{
		CombatResult: *combatRes.ToDTO(),
		Loot:         loot,
	})
}
