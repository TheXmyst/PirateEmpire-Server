package api

import (
	"fmt"
	"math/rand"
	"net/http"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// =====================================================================
// Forge (07/12/2026) : GET /forge, POST /forge/fuse, POST /dev/grant-pearls.
// 2 exemplaires d'une même pièce du Sac + des perles de corail -> une pièce
// du même emplacement, rareté au-dessus. Échec : seules les perles partent.
// Voir economy/forge.go et configs/forge.json.
// =====================================================================

// forgeRand : tirage des fusions (remplaçable dans les tests).
var forgeRand = func() *rand.Rand { return rand.New(rand.NewSource(time.Now().UnixNano())) }

// ForgeInfo : ce que la fenêtre de la Forge affiche.
type ForgeInfo struct {
	Level   int                       `json:"level"` // 0 = pas de Forge
	Pearls  int                       `json:"pearls"`
	Fusions []economy.ForgeFusionRule `json:"fusions"`
}

func forgeInfo(island *domain.Island) ForgeInfo {
	return ForgeInfo{
		Level:   economy.ForgeLevel(island),
		Pearls:  int(island.Resources[domain.CoralPearl]),
		Fusions: economy.GetForgeConfig().Fusions,
	}
}

// GetForge : GET /forge
func GetForge(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	island, err := loadItemIsland(repository.GetDB(), player.ID)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}
	return c.JSON(http.StatusOK, forgeInfo(island))
}

// ForgeFuseRequest : fusionner 2 exemplaires d'une pièce.
type ForgeFuseRequest struct {
	ItemID string `json:"item_id"`
}

// ForgeFuseResponse : résultat d'une fusion.
type ForgeFuseResponse struct {
	Success   bool              `json:"success"`
	Message   string            `json:"message"`
	Result    *EquippedItem     `json:"result,omitempty"` // pièce obtenue
	Chance    float64           `json:"chance"`
	Spent     int               `json:"pearls_spent"`
	Forge     ForgeInfo         `json:"forge"`
	Inventory InventoryResponse `json:"inventory"`
}

// FuseEquipment : POST /forge/fuse
func FuseEquipment(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(ForgeFuseRequest)
	if err := c.Bind(req); err != nil || req.ItemID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	def, ok := economy.EquipmentOf(req.ItemID)
	if !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Seules les pièces d'équipement se fusionnent"})
	}
	rule, ok := economy.ForgeRule(def.Equipment.Rarity)
	if !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Une pièce légendaire ne peut plus monter en rareté"})
	}

	var resp ForgeFuseResponse
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		island, err := loadItemIsland(tx, player.ID)
		if err != nil {
			return err
		}
		if economy.ForgeLevel(island) < economy.GetForgeConfig().MinLevel {
			return userErr("Construis d'abord la Forge sur ton île")
		}
		var have domain.PlayerItem
		if tx.Where("player_id = ? AND item_id = ?", player.ID, def.ID).First(&have).Error != nil || have.Qty < 2 {
			return userErr("Il faut 2 « %s » dans ton Sac (les pièces portées ne comptent pas)", def.Name)
		}
		pearls := island.Resources[domain.CoralPearl]
		if pearls < float64(rule.Pearls) {
			return userErr("Il te faut %d perles de corail (tu en as %d)", rule.Pearls, int(pearls))
		}
		got, err := economy.ForgeRoll(def.ID, forgeRand())
		if err != nil {
			return err
		}
		island.Resources[domain.CoralPearl] = pearls - float64(rule.Pearls)
		if err := saveIslandResources(tx, island); err != nil {
			return err
		}
		BumpQuestCounter(tx, player.ID, economy.QuestCounterForgeFusions, 1)
		resp.Chance, resp.Spent = rule.Chance, rule.Pearls
		if got == "" {
			resp.Message = fmt.Sprintf("La fusion a échoué… Tu perds %d perles de corail, mais tu gardes tes 2 « %s ».", rule.Pearls, def.Name)
		} else {
			if err := takeItems(tx, player.ID, map[string]int{def.ID: 2}); err != nil {
				return err
			}
			if err := addItems(tx, player.ID, []economy.Grant{{Item: got, Qty: 1}}); err != nil {
				return err
			}
			gd, _ := economy.EquipmentOf(got)
			BumpQuestCounter(tx, player.ID, economy.QuestCounterForgeSuccesses, 1)
			if economy.EquipmentRarityRank(gd.Equipment.Rarity) >= economy.EquipmentRarityRank(economy.EquipEpic) {
				BumpQuestCounter(tx, player.ID, economy.QuestCounterForgeEpicPlus, 1)
			}
			resp.Success = true
			resp.Result = &EquippedItem{Slot: gd.Equipment.Slot, ID: gd.ID, Name: gd.Name, Rarity: gd.Equipment.Rarity,
				Lines: economy.EquipmentLines(gd.Equipment)}
			resp.Message = fmt.Sprintf("Fusion réussie : tu obtiens « %s » !", gd.Name)
		}
		resp.Forge = forgeInfo(island)
		inv, err := buildInventory(tx, player.ID, island)
		resp.Inventory = inv
		return err
	})
	if err != nil {
		if ue, ok := err.(errUser); ok {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, resp)
}

// DevGrantPearlsRequest : perles de corail à ajouter (menu F1).
type DevGrantPearlsRequest struct {
	Amount int `json:"amount"`
}

// DevGrantPearls : POST /dev/grant-pearls (menu développeur).
func DevGrantPearls(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if err := checkDevAdmin(player); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Accès refusé : menu développeur"})
	}
	req := new(DevGrantPearlsRequest)
	if err := c.Bind(req); err != nil || req.Amount <= 0 || req.Amount > 100000 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Quantité invalide"})
	}
	var info ForgeInfo
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		island, err := loadItemIsland(tx, player.ID)
		if err != nil {
			return err
		}
		island.Resources[domain.CoralPearl] += float64(req.Amount)
		info = forgeInfo(island)
		return saveIslandResources(tx, island)
	})
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, info)
}
