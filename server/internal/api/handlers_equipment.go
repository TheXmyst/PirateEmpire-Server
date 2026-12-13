package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// =====================================================================
// Équipement des capitaines : POST /captains/equip et /captains/unequip.
// Une pièce non portée est dans le Sac ; l'équiper la retire du Sac, la
// retirer l'y remet. Voir economy/equipment.go.
// =====================================================================

// EquipRequest : équiper une pièce du Sac sur un capitaine.
type EquipRequest struct {
	CaptainID uuid.UUID `json:"captain_id"`
	ItemID    string    `json:"item_id"`
}

// UnequipRequest : retirer la pièce d'un emplacement.
type UnequipRequest struct {
	CaptainID uuid.UUID `json:"captain_id"`
	Slot      string    `json:"slot"`
}

// EquippedItem : une pièce portée, telle que le client l'affiche.
type EquippedItem struct {
	Slot   string   `json:"slot"`
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Rarity string   `json:"rarity"`
	Lines  []string `json:"lines"`
}

// equippedItems : pièces portées par c, dans l'ordre des emplacements.
func equippedItems(c *domain.Captain) []EquippedItem {
	out := []EquippedItem{}
	for _, slot := range economy.EquippedSlots(c) {
		id := c.Equipment[slot]
		it := EquippedItem{Slot: slot, ID: id, Name: id}
		if d, ok := economy.EquipmentOf(id); ok {
			it.Name, it.Rarity, it.Lines = d.Name, d.Equipment.Rarity, economy.EquipmentLines(d.Equipment)
		}
		out = append(out, it)
	}
	return out
}

// loadCaptainForGear : capitaine du joueur dont on peut changer l'équipement
// (sa flotte doit être au port et pas verrouillée).
func loadCaptainForGear(tx *gorm.DB, playerID, captainID uuid.UUID) (*domain.Captain, error) {
	var c domain.Captain
	if err := tx.First(&c, "id = ? AND player_id = ?", captainID, playerID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, userErr("Capitaine introuvable")
		}
		return nil, err
	}
	if c.AssignedShipID != nil {
		var ship domain.Ship
		if err := tx.First(&ship, "id = ?", *c.AssignedShipID).Error; err == nil && ship.FleetID != nil {
			var fleet domain.Fleet
			if err := tx.First(&fleet, "id = ?", *ship.FleetID).Error; err == nil {
				if economy.IsFleetLocked(&fleet) {
					return nil, userErr("Flotte verrouillée (engagement en cours).")
				}
				if !fleetDocked(&fleet) {
					return nil, userErr("Ce capitaine est en mer : ramène sa flotte au port pour changer son équipement")
				}
			}
		}
	}
	if c.Equipment == nil {
		c.Equipment = map[string]string{}
	}
	return &c, nil
}

// saveEquipment écrit le nouvel équipement, seulement s'il n'a pas changé
// depuis la lecture (deux clics en même temps ne dupliquent rien).
func saveEquipment(tx *gorm.DB, c *domain.Captain, before, after map[string]string) error {
	enc := func(m map[string]string) (interface{}, error) {
		if len(m) == 0 {
			return nil, nil
		}
		b, err := json.Marshal(m)
		return string(b), err
	}
	newVal, err := enc(after)
	if err != nil {
		return err
	}
	oldVal, err := enc(before)
	if err != nil {
		return err
	}
	var res *gorm.DB
	if oldVal == nil {
		res = tx.Exec("UPDATE captains SET equipment = ? WHERE id = ? AND (equipment IS NULL OR equipment = '' OR equipment = 'null' OR equipment = '{}')", newVal, c.ID)
	} else {
		res = tx.Exec("UPDATE captains SET equipment = ? WHERE id = ? AND equipment = ?", newVal, c.ID, oldVal)
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return userErr("L'équipement a changé entre-temps, réessaie")
	}
	return nil
}

func copyGear(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// gearResponse : réponse commune (équipement et stats à jour, Sac à jour).
func gearResponse(tx *gorm.DB, playerID uuid.UUID, c *domain.Captain, msg string) (map[string]interface{}, error) {
	island, err := loadItemIsland(tx, playerID)
	if err != nil {
		island = nil // le Sac reste juste, seuls les tickets manqueraient
	}
	inv, err := buildInventory(tx, playerID, island)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"message":   msg,
		"equipment": equippedItems(c),
		"stats":     economy.ComputeCaptainStats(c),
		"inventory": inv,
	}, nil
}

func gearError(c echo.Context, err error) error {
	var ue errUser
	if errors.As(err, &ue) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
	}
	return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
}

// EquipCaptain : POST /captains/equip. Si l'emplacement est déjà pris,
// l'ancienne pièce revient dans le Sac.
func EquipCaptain(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(EquipRequest)
	if err := c.Bind(req); err != nil || req.ItemID == "" || req.CaptainID == uuid.Nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	def, ok := economy.EquipmentOf(req.ItemID)
	if !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Cet objet ne s'équipe pas"})
	}
	slot := def.Equipment.Slot

	var resp map[string]interface{}
	equipped := ""
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		cpt, err := loadCaptainForGear(tx, player.ID, req.CaptainID)
		if err != nil {
			return err
		}
		before := copyGear(cpt.Equipment)
		old := cpt.Equipment[slot]
		if old == def.ID {
			return userErr("%s porte déjà « %s »", cpt.Name, def.Name)
		}
		if err := takeItems(tx, player.ID, map[string]int{def.ID: 1}); err != nil {
			return err
		}
		if old != "" {
			if err := addItems(tx, player.ID, []economy.Grant{{Item: old, Qty: 1}}); err != nil {
				return err
			}
		}
		cpt.Equipment[slot] = def.ID
		if err := saveEquipment(tx, cpt, before, cpt.Equipment); err != nil {
			return err
		}
		resp, err = gearResponse(tx, player.ID, cpt, "« "+def.Name+" » équipé sur "+cpt.Name)
		equipped = cpt.TemplateID
		return err
	})
	if err != nil {
		return gearError(c, err)
	}
	countWeekCaptain(repository.GetDB(), player.ID, equipped, economy.CounterWeekCptEquips)
	return c.JSON(http.StatusOK, resp)
}

// UnequipCaptain : POST /captains/unequip. La pièce revient dans le Sac.
func UnequipCaptain(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(UnequipRequest)
	if err := c.Bind(req); err != nil || req.CaptainID == uuid.Nil || !economy.IsEquipmentSlot(req.Slot) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}

	var resp map[string]interface{}
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		cpt, err := loadCaptainForGear(tx, player.ID, req.CaptainID)
		if err != nil {
			return err
		}
		before := copyGear(cpt.Equipment)
		id := cpt.Equipment[req.Slot]
		if id == "" {
			return userErr("Cet emplacement est vide")
		}
		delete(cpt.Equipment, req.Slot)
		if err := saveEquipment(tx, cpt, before, cpt.Equipment); err != nil {
			return err
		}
		if err := addItems(tx, player.ID, []economy.Grant{{Item: id, Qty: 1}}); err != nil {
			return err
		}
		name := id
		if d, ok := economy.GetItemDef(id); ok {
			name = d.Name
		}
		resp, err = gearResponse(tx, player.ID, cpt, "« "+name+" » remis dans le Sac")
		return err
	})
	if err != nil {
		return gearError(c, err)
	}
	return c.JSON(http.StatusOK, resp)
}
