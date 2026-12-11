package api

import (
	"fmt"
	"net/http"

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
	// Ships : types des navires d'une flotte.
	Ships []string `json:"ships,omitempty"`
	// LootPct : part des ressources pillables au-delà de la réserve (25 %
	// réduit selon l'écart d'HdV, 11/12/2026). 0 pour une flotte.
	LootPct int `json:"loot_pct,omitempty"`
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
	var myIsl domain.Island
	myTH := 0
	if db.Preload("Buildings").Select("id").First(&myIsl, "id = ?", island.ID).Error == nil {
		myTH = economy.TownHallLevel(&myIsl)
	}
	dtos := pvpTargetDTOs(targets, myGuild, friendSet(player.ID), myTH)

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

// friendSet : les amis du joueur (lecture en base, verrou du monde déjà pris).
func friendSet(playerID uuid.UUID) map[uuid.UUID]bool {
	var friendIDs []uuid.UUID
	repository.GetDB().Model(&domain.Friend{}).Where("player_id = ?", playerID).Pluck("friend_id", &friendIDs)
	isFriend := make(map[uuid.UUID]bool, len(friendIDs))
	for _, id := range friendIDs {
		isFriend[id] = true
	}
	return isFriend
}

// pvpTargetDTOs met les cibles au format attendu par le client (structure
// PveTarget côté client) et marque les alliés (guilde, amis).
func pvpTargetDTOs(targets []economy.PvpTarget, myGuild *uuid.UUID, isFriend map[uuid.UUID]bool, myTH int) []PvpTargetDTO {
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
			Ships:     t.Ships,
		}
		if !t.IsFleet && myTH > 0 {
			dtos[i].LootPct = int(economy.PvpLootRateFor(myTH, t.TownHallLvl, 0)*100 + 0.5)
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
	return dtos
}

// GetSeaFleets renvoie seulement les flottes des autres joueurs au large
// (?zone=ocean : dans l'océan primordial). Le client la relit toutes les 2 s
// pour voir les flottes bouger et disparaître en direct. Comme /status, elle
// lit le monde en mémoire sans passer par world.Middleware : pas de
// sauvegarde ni de rechargement, donc légère même appelée souvent.
func GetSeaFleets(c echo.Context) error {
	playerID := auth.GetTokenPlayerID(c)
	if playerID == uuid.Nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	inOcean := c.QueryParam("zone") == domain.ZoneOcean
	var dtos []PvpTargetDTO
	found := false
	gameWorld.ReadIslands(playerID, func(me *domain.Island, all []domain.Island) {
		if me == nil {
			return
		}
		found = true
		x, y := float64(me.X), float64(me.Y)
		names := map[uuid.UUID]string{}
		if inOcean {
			gate, _ := ocean.GateOf(me.SeaID)
			x, y = gate.X, gate.Y
			for _, g := range ocean.Gates() {
				names[g.SeaID] = g.SeaName
			}
		}
		targets := economy.SeaFleetsFromIslands(me, all, inOcean, x, y, names)
		// Les amis sont lus en base sous le verrou du monde : aucune écriture
		// ne peut avoir lieu en même temps.
		dtos = pvpTargetDTOs(targets, me.Player.GuildID, friendSet(playerID), 0)
	})
	if !found {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}
	if dtos == nil {
		dtos = []PvpTargetDTO{}
	}
	return c.JSON(http.StatusOK, GetPvpTargetsResponse{Targets: dtos})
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

// AttackPvp : ancienne attaque PvP instantanée (sans trajet). Le client ne
// l'utilise plus : on attaque en envoyant sa flotte (combat à l'arrivée).
// Fermée le 11/12/2026 (audit) : elle permettait de piller sans naviguer,
// coulait les navires du défenseur et ignorait les règles de butin.
func AttackPvp(c echo.Context) error {
	return c.JSON(http.StatusGone, map[string]string{"error": "Pour attaquer, envoie ta flotte vers l'île depuis la mer"})
}
