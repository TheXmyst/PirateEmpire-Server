package social

// Hangar de guilde (demande de Kevin, 11/12/2026) : chaque membre y dépose
// jusqu'à HangarPerMember navires. Un navire déposé reste à son propriétaire
// (lui seul le reprend), quitte l'île (il ne compte plus dans la limite de
// navires) et revient tout seul si son propriétaire quitte la guilde, en est
// exclu, ou si la guilde est dissoute. Il servira aux batailles de guilde.
//
// Au dépôt, le navire part seul : son capitaine redevient libre et ses
// matelots retournent dans la réserve de l'île.

import (
	"fmt"
	"net/http"
	"sort"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	// HangarPerMember : navires qu'un membre peut garder au hangar.
	HangarPerMember = 5
	// IslandShipLimit : navires sur l'île (hangar non compris), comme au chantier.
	IslandShipLimit = 20
)

// HangarShip : un navire du hangar, tel que le menu Guilde l'affiche.
type HangarShip struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	OwnerID   uuid.UUID `json:"owner_id"`
	OwnerName string    `json:"owner_name"`
	Mine      bool      `json:"mine"`
}

// HangarView : le hangar de ma guilde.
type HangarView struct {
	GuildName string       `json:"guild_name"`
	Ships     []HangarShip `json:"ships"`
	MyCount   int          `json:"my_count"`
	PerMember int          `json:"per_member"`
	Capacity  int          `json:"capacity"` // PerMember x membres
}

// Hangar : contenu du hangar de ma guilde.
func Hangar(db *gorm.DB, meID uuid.UUID) (*HangarView, error) {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return nil, err
	}
	g, _, err := myGuild(db, me)
	if err != nil {
		return nil, err
	}
	var ships []domain.Ship
	if err := db.Where("hangar_guild_id = ?", g.ID).Find(&ships).Error; err != nil {
		return nil, err
	}
	owners := map[uuid.UUID]string{}
	for _, s := range ships {
		owners[s.PlayerID] = ""
	}
	if len(owners) > 0 {
		ids := make([]uuid.UUID, 0, len(owners))
		for id := range owners {
			ids = append(ids, id)
		}
		var ps []domain.Player
		db.Select("id", "username").Where("id IN ?", ids).Find(&ps)
		for _, p := range ps {
			owners[p.ID] = p.Username
		}
	}
	v := &HangarView{GuildName: g.Name, PerMember: HangarPerMember, Capacity: HangarPerMember * memberCount(db, g.ID), Ships: []HangarShip{}}
	for _, s := range ships {
		mine := s.PlayerID == meID
		if mine {
			v.MyCount++
		}
		v.Ships = append(v.Ships, HangarShip{ID: s.ID, Name: s.Name, Type: s.Type, OwnerID: s.PlayerID, OwnerName: owners[s.PlayerID], Mine: mine})
	}
	// Les miens d'abord, puis par propriétaire et par nom.
	sort.SliceStable(v.Ships, func(i, j int) bool {
		a, b := v.Ships[i], v.Ships[j]
		if a.Mine != b.Mine {
			return a.Mine
		}
		if a.OwnerName != b.OwnerName {
			return a.OwnerName < b.OwnerName
		}
		return a.Name < b.Name
	})
	return v, nil
}

// HangarDeposit : je dépose un de mes navires au hangar de ma guilde.
func HangarDeposit(db *gorm.DB, meID, shipID uuid.UUID) (string, error) {
	me, err := loadPlayer(db, meID)
	if err != nil {
		return "", err
	}
	g, _, err := myGuild(db, me)
	if err != nil {
		return "", err
	}
	var name string
	err = db.Transaction(func(tx *gorm.DB) error {
		var ship domain.Ship
		if err := tx.First(&ship, "id = ? AND player_id = ?", shipID, meID).Error; err != nil {
			return fail(http.StatusNotFound, "Navire introuvable")
		}
		switch ship.State {
		case domain.ShipStateGuildHangar:
			return fail(http.StatusConflict, "Ce navire est déjà au hangar")
		case "UnderConstruction":
			return fail(http.StatusConflict, "Ce navire est encore en construction")
		case "Destroyed", "Sunk":
			return fail(http.StatusConflict, "Ce navire a coulé")
		}
		if ship.FleetID != nil {
			return fail(http.StatusConflict, "Sors d'abord ce navire de sa flotte (menu Flotte)")
		}
		var mine int64
		tx.Model(&domain.Ship{}).Where("hangar_guild_id = ? AND player_id = ?", g.ID, meID).Count(&mine)
		if mine >= HangarPerMember {
			return fail(http.StatusConflict, fmt.Sprintf("Tu as déjà %d navires au hangar (le maximum par membre)", HangarPerMember))
		}
		res := tx.Model(&domain.Ship{}).Where("id = ? AND fleet_id IS NULL AND (hangar_guild_id IS NULL)", ship.ID).
			Updates(map[string]interface{}{"state": domain.ShipStateGuildHangar, "hangar_guild_id": g.ID, "captain_id": nil,
				"militia_warriors": 0, "militia_archers": 0, "militia_gunners": 0})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fail(http.StatusConflict, "Ce navire est déjà au hangar")
		}
		// Le capitaine reste sur l'île, libre.
		if err := tx.Model(&domain.Captain{}).Where("assigned_ship_id = ?", ship.ID).UpdateColumn("assigned_ship_id", nil).Error; err != nil {
			return err
		}
		// Les matelots retournent dans la réserve de l'île.
		if n := ship.MilitiaWarriors + ship.MilitiaArchers + ship.MilitiaGunners; n > 0 {
			var island domain.Island
			if err := tx.First(&island, "id = ?", ship.IslandID).Error; err != nil {
				return err
			}
			if island.Crew == nil {
				island.Crew = map[domain.UnitType]int{}
			}
			island.Crew[domain.Warrior] += ship.MilitiaWarriors
			island.Crew[domain.Archer] += ship.MilitiaArchers
			island.Crew[domain.Gunner] += ship.MilitiaGunners
			_ = island.BeforeSave(tx)
			if err := tx.Model(&domain.Island{}).Where("id = ?", island.ID).Update("crew", island.CrewJSON).Error; err != nil {
				return err
			}
		}
		name = ship.Name
		return nil
	})
	if err != nil {
		return "", err
	}
	return name + " est au hangar de " + g.Name, nil
}

// HangarWithdraw : je reprends un de mes navires du hangar.
func HangarWithdraw(db *gorm.DB, meID, shipID uuid.UUID) (string, error) {
	var name string
	err := db.Transaction(func(tx *gorm.DB) error {
		var ship domain.Ship
		if err := tx.First(&ship, "id = ?", shipID).Error; err != nil || ship.State != domain.ShipStateGuildHangar {
			return fail(http.StatusNotFound, "Ce navire n'est pas au hangar")
		}
		if ship.PlayerID != meID {
			return fail(http.StatusForbidden, "Seul son propriétaire peut reprendre ce navire")
		}
		var onIsland int64
		tx.Model(&domain.Ship{}).Where("player_id = ? AND state NOT IN ?", meID, []string{"Destroyed", domain.ShipStateGuildHangar}).Count(&onIsland)
		if onIsland >= IslandShipLimit {
			return fail(http.StatusConflict, fmt.Sprintf("Ton île a déjà %d navires : démonte-en un ou mets-en un autre au hangar", IslandShipLimit))
		}
		if err := returnShips(tx.Where("id = ?", ship.ID)); err != nil {
			return err
		}
		name = ship.Name
		return nil
	})
	if err != nil {
		return "", err
	}
	return name + " est rentré au port", nil
}

// returnShips : les navires du hangar choisis par q rentrent sur leur île.
func returnShips(q *gorm.DB) error {
	return q.Model(&domain.Ship{}).Where("state = ?", domain.ShipStateGuildHangar).
		Updates(map[string]interface{}{"state": "Ready", "hangar_guild_id": nil}).Error
}

// returnMemberShips : un membre part, ses navires rentrent.
func returnMemberShips(tx *gorm.DB, guildID, playerID uuid.UUID) error {
	return returnShips(tx.Where("hangar_guild_id = ? AND player_id = ?", guildID, playerID))
}

// returnGuildShips : la guilde est dissoute, tous les navires rentrent.
func returnGuildShips(tx *gorm.DB, guildID uuid.UUID) error {
	return returnShips(tx.Where("hangar_guild_id = ?", guildID))
}
