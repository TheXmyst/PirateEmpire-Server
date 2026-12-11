package api

// =============================================================================
//  PROFIL DU JOUEUR  (handlers_profile.go)
// =============================================================================
//
// Ouvert en cliquant sur le cadre pseudo / île / niveau en haut à gauche.
//
//   GET  /profile              avatars possibles (débloqués ou non)
//   POST /profile/username     {username}     pseudo, UNE seule fois (définitif)
//   POST /profile/island-name  {name}         nom de l'île, 1 fois par 30 jours
//   POST /profile/avatar       {template_id}  avatar = un capitaine débloqué
//
// Le pseudo sert à se connecter : après le changement, on se connecte avec
// le nouveau. L'ancien nom recopié ailleurs (chat, expéditeur du courrier,
// classement du boss) est remplacé en même temps.
// =============================================================================

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/profile"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
)

// IslandRenameCooldown : délai entre deux changements du nom de l'île.
const IslandRenameCooldown = 30 * 24 * time.Hour

// Nom d'île : lettres (accents compris), chiffres, espaces, apostrophes,
// tirets et points, 3 à 24 caractères.
var islandNamePattern = regexp.MustCompile(`^[\p{L}\p{N} '’.\-]{3,24}$`)

// profileNow : l'heure, remplaçable dans les tests.
var profileNow = time.Now

func profileErr(c echo.Context, code int, msg string) error {
	return c.JSON(code, map[string]string{"error": msg})
}

// ChangeUsername : POST /profile/username — une seule fois par compte.
func ChangeUsername(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return profileErr(c, http.StatusUnauthorized, "Connexion requise, reconnecte-toi")
	}
	var req struct {
		Username string `json:"username"`
	}
	if err := c.Bind(&req); err != nil {
		return profileErr(c, http.StatusBadRequest, "Requête invalide")
	}
	name := strings.TrimSpace(req.Username)
	if !validUsername(name) {
		return profileErr(c, http.StatusBadRequest, "Pseudo invalide : 3 à 20 caractères, lettres, chiffres, _ ou -")
	}

	var newName string
	err := repository.GetDB().Transaction(func(tx *gorm.DB) error {
		var me domain.Player
		if err := tx.First(&me, "id = ?", player.ID).Error; err != nil {
			return echo.NewHTTPError(http.StatusNotFound, "Joueur introuvable")
		}
		if me.UsernameChanged {
			return echo.NewHTTPError(http.StatusConflict, "Ton pseudo a déjà été changé, il est définitif")
		}
		if name == me.Username {
			return echo.NewHTTPError(http.StatusBadRequest, "C'est déjà ton pseudo")
		}
		var n int64
		tx.Model(&domain.Player{}).Where("LOWER(username) = LOWER(?) AND id <> ?", name, me.ID).Count(&n)
		if n > 0 {
			return echo.NewHTTPError(http.StatusConflict, "Ce pseudo est déjà pris")
		}
		if err := tx.Model(&domain.Player{}).Where("id = ? AND username_changed = ?", me.ID, false).
			Updates(map[string]interface{}{"username": name, "username_changed": true}).Error; err != nil {
			return echo.NewHTTPError(http.StatusConflict, "Ce pseudo est déjà pris")
		}
		// L'ancien nom recopié ailleurs suit le changement.
		tx.Model(&domain.ChatMessage{}).Where("player_id = ?", me.ID).Update("author", name)
		tx.Model(&domain.Mail{}).Where("from_id = ?", me.ID).Update("from_name", name)
		tx.Model(&domain.EventAttempt{}).Where("player_id = ?", me.ID).Update("player_name", name)
		newName = name
		return nil
	})
	if he, ok := err.(*echo.HTTPError); ok {
		return profileErr(c, he.Code, he.Message.(string))
	}
	if err != nil {
		return profileErr(c, http.StatusInternalServerError, "Impossible de changer le pseudo")
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"status": "ok", "username": newName})
}

// RenameIsland : POST /profile/island-name — une fois tous les 30 jours.
func RenameIsland(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return profileErr(c, http.StatusUnauthorized, "Connexion requise, reconnecte-toi")
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := c.Bind(&req); err != nil {
		return profileErr(c, http.StatusBadRequest, "Requête invalide")
	}
	name := strings.Join(strings.Fields(req.Name), " ") // espaces en trop retirés
	if !islandNamePattern.MatchString(name) {
		return profileErr(c, http.StatusBadRequest, "Nom invalide : 3 à 24 caractères, lettres, chiffres, espaces, ' ou -")
	}
	now := profileNow()
	db := repository.GetDB()
	var me domain.Player
	if err := db.First(&me, "id = ?", player.ID).Error; err != nil {
		return profileErr(c, http.StatusNotFound, "Joueur introuvable")
	}
	if me.IslandRenamedAt != nil {
		if next := me.IslandRenamedAt.Add(IslandRenameCooldown); now.Before(next) {
			return c.JSON(http.StatusConflict, map[string]interface{}{
				"error":   "Tu pourras renommer ton île le " + economy.InParis(next).Format("02/01/2006"),
				"next_at": next,
			})
		}
	}
	var island domain.Island
	if err := db.Where("player_id = ?", me.ID).First(&island).Error; err != nil {
		return profileErr(c, http.StatusNotFound, "Aucune île trouvée")
	}
	if island.Name == name {
		return profileErr(c, http.StatusBadRequest, "C'est déjà le nom de ton île")
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&domain.Island{}).Where("id = ?", island.ID).Update("name", name).Error; err != nil {
			return err
		}
		return tx.Model(&domain.Player{}).Where("id = ?", me.ID).Update("island_renamed_at", now).Error
	})
	if err != nil {
		return profileErr(c, http.StatusInternalServerError, "Impossible de renommer l'île")
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"status": "ok", "name": name,
		"next_at": now.Add(IslandRenameCooldown)})
}

// SetAvatar : POST /profile/avatar — un capitaine que le joueur a débloqué.
func SetAvatar(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return profileErr(c, http.StatusUnauthorized, "Connexion requise, reconnecte-toi")
	}
	var req struct {
		TemplateID string `json:"template_id"`
	}
	if err := c.Bind(&req); err != nil {
		return profileErr(c, http.StatusBadRequest, "Requête invalide")
	}
	db := repository.GetDB()
	if req.TemplateID == "" || !profile.Owns(db, player.ID, req.TemplateID) {
		return profileErr(c, http.StatusForbidden, "Tu n'as pas encore débloqué ce capitaine")
	}
	if err := db.Model(&domain.Player{}).Where("id = ?", player.ID).Update("avatar", req.TemplateID).Error; err != nil {
		return profileErr(c, http.StatusInternalServerError, "Impossible de changer l'avatar")
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"status": "ok", "avatar": req.TemplateID})
}

// ProfileAvatar : un avatar possible (un des 40 capitaines).
type ProfileAvatar struct {
	TemplateID string `json:"template_id"`
	Name       string `json:"name"`
	Rarity     string `json:"rarity"`
	Unlocked   bool   `json:"unlocked"`
}

// GetProfile : GET /profile — les avatars (débloqués d'abord, du plus rare
// au plus commun), l'avatar affiché et la date du prochain renommage d'île.
func GetProfile(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return profileErr(c, http.StatusUnauthorized, "Connexion requise, reconnecte-toi")
	}
	db := repository.GetDB()
	var owned []string
	db.Model(&domain.Captain{}).Where("player_id = ?", player.ID).Pluck("template_id", &owned)
	has := make(map[string]bool, len(owned))
	for _, t := range owned {
		has[t] = true
	}
	var unlocked, locked []ProfileAvatar
	for _, r := range []domain.CaptainRarity{domain.RarityUltra, domain.RarityLegendary, domain.RarityRare, domain.RarityCommon} {
		for _, t := range economy.GetTemplatesByRarity(r) {
			a := ProfileAvatar{TemplateID: t.TemplateID, Name: t.Name, Rarity: string(t.Rarity), Unlocked: has[t.TemplateID]}
			if a.Unlocked {
				unlocked = append(unlocked, a)
			} else {
				locked = append(locked, a)
			}
		}
	}
	var me domain.Player
	db.Select("id, island_renamed_at, username_changed").First(&me, "id = ?", player.ID)
	out := map[string]interface{}{
		"avatars":          append(unlocked, locked...),
		"avatar":           profile.AvatarsFor(db, []uuid.UUID{player.ID})[player.ID],
		"username_changed": me.UsernameChanged,
	}
	if me.IslandRenamedAt != nil {
		if next := me.IslandRenamedAt.Add(IslandRenameCooldown); profileNow().Before(next) {
			out["island_next_at"] = next
		}
	}
	return c.JSON(http.StatusOK, out)
}
