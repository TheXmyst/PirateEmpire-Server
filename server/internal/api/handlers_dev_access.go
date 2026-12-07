package api

// =============================================================================
//  ACCÈS DÉVELOPPEUR  (handlers_dev_access.go)
// =============================================================================
//
// Un joueur « dev » peut ouvrir le menu développeur (F1) et utiliser les
// triches sur SON PROPRE compte (ressources, finir chantiers/recherches/
// navires, avancer le temps, capitaines, tickets, combat simulé).
//
// Ce n'est PAS un admin : aucun passe-droit de jeu (PvP sur un joueur protégé,
// océan primordial, boutique gratuite), ni annonces, ni dons d'objets aux
// autres, ni boss, ni remise à niveau des technos.
//
// Seul un admin donne ou retire ce droit :
//   GET  /admin/devs           liste des joueurs dev
//   POST /admin/devs           {username, grant} : donner (true) / retirer (false)
//
// Le droit est relu en base à chaque requête (auth.RequireAuth), donc un
// retrait prend effet tout de suite, même si le joueur a encore le jeu ouvert.
// =============================================================================

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/mail"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
)

// checkDevAccess : admin OU joueur dev. Pour les triches qui ne touchent que
// le compte du joueur connecté. Tout ce qui touche les autres joueurs reste
// derrière checkDevAdmin.
func checkDevAccess(player *domain.Player) error {
	if player == nil {
		return fmt.Errorf("authentication required")
	}
	if !player.IsAdmin && !player.IsDev {
		return fmt.Errorf("forbidden: dev only")
	}
	return nil
}

const msgDevOnly = "Accès refusé : réservé aux développeurs"

// DevAccessEntry : une ligne de la liste des joueurs dev.
type DevAccessEntry struct {
	Username string `json:"username"`
}

// AdminListDevs : GET /admin/devs.
func AdminListDevs(c echo.Context) error {
	if err := checkDevAdmin(auth.GetAuthenticatedPlayer(c)); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Réservé aux admins"})
	}
	var players []domain.Player
	if err := repository.GetDB().Select("username").Where("is_dev = ?", true).
		Order("LOWER(username)").Find(&players).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Impossible de lister les joueurs"})
	}
	out := make([]DevAccessEntry, 0, len(players))
	for _, p := range players {
		out = append(out, DevAccessEntry{Username: p.Username})
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"devs": out})
}

// SetDevAccessRequest : POST /admin/devs.
type SetDevAccessRequest struct {
	Username string `json:"username"`
	Grant    bool   `json:"grant"`
}

// AdminSetDev : POST /admin/devs — donne ou retire l'accès dev à un joueur.
func AdminSetDev(c echo.Context) error {
	admin := auth.GetAuthenticatedPlayer(c)
	if err := checkDevAdmin(admin); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Réservé aux admins"})
	}
	var req SetDevAccessRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	name := strings.TrimSpace(req.Username)
	if name == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Écris le pseudo du joueur"})
	}
	db := repository.GetDB()
	var target domain.Player
	if err := db.Select("id", "username", "is_admin", "is_dev").
		Where("LOWER(username) = LOWER(?)", name).First(&target).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Aucun joueur ne s'appelle « " + name + " »"})
	}
	if target.IsAdmin {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": target.Username + " est admin : le menu dev complet lui est déjà ouvert"})
	}
	if target.IsDev == req.Grant {
		if req.Grant {
			return c.JSON(http.StatusOK, map[string]string{"message": target.Username + " a déjà l'accès dev", "username": target.Username})
		}
		return c.JSON(http.StatusOK, map[string]string{"message": target.Username + " n'avait pas l'accès dev", "username": target.Username})
	}
	if err := db.Model(&domain.Player{}).Where("id = ?", target.ID).Update("is_dev", req.Grant).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}

	var subject, body, msg string
	if req.Grant {
		subject = "Accès développeur activé"
		body = "Tu as maintenant accès au menu développeur ! Ouvre-le avec F1 sur PC, ou avec le bouton </> sur téléphone.\n\n" +
			"Les triches ne touchent que ton propre compte. Amuse-toi bien et fais-nous remonter les bugs !"
		msg = "Accès dev donné à " + target.Username
	} else {
		subject = "Accès développeur retiré"
		body = "Ton accès au menu développeur a été retiré. Merci pour ton aide !"
		msg = "Accès dev retiré à " + target.Username
	}
	_ = mail.System(db, target.ID, "dev_access", subject, body)
	fmt.Printf("[ADMIN] %s: dev access %v -> %s\n", admin.Username, req.Grant, target.Username)
	return c.JSON(http.StatusOK, map[string]string{"message": msg, "username": target.Username})
}
