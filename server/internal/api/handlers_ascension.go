package api

import (
	"errors"
	"fmt"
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
// Montée de rareté des capitaines (10/12/2026). Règles :
// economy/captain_ascension.go et docs/montee-rarete.md.
//   GET  /ascension        : capitaine de la semaine, suivant, Larmes et Cœurs,
//                            fragments, bannière du jour à montrer ?
//   POST /ascension/popup-seen : bannière vue (revient le lendemain)
//   POST /captains/ascend  : faire monter un capitaine d'une rareté
//   POST /dev/ascension    : triches du menu dev (sur son propre compte)
// =====================================================================

// nowFunc : l'heure (remplaçable dans les tests).
var nowFunc = time.Now

// AscensionWeekInfo : un capitaine de la semaine.
type AscensionWeekInfo struct {
	TemplateID string `json:"template_id"`
	Name       string `json:"name"`
	Rarity     string `json:"rarity"` // rareté d'origine
	SkillID    string `json:"skill_id"`
	// Talent au niveau 1 (texte), pour la bannière.
	EffectLines []string `json:"effect_lines,omitempty"`
}

// AscensionInfo : réponse de GET /ascension.
type AscensionInfo struct {
	Week     AscensionWeekInfo                `json:"week"`
	Next     AscensionWeekInfo                `json:"next"`
	EndsAt   time.Time                        `json:"ends_at"`
	Forced   bool                             `json:"forced,omitempty"` // triche dev
	Tears    int                              `json:"tears"`
	Hearts   int                              `json:"hearts"`
	Steps    map[string]economy.AscensionCost `json:"steps"`
	TearsID  string                           `json:"tears_item"`
	HeartsID string                           `json:"heart_item"`
	// Fenêtre « Capitaine de la semaine » (13/12/2026).
	Shards     int    `json:"shards"`                 // fragments du capitaine de la semaine
	Owned      bool   `json:"owned"`                  // le joueur l'a recruté
	OwnedRar   string `json:"owned_rarity,omitempty"` // rareté actuelle du meilleur exemplaire
	StarsFull  bool   `json:"stars_full"`             // prêt pour la montée (étoiles pleines)
	NextRarity string `json:"next_rarity,omitempty"`  // prochaine rareté (montée)
	// ShowPopup : première connexion du jour, la bannière n'a pas encore été vue.
	ShowPopup bool `json:"show_popup"`
}

func weekInfo(t economy.CaptainTemplate) AscensionWeekInfo {
	return AscensionWeekInfo{TemplateID: t.TemplateID, Name: t.Name, Rarity: string(t.Rarity), SkillID: t.SkillID,
		EffectLines: economy.CaptainEffectLines(&domain.Captain{Level: 1, SkillID: t.SkillID, Rarity: t.Rarity})}
}

func itemCount(tx *gorm.DB, playerID uuid.UUID, id string) int {
	var row domain.PlayerItem
	if tx.Where("player_id = ? AND item_id = ?", playerID, id).First(&row).Error != nil {
		return 0
	}
	return row.Qty
}

func buildAscensionInfo(tx *gorm.DB, playerID uuid.UUID) AscensionInfo {
	now := nowFunc()
	cfg := economy.GetAscensionConfig()
	week, forced := economy.WeekCaptainFor(playerID, now)
	idx, _, end := economy.AscensionWeek(now)
	next, _ := economy.WeekCaptainByIndex(idx + 1)
	info := AscensionInfo{
		Week: weekInfo(week), Next: weekInfo(next), EndsAt: end, Forced: forced,
		Tears: itemCount(tx, playerID, cfg.TearsItem), Hearts: itemCount(tx, playerID, cfg.HeartItem),
		Steps: cfg.Steps, TearsID: cfg.TearsItem, HeartsID: cfg.HeartItem,
	}
	var w domain.CaptainShardWallet
	if tx.Where("player_id = ? AND template_id = ?", playerID, week.TemplateID).Limit(1).Find(&w).RowsAffected > 0 {
		info.Shards = w.Shards
	}
	var caps []domain.Captain
	tx.Where("player_id = ? AND template_id = ?", playerID, week.TemplateID).Find(&caps)
	var best *domain.Captain
	for i := range caps {
		c := &caps[i]
		if best == nil || economy.RarityIndex(c.Rarity) > economy.RarityIndex(best.Rarity) ||
			(c.Rarity == best.Rarity && c.Stars+c.AscStars > best.Stars+best.AscStars) {
			best = c
		}
	}
	if best != nil {
		info.Owned, info.OwnedRar, info.StarsFull = true, string(best.Rarity), economy.CaptainStarsFull(best)
		if to, ok := economy.NextRarity(best.Rarity); ok {
			info.NextRarity = string(to)
		}
	}
	var seen int64
	tx.Model(&domain.PlayerPeriodClaim{}).Where("player_id = ? AND period = ? AND claim_id = ?",
		playerID, economy.DayPeriod(economy.ParisDay(now)), weekPopupClaim).Count(&seen)
	info.ShowPopup = seen == 0 && week.TemplateID != ""
	return info
}

// weekPopupClaim : bannière « Capitaine de la semaine » vue aujourd'hui.
const weekPopupClaim = "week_captain_popup"

// SeenWeekPopup : POST /ascension/popup-seen — la bannière du capitaine de la
// semaine ne revient qu'à la première connexion du lendemain (minuit, Paris).
func SeenWeekPopup(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	now := nowFunc()
	row := domain.PlayerPeriodClaim{PlayerID: player.ID, Period: economy.DayPeriod(economy.ParisDay(now)),
		ClaimID: weekPopupClaim, ClaimedAt: now}
	if err := repository.GetDB().Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

// GetAscension : GET /ascension
func GetAscension(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	return c.JSON(http.StatusOK, buildAscensionInfo(repository.GetDB(), player.ID))
}

// AscendCheck : ce que la fiche du capitaine affiche pour la montée.
type AscendCheck struct {
	CanAscend     bool                   `json:"can_ascend"`
	Reason        string                 `json:"ascend_reason,omitempty"` // pourquoi pas
	To            string                 `json:"ascend_to,omitempty"`     // rareté visée
	Cost          *economy.AscensionCost `json:"ascend_cost,omitempty"`
	IsWeekCaptain bool                   `json:"is_week_captain"`
}

// ascendCheck : le capitaine peut-il monter maintenant ? (sans vérifier la
// flotte, faite à la montée). have = fragments, Larmes, Cœurs, or du joueur.
func ascendCheck(c *domain.Captain, week economy.CaptainTemplate, shards, tears, hearts int, gold float64) AscendCheck {
	out := AscendCheck{IsWeekCaptain: c.TemplateID == week.TemplateID}
	to, ok := economy.NextRarity(c.Rarity)
	if !ok {
		out.Reason = "Rareté maximale atteinte"
		return out
	}
	out.To = string(to)
	if cost, ok := economy.AscensionCostTo(to); ok {
		out.Cost = &cost
	}
	switch {
	case !economy.CaptainStarsFull(c):
		if economy.IsAscended(c) {
			out.Reason = "Remplis d'abord ses 5 étoiles de couleur"
		} else {
			out.Reason = "Monte d'abord ses 5 étoiles"
		}
	case out.Cost == nil:
		out.Reason = "Montée indisponible"
	case shards < out.Cost.Shards:
		out.Reason = fmt.Sprintf("Il faut %d fragments (tu en as %d)", out.Cost.Shards, shards)
	case tears < out.Cost.Tears:
		out.Reason = fmt.Sprintf("Il faut %d Larmes de Kraken (tu en as %d)", out.Cost.Tears, tears)
	case hearts < out.Cost.Hearts:
		out.Reason = fmt.Sprintf("Il faut %d Cœurs de Léviathan (tu en as %d)", out.Cost.Hearts, hearts)
	case gold < out.Cost.Gold:
		out.Reason = fmt.Sprintf("Il faut %.0f or (tu en as %.0f)", out.Cost.Gold, gold)
	default:
		out.CanAscend = true
	}
	return out
}

// AscendRequest : POST /captains/ascend
type AscendRequest struct {
	CaptainID uuid.UUID `json:"captain_id"`
}

// AscendCaptain : POST /captains/ascend. Le capitaine garde ses étoiles
// jaunes ; ses demi-étoiles de couleur repartent à 0 dans la nouvelle rareté.
func AscendCaptain(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Authentification requise"})
	}
	req := new(AscendRequest)
	if err := c.Bind(req); err != nil || req.CaptainID == uuid.Nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	cfg := economy.GetAscensionConfig()
	var cpt *domain.Captain
	var from domain.CaptainRarity
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		var err error
		cpt, err = loadCaptainForGear(tx, player.ID, req.CaptainID)
		if err != nil {
			var ue errUser
			if errors.As(err, &ue) {
				return userErr("%s", replaceGearWord(ue.msg))
			}
			return err
		}
		island, err := loadItemIsland(tx, player.ID)
		if err != nil {
			return err
		}
		var wallet domain.CaptainShardWallet
		tx.Where("player_id = ? AND template_id = ?", player.ID, cpt.TemplateID).First(&wallet)
		week, _ := economy.WeekCaptainFor(player.ID, nowFunc())
		chk := ascendCheck(cpt, week, wallet.Shards, itemCount(tx, player.ID, cfg.TearsItem),
			itemCount(tx, player.ID, cfg.HeartItem), island.Resources[domain.Gold])
		if !chk.CanAscend {
			return userErr("%s", chk.Reason)
		}
		cost := *chk.Cost
		// Fragments : seulement si le portefeuille n'a pas bougé entre-temps.
		if cost.Shards > 0 {
			res := tx.Model(&domain.CaptainShardWallet{}).
				Where("id = ? AND shards >= ?", wallet.ID, cost.Shards).
				Updates(map[string]interface{}{"shards": gorm.Expr("shards - ?", cost.Shards), "updated_at": time.Now()})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return userErr("Pas assez de fragments")
			}
		}
		if err := takeItems(tx, player.ID, map[string]int{cfg.TearsItem: cost.Tears, cfg.HeartItem: cost.Hearts}); err != nil {
			return err
		}
		if cost.Gold > 0 {
			island.Resources[domain.Gold] -= cost.Gold
			if err := saveIslandResources(tx, island); err != nil {
				return err
			}
		}
		// Rareté : seulement si elle n'a pas changé (deux clics en même temps).
		from = cpt.Rarity
		res := tx.Model(&domain.Captain{}).Where("id = ? AND rarity = ?", cpt.ID, from).
			Updates(map[string]interface{}{"rarity": chk.To, "asc_stars": 0, "updated_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return userErr("Le capitaine a changé entre-temps, réessaie")
		}
		cpt.Rarity, cpt.AscStars = domain.CaptainRarity(chk.To), 0
		return nil
	})
	if err != nil {
		return gearError(c, err)
	}
	fmt.Printf("[ASCEND] player=%s captain=%s template=%s %s->%s\n", player.ID, cpt.ID, cpt.TemplateID, from, cpt.Rarity)
	countWeekCaptain(repository.GetDB(), player.ID, cpt.TemplateID, economy.CounterWeekCptStarUps)
	return c.JSON(http.StatusOK, map[string]interface{}{
		"message":   fmt.Sprintf("%s est maintenant %s !", cpt.Name, rarityNameFR(cpt.Rarity)),
		"captain":   cpt.ToDTO(),
		"ascension": buildAscensionInfo(repository.GetDB(), player.ID),
	})
}

// replaceGearWord : le message « au port » de l'équipement, adapté à la montée.
func replaceGearWord(msg string) string {
	const gear = "pour changer son équipement"
	if n := len(msg) - len(gear); n > 0 && msg[n:] == gear {
		return msg[:n] + "pour le faire monter de rareté"
	}
	return msg
}

func rarityNameFR(r domain.CaptainRarity) string {
	switch r {
	case domain.RarityCommon:
		return "commun"
	case domain.RarityUncommon:
		return "peu commun"
	case domain.RarityRare:
		return "rare"
	case domain.RarityEpic:
		return "épique"
	case domain.RarityLegendary:
		return "légendaire"
	case domain.RarityUltra:
		return "UL"
	case domain.RarityLR:
		return "LR"
	}
	return string(r)
}

// upgradeHalfStar : amélioration d'un capitaine monté (une demi-étoile de
// couleur). Appelée par UpgradeCaptainStars dans sa transaction.
func upgradeHalfStar(tx *gorm.DB, playerID uuid.UUID, captain *domain.Captain) (cost, shardsAfter int, err error) {
	cost, err = economy.HalfStarCost(captain.Rarity, captain.AscStars)
	if err != nil {
		return 0, 0, userErr("Capitaine déjà au maximum (5 étoiles de couleur)")
	}
	var wallet domain.CaptainShardWallet
	if tx.Where("player_id = ? AND template_id = ?", playerID, captain.TemplateID).First(&wallet).Error != nil || wallet.Shards < cost {
		return 0, 0, userErr("Pas assez de fragments (besoin: %d, avez: %d)", cost, wallet.Shards)
	}
	res := tx.Model(&domain.CaptainShardWallet{}).Where("id = ? AND shards >= ?", wallet.ID, cost).
		Updates(map[string]interface{}{"shards": gorm.Expr("shards - ?", cost), "updated_at": time.Now()})
	if res.Error != nil {
		return 0, 0, res.Error
	}
	if res.RowsAffected == 0 {
		return 0, 0, userErr("Pas assez de fragments")
	}
	res = tx.Model(&domain.Captain{}).Where("id = ? AND asc_stars = ?", captain.ID, captain.AscStars).
		Updates(map[string]interface{}{"asc_stars": captain.AscStars + 1, "updated_at": time.Now()})
	if res.Error != nil {
		return 0, 0, res.Error
	}
	if res.RowsAffected == 0 {
		return 0, 0, userErr("Le capitaine a changé entre-temps, réessaie")
	}
	captain.AscStars++
	return cost, wallet.Shards - cost, nil
}

// ---------------------------------------------------------------------
// Triches (menu dev F1), sur son propre compte seulement.
// ---------------------------------------------------------------------

// DevAscensionRequest : action = "spawn_elites" (élites de ta mer tout de
// suite), "next_captain" (capitaine de la semaine
// suivant), "reset_captain" (revenir au tirage), "materials" (+100 Larmes,
// +5 Cœurs, +1 M d'or), "shards" (+500 fragments du capitaine de la
// semaine), "max_stars" (étoiles au maximum pour le capitaine de la semaine).
type DevAscensionRequest struct {
	Action string `json:"action"`
}

// DevAscension : POST /dev/ascension
func DevAscension(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if err := checkDevAccess(player); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Accès refusé : menu développeur"})
	}
	req := new(DevAscensionRequest)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	cfg := economy.GetAscensionConfig()
	db := repository.GetDB()
	week, _ := economy.WeekCaptainFor(player.ID, nowFunc())
	var msg string
	err := db.Transaction(func(tx *gorm.DB) error {
		switch req.Action {
		case "spawn_elites":
			// Élites de ta mer (Krakens I, II, III) tout de suite.
			n, err := economy.DevSpawnElites(player.ID)
			if err != nil {
				return userErr("%s", err.Error())
			}
			msg = fmt.Sprintf("%d Krakens d'élite dans ta mer", n)
		case "next_captain":
			pool := economy.AllCaptainTemplatesSorted()
			next := pool[0]
			for i, t := range pool {
				if t.TemplateID == week.TemplateID {
					next = pool[(i+1)%len(pool)]
				}
			}
			economy.SetDevWeekCaptain(player.ID, next.TemplateID)
			msg = "Capitaine de la semaine (pour toi) : " + next.Name
		case "reset_captain":
			economy.SetDevWeekCaptain(player.ID, "")
			t, _ := economy.WeekCaptainFor(player.ID, nowFunc())
			msg = "Capitaine de la semaine revenu au tirage : " + t.Name
		case "materials":
			if err := addItems(tx, player.ID, []economy.Grant{{Item: cfg.TearsItem, Qty: 100}, {Item: cfg.HeartItem, Qty: 5}}); err != nil {
				return err
			}
			island, err := loadItemIsland(tx, player.ID)
			if err != nil {
				return err
			}
			island.Resources[domain.Gold] += 1000000
			if err := saveIslandResources(tx, island); err != nil {
				return err
			}
			msg = "+100 Larmes de Kraken, +5 Cœurs de Léviathan, +1 000 000 or (dans la limite de l'Entrepôt)"
		case "shards":
			var w domain.CaptainShardWallet
			if tx.Where("player_id = ? AND template_id = ?", player.ID, week.TemplateID).First(&w).Error != nil {
				w = domain.CaptainShardWallet{ID: uuid.New(), PlayerID: player.ID, TemplateID: week.TemplateID}
			}
			w.Shards += 500
			w.UpdatedAt = time.Now()
			if err := tx.Save(&w).Error; err != nil {
				return err
			}
			msg = fmt.Sprintf("+500 fragments de %s (total %d)", week.Name, w.Shards)
		case "max_stars":
			var list []domain.Captain
			if err := tx.Where("player_id = ? AND template_id = ?", player.ID, week.TemplateID).Find(&list).Error; err != nil {
				return err
			}
			if len(list) == 0 {
				return userErr("Tu n'as pas %s (capitaine de la semaine)", week.Name)
			}
			for i := range list {
				upd := map[string]interface{}{"stars": economy.GetMaxStars(list[i].Rarity)}
				if economy.IsAscended(&list[i]) {
					upd["asc_stars"] = economy.MaxAscStars
				}
				if err := tx.Model(&domain.Captain{}).Where("id = ?", list[i].ID).Updates(upd).Error; err != nil {
					return err
				}
			}
			msg = week.Name + " : étoiles au maximum"
		default:
			return userErr("Action inconnue")
		}
		return nil
	})
	if err != nil {
		return gearError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"message": msg, "ascension": buildAscensionInfo(db, player.ID)})
}
