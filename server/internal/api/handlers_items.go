package api

import (
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// =====================================================================
// Sac (inventaire), objets et accélérateurs. Voir docs/items.md.
// =====================================================================

// errUser : erreur à montrer telle quelle au joueur (400).
type errUser struct{ msg string }

func (e errUser) Error() string { return e.msg }

func userErr(format string, a ...interface{}) error { return errUser{fmt.Sprintf(format, a...)} }

// addItems ajoute des objets au Sac (les lignes "res" sont ignorées ici).
func addItems(tx *gorm.DB, playerID uuid.UUID, grants []economy.Grant) error {
	for _, g := range grants {
		if g.Item == "" || g.Qty <= 0 {
			continue
		}
		row := domain.PlayerItem{PlayerID: playerID, ItemID: g.Item, Qty: int(g.Qty)}
		err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "player_id"}, {Name: "item_id"}},
			DoUpdates: clause.Assignments(map[string]interface{}{"qty": gorm.Expr("qty + ?", int(g.Qty))}),
		}).Create(&row).Error
		if err != nil {
			return err
		}
	}
	return nil
}

// takeItems retire des objets du Sac ; échoue (sans rien retirer) s'il en manque.
func takeItems(tx *gorm.DB, playerID uuid.UUID, want map[string]int) error {
	for id, n := range want {
		if n <= 0 {
			continue
		}
		res := tx.Model(&domain.PlayerItem{}).
			Where("player_id = ? AND item_id = ? AND qty >= ?", playerID, id, n).
			UpdateColumn("qty", gorm.Expr("qty - ?", n))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			name := id
			if d, ok := economy.GetItemDef(id); ok {
				name = d.Name
			}
			return userErr("Tu n'as pas assez de « %s »", name)
		}
	}
	return tx.Where("player_id = ? AND qty <= 0", playerID).Delete(&domain.PlayerItem{}).Error
}

// grantsResources : partie « ressources » d'une liste de récompenses.
func grantsResources(grants []economy.Grant) map[domain.ResourceType]float64 {
	out := map[domain.ResourceType]float64{}
	for _, g := range grants {
		switch g.Resource {
		case "":
		case "tickets":
			out[domain.CaptainTicket] += g.Qty
		default:
			out[domain.ResourceType(g.Resource)] += g.Qty
		}
	}
	return out
}

// loadItemIsland charge l'île du joueur avec ce qu'il faut pour les objets.
func loadItemIsland(tx *gorm.DB, playerID uuid.UUID) (*domain.Island, error) {
	var island domain.Island
	if err := tx.Preload("Player").Preload("Buildings").Preload("Ships").
		Where("player_id = ?", playerID).First(&island).Error; err != nil {
		return nil, err
	}
	if island.Resources == nil {
		island.Resources = map[domain.ResourceType]float64{}
	}
	return &island, nil
}

func saveIslandResources(tx *gorm.DB, island *domain.Island) error {
	_ = island.BeforeSave(tx) // Resources -> colonne JSON
	return tx.Model(&domain.Island{}).Where("id = ?", island.ID).Update("resources", island.ResourcesJSON).Error
}

// ---------------------------------------------------------------------
// GET /inventory
// ---------------------------------------------------------------------

// InventoryItem : une ligne du Sac telle que le client l'affiche.
type InventoryItem struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Qty         int      `json:"qty"`
	Usable      bool     `json:"usable"`             // bouton Utiliser dans le Sac
	Seconds     int      `json:"seconds,omitempty"`  // accélérateurs, boucliers
	Scope       string   `json:"scope,omitempty"`    // accélérateurs
	Resource    string   `json:"resource,omitempty"` // caisses
	Amount      float64  `json:"amount,omitempty"`   // caisses
	Rarity      string   `json:"rarity,omitempty"`   // tickets garantis
	Percent     float64  `json:"percent,omitempty"`  // boosts de production
	Slot        string   `json:"slot,omitempty"`     // équipement de capitaine
	Lines       []string `json:"lines,omitempty"`    // équipement : ce que donne la pièce
}

// InventoryResponse : contenu du Sac.
type InventoryResponse struct {
	Items             []InventoryItem `json:"items"`
	Tickets           int             `json:"tickets"`
	CoralPearls       int             `json:"coral_pearls"` // perles de corail (Forge)
	FreeFinishSeconds int             `json:"free_finish_seconds"`
}

func buildInventory(tx *gorm.DB, playerID uuid.UUID, island *domain.Island) (InventoryResponse, error) {
	var rows []domain.PlayerItem
	if err := tx.Where("player_id = ? AND qty > 0", playerID).Find(&rows).Error; err != nil {
		return InventoryResponse{}, err
	}
	have := map[string]int{}
	for _, r := range rows {
		have[r.ItemID] = r.Qty
	}
	resp := InventoryResponse{Items: []InventoryItem{}, FreeFinishSeconds: economy.FreeFinishSeconds()}
	for _, d := range economy.ItemDefs() { // ordre du catalogue
		n := have[d.ID]
		if n <= 0 {
			continue
		}
		it := InventoryItem{ID: d.ID, Name: d.Name, Description: d.Description, Category: d.Category, Qty: n}
		switch d.Category {
		case economy.ItemCategorySpeedup:
			it.Seconds, it.Scope = d.Speedup.Seconds, d.Speedup.Scope
		case economy.ItemCategoryResource:
			it.Usable, it.Resource, it.Amount = true, d.Resource.Resource, d.Resource.Amount
		case economy.ItemCategoryShield:
			it.Usable, it.Seconds = true, d.Shield.Seconds
		case economy.ItemCategoryChest:
			it.Usable = true
		case economy.ItemCategoryProductionBoost:
			// « Utiliser » demande le bâtiment côté client.
			it.Usable, it.Seconds, it.Percent = true, d.Boost.Seconds, d.Boost.Percent
		case economy.ItemCategorySummonTicket:
			// « Utiliser » ouvre la Taverne côté client (/tavern/summon-guaranteed).
			it.Usable, it.Rarity = true, d.Summon.Rarity
		case economy.ItemCategoryEquipment:
			// S'équipe depuis l'onglet Équipement des capitaines.
			it.Slot, it.Rarity, it.Lines = d.Equipment.Slot, d.Equipment.Rarity, economy.EquipmentLines(d.Equipment)
		}
		resp.Items = append(resp.Items, it)
	}
	if island != nil {
		resp.Tickets = int(island.Resources[domain.CaptainTicket])
		resp.CoralPearls = int(island.Resources[domain.CoralPearl])
	}
	return resp, nil
}

// GetInventory : GET /inventory
func GetInventory(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	db := repository.GetDB()
	island, err := loadItemIsland(db, player.ID)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Île introuvable"})
	}
	resp, err := buildInventory(db, player.ID, island)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, resp)
}

// ---------------------------------------------------------------------
// POST /items/use
// ---------------------------------------------------------------------

// UseItemRequest : utiliser un objet du Sac.
type UseItemRequest struct {
	ItemID string `json:"item_id"`
	Qty    int    `json:"qty"`
	// BuildingID : bâtiment visé (boosts de production).
	BuildingID string `json:"building_id,omitempty"`
}

// UseItemResponse : ce que l'objet a donné, et le Sac à jour.
type UseItemResponse struct {
	Message   string            `json:"message"`
	Granted   []economy.Grant   `json:"granted,omitempty"`
	Inventory InventoryResponse `json:"inventory"`
}

// rnd : tirage aléatoire des coffres (remplaçable dans les tests).
var rnd = func(n float64) float64 { return rand.Float64() * n }

// UseItem : POST /items/use
func UseItem(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(UseItemRequest)
	if err := c.Bind(req); err != nil || req.ItemID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	if req.Qty <= 0 {
		req.Qty = 1
	}
	if req.Qty > 1000 {
		req.Qty = 1000
	}
	def, ok := economy.GetItemDef(req.ItemID)
	if !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Objet inconnu"})
	}

	var resp UseItemResponse
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		island, err := loadItemIsland(tx, player.ID)
		if err != nil {
			return err
		}
		if err := takeItems(tx, player.ID, map[string]int{def.ID: req.Qty}); err != nil {
			return err
		}
		var grants []economy.Grant
		switch def.Category {
		case economy.ItemCategorySpeedup:
			return userErr("Un accélérateur s'utilise sur un chrono : touche « Accélérer » à côté d'une construction, d'une recherche ou d'un navire.")
		case economy.ItemCategorySummonTicket:
			return userErr("Un ticket garanti s'utilise à la Taverne.")
		case economy.ItemCategoryResource:
			grants = []economy.Grant{{Resource: def.Resource.Resource, Qty: def.Resource.Amount * float64(req.Qty)}}
		case economy.ItemCategoryChest:
			th := economy.TownHallLevel(island)
			for i := 0; i < req.Qty; i++ {
				gs, err := economy.OpenChest(def.Chest.Loot, th, rnd)
				if err != nil {
					return err
				}
				grants = append(grants, gs...)
			}
			grants = economy.MergeGrants(grants)
		case economy.ItemCategoryProductionBoost:
			msg, err := applyProductionBoost(tx, island, def, req.Qty, req.BuildingID)
			if err != nil {
				return err
			}
			resp.Message = msg
			BumpQuestCounter(tx, player.ID, economy.QuestCounterBoostsUsed, float64(req.Qty))
		case economy.ItemCategoryShield:
			now := time.Now()
			start := now
			if island.ProtectedUntil != nil && island.ProtectedUntil.After(now) {
				start = *island.ProtectedUntil
			}
			until := start.Add(time.Duration(def.Shield.Seconds*req.Qty) * time.Second)
			if err := tx.Model(&domain.Island{}).Where("id = ?", island.ID).Update("protected_until", until).Error; err != nil {
				return err
			}
			resp.Message = fmt.Sprintf("Bouclier actif jusqu'au %s", economy.InParis(until).Format("02/01 à 15:04"))
		}

		if res := grantsResources(grants); len(res) > 0 {
			var techs []string
			techs = island.Player.UnlockedTechs
			limits := economy.ComputeStorageLimits(island.Buildings, techs)
			if ok, r := fitsInStorage(res, island.Resources, limits); !ok {
				return userErr("Ton entrepôt est trop plein (%s) : dépense un peu ou améliore l'Entrepôt avant d'ouvrir ça.", resourceNamesFR[r])
			}
			for r, v := range res {
				island.Resources[r] += v
			}
			if err := saveIslandResources(tx, island); err != nil {
				return err
			}
		}
		if err := addItems(tx, player.ID, grants); err != nil {
			return err
		}
		resp.Granted = grants
		if resp.Message == "" {
			resp.Message = "C'est dans la poche !"
		}
		resp.Inventory, err = buildInventory(tx, player.ID, island)
		return err
	})
	var ue errUser
	if errors.As(err, &ue) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
	}
	if err != nil {
		fmt.Printf("[ITEMS] use %s failed for %s: %v\n", req.ItemID, player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, resp)
}

// ---------------------------------------------------------------------
// POST /timers/speedup : accélérer ou terminer gratuitement un chrono
// ---------------------------------------------------------------------

// SpeedupRequest : quel chrono, et avec quoi.
//   - kind : building | research | ship | militia | heal
//   - id   : identifiant du bâtiment, du navire ou du capitaine blessé (vide
//     pour research/militia)
//   - free : terminer gratuitement (seulement sous le seuil, 5 min)
//   - auto : le serveur choisit les accélérateurs qui gâchent le moins
//   - items : sinon, les accélérateurs choisis par le joueur
type SpeedupRequest struct {
	Kind  string         `json:"kind"`
	ID    string         `json:"id"`
	Free  bool           `json:"free"`
	Auto  bool           `json:"auto"`
	Items map[string]int `json:"items"`
}

// SpeedupResponse : nouvel état du chrono.
type SpeedupResponse struct {
	Finished         bool              `json:"finished"`
	RemainingSeconds int               `json:"remaining_seconds"`
	Used             map[string]int    `json:"used"`
	Inventory        InventoryResponse `json:"inventory"`
}

// timerRef : un chrono en cours et comment le modifier.
type timerRef struct {
	finish time.Time
	set    func(tx *gorm.DB, t time.Time) error
}

func findTimer(tx *gorm.DB, island *domain.Island, kind, id string) (*timerRef, error) {
	switch kind {
	case economy.TimerBuilding:
		for i := range island.Buildings {
			b := island.Buildings[i]
			if b.ID.String() == id {
				if !b.Constructing {
					return nil, userErr("Ce bâtiment n'est pas en construction")
				}
				return &timerRef{finish: b.FinishTime, set: func(tx *gorm.DB, t time.Time) error {
					return tx.Model(&domain.Building{}).Where("id = ?", b.ID).Update("finish_time", t).Error
				}}, nil
			}
		}
		return nil, userErr("Bâtiment introuvable")
	case economy.TimerResearch:
		p := island.Player
		if p.ResearchingTechID == "" || p.ResearchFinishTime.IsZero() {
			return nil, userErr("Aucune recherche en cours")
		}
		return &timerRef{finish: p.ResearchFinishTime, set: func(tx *gorm.DB, t time.Time) error {
			return tx.Model(&domain.Player{}).Where("id = ?", p.ID).Update("research_finish_time", t).Error
		}}, nil
	case economy.TimerShip:
		for i := range island.Ships {
			s := island.Ships[i]
			if s.ID.String() == id {
				if s.State != "UnderConstruction" || s.FinishTime.IsZero() {
					return nil, userErr("Ce navire n'est pas en construction")
				}
				return &timerRef{finish: s.FinishTime, set: func(tx *gorm.DB, t time.Time) error {
					return tx.Model(&domain.Ship{}).Where("id = ?", s.ID).Update("finish_time", t).Error
				}}, nil
			}
		}
		return nil, userErr("Navire introuvable")
	case economy.TimerMilitia:
		if !island.MilitiaRecruiting || island.MilitiaRecruitDoneAt == nil {
			return nil, userErr("Aucun recrutement en cours")
		}
		return &timerRef{finish: *island.MilitiaRecruitDoneAt, set: func(tx *gorm.DB, t time.Time) error {
			return tx.Model(&domain.Island{}).Where("id = ?", island.ID).Update("militia_recruit_done_at", t).Error
		}}, nil
	case economy.TimerHeal:
		capID, err := uuid.Parse(id)
		if err != nil {
			return nil, userErr("Capitaine introuvable")
		}
		var cpt domain.Captain
		if err := tx.Where("id = ? AND player_id = ?", capID, island.PlayerID).First(&cpt).Error; err != nil {
			return nil, userErr("Capitaine introuvable")
		}
		if cpt.InjuredUntil == nil || !cpt.InjuredUntil.After(time.Now()) {
			return nil, userErr("%s n'est pas blessé", cpt.Name)
		}
		return &timerRef{finish: *cpt.InjuredUntil, set: func(tx *gorm.DB, t time.Time) error {
			return tx.Model(&domain.Captain{}).Where("id = ?", cpt.ID).Update("injured_until", t).Error
		}}, nil
	}
	return nil, userErr("Chrono inconnu")
}

// SpeedupTimer : POST /timers/speedup
func SpeedupTimer(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(SpeedupRequest)
	if err := c.Bind(req); err != nil || req.Kind == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}

	var resp SpeedupResponse
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		island, err := loadItemIsland(tx, player.ID)
		if err != nil {
			return err
		}
		timer, err := findTimer(tx, island, req.Kind, req.ID)
		if err != nil {
			return err
		}
		now := time.Now()
		remaining := timer.finish.Sub(now).Seconds()
		free := float64(economy.FreeFinishSeconds())
		used := map[string]int{}

		if !req.Free && remaining > free {
			// Accélérateurs possédés et valables pour ce chrono
			var rows []domain.PlayerItem
			if err := tx.Where("player_id = ? AND qty > 0", player.ID).Find(&rows).Error; err != nil {
				return err
			}
			var stock []economy.SpeedupStock
			owned := map[string]int{}
			for _, r := range rows {
				d, ok := economy.GetItemDef(r.ItemID)
				if !ok || !economy.SpeedupAllowed(d, req.Kind) {
					continue
				}
				owned[r.ItemID] = r.Qty
				stock = append(stock, economy.SpeedupStock{ItemID: d.ID, Seconds: d.Speedup.Seconds, Scope: d.Speedup.Scope, Qty: r.Qty})
			}
			if req.Auto {
				// Le reste sous le seuil gratuit ne coûte rien : on ne vise que le reste.
				used = economy.PlanSpeedups(remaining-free, stock)
			} else {
				for id, n := range req.Items {
					if n <= 0 {
						continue
					}
					d, ok := economy.GetItemDef(id)
					if !ok || !economy.SpeedupAllowed(d, req.Kind) {
						return userErr("Cet objet ne peut pas accélérer ce chrono")
					}
					if owned[id] < n {
						return userErr("Tu n'as pas assez de « %s »", d.Name)
					}
					used[id] = n
				}
			}
			if len(used) == 0 {
				return userErr("Aucun accélérateur utilisable pour ce chrono")
			}
			if err := takeItems(tx, player.ID, used); err != nil {
				return err
			}
			secs := 0
			for id, n := range used {
				d, _ := economy.GetItemDef(id)
				secs += d.Speedup.Seconds * n
			}
			remaining -= float64(secs)
			BumpQuestCounter(tx, player.ID, economy.QuestCounterSpeedupsUsed, 1)
			if req.Kind == "heal" {
				BumpQuestCounter(tx, player.ID, economy.QuestCounterHealSpeedups, 1)
			}
		} else if req.Free && remaining > free {
			return userErr("La fin gratuite n'est possible qu'à moins de %d minutes de la fin", int(free)/60)
		}

		newFinish := now.Add(time.Duration(remaining) * time.Second)
		if remaining <= free {
			// Terminé : juste avant maintenant, le moteur le termine au prochain tick.
			newFinish = now.Add(-time.Second)
			resp.Finished = true
			remaining = 0
		}
		if err := timer.set(tx, newFinish); err != nil {
			return err
		}
		resp.RemainingSeconds = int(remaining)
		resp.Used = used
		resp.Inventory, err = buildInventory(tx, player.ID, island)
		return err
	})
	var ue errUser
	if errors.As(err, &ue) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": ue.msg})
	}
	if err != nil {
		fmt.Printf("[ITEMS] speedup %s/%s failed for %s: %v\n", req.Kind, req.ID, player.ID, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	return c.JSON(http.StatusOK, resp)
}

// ---------------------------------------------------------------------
// Lot d'accélérateurs pour tester (admin_tool give-speedups)
// ---------------------------------------------------------------------

// DevSpeedupPack : environ 270 h d'accélérateurs, de tous les types.
var DevSpeedupPack = []economy.Grant{
	{Item: "speed_5min", Qty: 30},
	{Item: "speed_15min", Qty: 20},
	{Item: "speed_1h", Qty: 20},
	{Item: "speed_3h", Qty: 5},
	{Item: "speed_8h", Qty: 5},
	{Item: "speed_24h", Qty: 2},
	{Item: "speed_build_1h", Qty: 10},
	{Item: "speed_build_5h", Qty: 10},
	{Item: "speed_research_1h", Qty: 10},
	{Item: "speed_research_5h", Qty: 5},
	{Item: "speed_ship_30min", Qty: 10},
	{Item: "speed_ship_5h", Qty: 5},
	{Item: "speed_heal_30min", Qty: 10},
	{Item: "speed_heal_2h", Qty: 5},
}

// GiveSpeedupPack : met DevSpeedupPack dans le Sac du joueur nommé
// (utilisé par `admin_tool give-speedups`). Le Sac n'est pas gardé en
// mémoire par le moteur : on peut le lancer serveur allumé.
func GiveSpeedupPack(db *gorm.DB, username string) error {
	var p domain.Player
	if err := db.Where("username = ?", username).First(&p).Error; err != nil {
		return fmt.Errorf("joueur %q introuvable : %w", username, err)
	}
	return addItems(db, p.ID, DevSpeedupPack)
}

// applyProductionBoost : un boost de production sur un bâtiment producteur de
// l'île. Un bâtiment déjà boosté garde son bonus et gagne du temps.
func applyProductionBoost(tx *gorm.DB, island *domain.Island, def economy.ItemDef, qty int, buildingID string) (string, error) {
	id, err := uuid.Parse(buildingID)
	if err != nil {
		return "", userErr("Choisis le bâtiment à booster.")
	}
	var b *domain.Building
	for i := range island.Buildings {
		if island.Buildings[i].ID == id {
			b = &island.Buildings[i]
		}
	}
	if b == nil {
		return "", userErr("Ce bâtiment n'est pas sur ton île.")
	}
	if _, ok := economy.ProductionBuildings[b.Type]; !ok {
		return "", userErr("Un boost de production s'utilise sur la Scierie, la Carrière, la Mine d'Or ou la Distillerie.")
	}
	if b.Level < 1 {
		return "", userErr("Ce bâtiment ne produit pas encore : attends la fin de sa construction.")
	}
	now := time.Now()
	until := economy.ExtendUntil(b.BoostUntil, 0, now)
	until = until.Add(time.Duration(def.Boost.Seconds*qty) * time.Second)
	percent := def.Boost.Percent
	if economy.BoostMultiplier(b.BoostUntil, b.BoostPercent, now) > 0 && b.BoostPercent > percent {
		percent = b.BoostPercent // on ne baisse jamais un bonus en cours
	}
	if err := tx.Model(&domain.Building{}).Where("id = ?", b.ID).
		UpdateColumns(map[string]interface{}{"boost_until": until, "boost_percent": percent}).Error; err != nil {
		return "", err
	}
	b.BoostUntil, b.BoostPercent = &until, percent
	return fmt.Sprintf("%s : +%.0f %% de production jusqu'au %s", buildingNameFR(b.Type), percent, economy.InParis(until).Format("02/01 à 15:04")), nil
}

func buildingNameFR(t string) string {
	if t == "Tavern" {
		return "Taverne"
	}
	return t
}
