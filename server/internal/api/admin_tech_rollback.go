package api

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// =====================================================================
// Admin : remise à niveau des technologies (POST /admin/tech-rollback)
//
// Depuis la PR #56, l'Académie avance plus lentement : des joueurs ont des
// technos au-dessus de ce que leur Académie (ou leur Hôtel de Ville)
// permet aujourd'hui. Cette commande les retire et rembourse leur coût
// complet en caisses de ressources dans le Sac.
//
//   - Une techno est gardée si Académie >= required_academy ET
//     Hôtel de Ville >= required_townhall (les contrôles de StartResearch).
//   - Une recherche en cours au-dessus du niveau est annulée et remboursée.
//   - Amirauté / Grande Armada ouvrent les flottes 2 et 3 et ajoutent un
//     navire par flotte. Une flotte au port qui perd l'un ou l'autre renvoie
//     ses navires au port. Si la flotte touchée est en mer, la techno est
//     gardée pour l'instant (il suffit de relancer la commande plus tard).
//   - Les technos d'entrepôt retirées baissent le plafond : le moteur
//     couperait l'excédent, on le transforme donc aussi en caisses.
//
// apply=false (aperçu) ne modifie rien.
// =====================================================================

type TechRollbackRequest struct {
	Username string `json:"username"` // vide = tous les joueurs
	Apply    bool   `json:"apply"`
}

type TechRollbackTech struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type TechRollbackPlayer struct {
	Username          string                          `json:"username"`
	Academy           int                             `json:"academy"`
	TownHall          int                             `json:"townhall"`
	Removed           []TechRollbackTech              `json:"removed"`
	CancelledResearch *TechRollbackTech               `json:"cancelled_research,omitempty"`
	KeptAtSea         []TechRollbackTech              `json:"kept_at_sea,omitempty"` // à retirer plus tard : flotte en mer
	ShipsToPort       int                             `json:"ships_to_port"`
	Refund            map[domain.ResourceType]float64 `json:"refund"`           // coût des technos retirées
	StorageOverflow   map[domain.ResourceType]float64 `json:"storage_overflow"` // excédent au-dessus du nouveau plafond
	Crates            []economy.Grant                 `json:"crates"`

	// Interne : ce qu'il faut écrire en base.
	playerID       uuid.UUID
	islandID       uuid.UUID
	newTechs       []string
	cancelResearch bool
	newResources   map[domain.ResourceType]float64
	shipIDs        []uuid.UUID // navires renvoyés au port
	clearFlagship  []uuid.UUID // flottes dont le navire amiral part au port
	newActiveID    *uuid.UUID  // nouvelle flotte active, si l'ancienne est verrouillée
}

type TechRollbackResponse struct {
	Applied bool                 `json:"applied"`
	Scanned int                  `json:"scanned"`
	Players []TechRollbackPlayer `json:"players"` // seulement les joueurs concernés
	Message string               `json:"message"`
}

var rollbackResources = []domain.ResourceType{domain.Wood, domain.Stone, domain.Gold, domain.Rum}

func techCostMap(c economy.Cost) map[domain.ResourceType]float64 {
	return map[domain.ResourceType]float64{
		domain.Wood: c.Wood, domain.Stone: c.Stone, domain.Gold: c.Gold, domain.Rum: c.Rum,
	}
}

func islandLevels(island *domain.Island) (academy, townhall int) {
	for _, b := range island.Buildings {
		if b.Level < 1 { // premier chantier ; une amélioration garde son niveau
			continue
		}
		switch b.Type {
		case "Académie":
			if b.Level > academy {
				academy = b.Level
			}
		case "Hôtel de Ville":
			if b.Level > townhall {
				townhall = b.Level
			}
		}
	}
	return
}

func fleetNumber(name string) int {
	n := 0
	if _, err := fmt.Sscanf(name, "Flotte %d", &n); err != nil {
		return 0
	}
	return n
}

// planTechRollback calcule la remise à niveau d'une île (Player, Buildings et
// Fleets.Ships chargés). Ne modifie rien. Renvoie nil si rien à faire.
func planTechRollback(island *domain.Island) *TechRollbackPlayer {
	p := &island.Player
	var techs []string
	if len(p.UnlockedTechsJSON) > 0 {
		_ = json.Unmarshal(p.UnlockedTechsJSON, &techs)
	} else {
		techs = p.UnlockedTechs
	}
	academy, townhall := islandLevels(island)
	tooHigh := func(t *economy.Technology) bool {
		return t.ReqAcad > academy || t.ReqTH > townhall
	}

	plan := &TechRollbackPlayer{
		Username: p.Username, Academy: academy, TownHall: townhall,
		Refund:          map[domain.ResourceType]float64{},
		StorageOverflow: map[domain.ResourceType]float64{},
		playerID:        p.ID, islandID: island.ID,
	}

	// 1. Technos trop hautes (les ids inconnus sont laissés tels quels).
	remove := map[string]*economy.Technology{}
	for _, id := range techs {
		if t, err := economy.GetTech(id); err == nil && tooHigh(t) {
			remove[id] = t
		}
	}

	// 2. Technos de flotte : si une flotte touchée est en mer, on garde.
	remaining := func() []string {
		var out []string
		for _, id := range techs {
			if remove[id] == nil {
				out = append(out, id)
			}
		}
		return out
	}
	keep := func(id string) {
		if t := remove[id]; t != nil {
			plan.KeptAtSea = append(plan.KeptAtSea, TechRollbackTech{ID: id, Name: t.Name})
			delete(remove, id)
		}
	}
	for _, f := range island.Fleets {
		if fleetDocked(&f) {
			continue
		}
		if id, _ := economy.FleetUnlockTech(fleetNumber(f.Name)); id != "" && remove[id] != nil {
			keep(id)
		}
	}
	maxShips := economy.GetMaxShipsPerFleet(economy.ComputeTechModifiers(remaining()))
	for _, f := range island.Fleets {
		if !fleetDocked(&f) && len(f.Ships) > maxShips {
			for id, t := range remove {
				if t.Effects.ExtraShips > 0 {
					keep(id)
				}
			}
			break
		}
	}

	newTechs := remaining()
	if newTechs == nil {
		newTechs = []string{}
	}

	// 3. Recherche en cours trop haute : annulée.
	if p.ResearchingTechID != "" {
		if t, err := economy.GetTech(p.ResearchingTechID); err == nil && tooHigh(t) {
			plan.CancelledResearch = &TechRollbackTech{ID: t.ID, Name: t.Name}
			plan.cancelResearch = true
			for r, v := range techCostMap(t.Cost) {
				plan.Refund[r] += v
			}
		}
	}

	if len(remove) == 0 && !plan.cancelResearch {
		if len(plan.KeptAtSea) > 0 {
			return plan // rien à faire maintenant, mais à signaler
		}
		return nil
	}

	ids := make([]string, 0, len(remove))
	for id := range remove {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := remove[ids[i]], remove[ids[j]]
		if a.Tier != b.Tier {
			return a.Tier < b.Tier
		}
		return a.ID < b.ID
	})
	for _, id := range ids {
		t := remove[id]
		plan.Removed = append(plan.Removed, TechRollbackTech{ID: id, Name: t.Name})
		for r, v := range techCostMap(t.Cost) {
			plan.Refund[r] += v
		}
	}
	plan.newTechs = newTechs

	// 4. Plafond d'entrepôt : ce qui dépasserait le nouveau plafond part en caisses.
	oldLimits := economy.ComputeStorageLimits(island.Buildings, techs)
	newLimits := economy.ComputeStorageLimits(island.Buildings, newTechs)
	plan.newResources = map[domain.ResourceType]float64{}
	for r, v := range island.Resources {
		plan.newResources[r] = v
	}
	for _, r := range rollbackResources {
		cur := island.Resources[r]
		over := math.Min(cur, oldLimits[r]) - newLimits[r]
		if over > 0 {
			plan.StorageOverflow[r] = math.Floor(over)
			plan.newResources[r] = cur - plan.StorageOverflow[r]
		}
	}

	// 5. Flottes au port : navires en trop ou flotte verrouillée -> port.
	// Seules les flottes que le retrait touche vraiment bougent (une flotte déjà
	// verrouillée avant ne change pas).
	oldMax := economy.GetMaxShipsPerFleet(economy.ComputeTechModifiers(techs))
	newMax := economy.GetMaxShipsPerFleet(economy.ComputeTechModifiers(newTechs))
	var fleet1 *uuid.UUID
	for i := range island.Fleets {
		if fleetNumber(island.Fleets[i].Name) == 1 {
			fleet1 = &island.Fleets[i].ID
		}
	}
	for i := range island.Fleets {
		f := &island.Fleets[i]
		if !fleetDocked(f) {
			continue
		}
		locked := isFleetUnlocked(f.Name, techs) && !isFleetUnlocked(f.Name, newTechs)
		if !locked && newMax >= oldMax {
			continue
		}
		if locked && island.ActiveFleetID != nil && *island.ActiveFleetID == f.ID && fleet1 != nil {
			plan.newActiveID = fleet1
		}
		ships := append([]domain.Ship{}, f.Ships...)
		keepN := newMax
		if locked {
			keepN = 0
		}
		if len(ships) <= keepN {
			continue
		}
		// Le navire amiral reste de préférence ; les autres partent en dernier arrivé.
		sort.SliceStable(ships, func(a, b int) bool {
			fa := f.FlagshipShipID != nil && ships[a].ID == *f.FlagshipShipID
			fb := f.FlagshipShipID != nil && ships[b].ID == *f.FlagshipShipID
			return fa && !fb
		})
		for _, s := range ships[keepN:] {
			plan.shipIDs = append(plan.shipIDs, s.ID)
			if f.FlagshipShipID != nil && s.ID == *f.FlagshipShipID {
				plan.clearFlagship = append(plan.clearFlagship, f.ID)
			}
		}
	}
	plan.ShipsToPort = len(plan.shipIDs)

	// 6. Caisses : remboursement + excédent, ressource par ressource.
	for _, r := range rollbackResources {
		plan.Crates = append(plan.Crates, economy.ResourceCrateGrantsFor(string(r), plan.Refund[r]+plan.StorageOverflow[r])...)
	}
	return plan
}

// applyTechRollback écrit un plan en base (dans tx).
func applyTechRollback(tx *gorm.DB, plan *TechRollbackPlayer) error {
	if len(plan.Removed) == 0 && !plan.cancelResearch {
		return nil
	}
	pu := map[string]interface{}{}
	if len(plan.Removed) > 0 {
		data, err := json.Marshal(plan.newTechs)
		if err != nil {
			return err
		}
		pu["unlocked_techs"] = data
	}
	if plan.cancelResearch {
		pu["researching_tech_id"] = ""
		pu["research_finish_time"] = time.Time{}
		pu["research_total_duration_seconds"] = 0
	}
	if err := tx.Model(&domain.Player{}).Where("id = ?", plan.playerID).Updates(pu).Error; err != nil {
		return err
	}
	if len(plan.StorageOverflow) > 0 {
		data, err := json.Marshal(plan.newResources)
		if err != nil {
			return err
		}
		if err := tx.Model(&domain.Island{}).Where("id = ?", plan.islandID).Update("resources", data).Error; err != nil {
			return err
		}
	}
	if plan.newActiveID != nil {
		if err := tx.Model(&domain.Island{}).Where("id = ?", plan.islandID).Update("active_fleet_id", *plan.newActiveID).Error; err != nil {
			return err
		}
	}
	if len(plan.shipIDs) > 0 {
		if err := tx.Model(&domain.Ship{}).Where("id IN ?", plan.shipIDs).Update("fleet_id", nil).Error; err != nil {
			return err
		}
	}
	if len(plan.clearFlagship) > 0 {
		if err := tx.Model(&domain.Fleet{}).Where("id IN ?", plan.clearFlagship).Update("flagship_ship_id", nil).Error; err != nil {
			return err
		}
	}
	return addItems(tx, plan.playerID, plan.Crates)
}

// AdminTechRollback : POST /admin/tech-rollback (admin seulement).
func AdminTechRollback(c echo.Context) error {
	admin := auth.GetAuthenticatedPlayer(c)
	if err := checkDevAdmin(admin); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Réservé aux admins"})
	}
	req := new(TechRollbackRequest)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	req.Username = strings.TrimSpace(req.Username)

	resp, err := RunTechRollback(repository.GetDB(), req.Username, req.Apply)
	if err != nil {
		if ue, ok := err.(errUser); ok {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
		}
		logger.Error("[ADMIN] tech rollback failed", "error", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, rien n'a été modifié"})
	}
	if req.Apply {
		logger.Info("[ADMIN] tech rollback applied", "admin", admin.Username, "target", req.Username, "players", len(resp.Players))
	}
	return c.JSON(http.StatusOK, resp)
}

// RunTechRollback calcule (et applique si apply) la remise à niveau pour un
// joueur (username) ou pour tous (username vide). Tout ou rien.
func RunTechRollback(db *gorm.DB, username string, apply bool) (*TechRollbackResponse, error) {
	q := db.Preload("Player").Preload("Buildings").Preload("Fleets.Ships")
	if username != "" {
		var p domain.Player
		if err := db.Where("username = ?", username).First(&p).Error; err != nil {
			return nil, userErr("Joueur « %s » introuvable", username)
		}
		q = q.Where("player_id = ?", p.ID)
	}
	var islands []domain.Island
	if err := q.Find(&islands).Error; err != nil {
		return nil, err
	}

	resp := &TechRollbackResponse{Applied: apply, Players: []TechRollbackPlayer{}}
	seen := map[uuid.UUID]bool{}
	var plans []*TechRollbackPlayer
	for i := range islands {
		if seen[islands[i].PlayerID] || islands[i].Player.ID == uuid.Nil {
			continue
		}
		seen[islands[i].PlayerID] = true
		resp.Scanned++
		if plan := planTechRollback(&islands[i]); plan != nil {
			plans = append(plans, plan)
		}
	}

	if apply && len(plans) > 0 {
		err := db.Transaction(func(tx *gorm.DB) error {
			for _, plan := range plans {
				if err := applyTechRollback(tx, plan); err != nil {
					return fmt.Errorf("%s: %w", plan.Username, err)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	sort.Slice(plans, func(i, j int) bool { return strings.ToLower(plans[i].Username) < strings.ToLower(plans[j].Username) })
	removed := 0
	for _, plan := range plans {
		resp.Players = append(resp.Players, *plan)
		removed += len(plan.Removed)
	}
	switch {
	case len(plans) == 0:
		resp.Message = fmt.Sprintf("Rien à faire : %d joueur(s) vérifié(s), toutes les technos sont au niveau.", resp.Scanned)
	case apply:
		resp.Message = fmt.Sprintf("Fait : %d techno(s) retirée(s) chez %d joueur(s), remboursées en caisses.", removed, len(plans))
	default:
		resp.Message = fmt.Sprintf("Aperçu : %d techno(s) à retirer chez %d joueur(s). Rien n'a été modifié.", removed, len(plans))
	}
	return resp, nil
}
