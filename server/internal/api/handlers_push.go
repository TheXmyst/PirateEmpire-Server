package api

// =============================================================================
//  NOTIFICATIONS DE L'APPLI ANDROID  (handlers_push.go)
// =============================================================================
//
//   GET  /push/config      configuration Firebase pour l'appli (publique)
//   POST /push/register    {token}  ce téléphone reçoit les notifications
//   POST /push/unregister  {token}  ce téléphone ne les reçoit plus (déconnexion)
//   GET  /push/settings             familles activées (Réglages > Notifications)
//   POST /push/settings    {...}    les changer
//
// L'envoi lui-même est dans internal/push.
// =============================================================================

import (
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm/clause"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/push"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
)

// maxDevicesPerPlayer : au-delà, les plus vieux téléphones sont oubliés.
const maxDevicesPerPlayer = 5

// GetPushConfig : de quoi démarrer Firebase dans l'appli. enabled=false si
// le serveur n'a pas (encore) les fichiers Firebase.
func GetPushConfig(c echo.Context) error {
	cc := push.Client()
	if cc == nil {
		return c.JSON(http.StatusOK, map[string]any{"enabled": false})
	}
	return c.JSON(http.StatusOK, map[string]any{"enabled": true, "firebase": cc})
}

type pushTokenRequest struct {
	Token string `json:"token"`
}

func readPushToken(c echo.Context) (string, bool) {
	var req pushTokenRequest
	if err := c.Bind(&req); err != nil {
		return "", false
	}
	t := strings.TrimSpace(req.Token)
	if len(t) < 20 || len(t) > 500 {
		return "", false
	}
	return t, true
}

// RegisterPushDevice : le téléphone du joueur connecté reçoit ses
// notifications. Le même téléphone passé sur un autre compte change de
// propriétaire.
func RegisterPushDevice(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non connecté"})
	}
	token, ok := readPushToken(c)
	if !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Jeton invalide"})
	}
	db := repository.GetDB()
	dev := domain.PushDevice{Token: token, PlayerID: player.ID, Platform: "android", UpdatedAt: time.Now().UTC()}
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "token"}},
		DoUpdates: clause.AssignmentColumns([]string{"player_id", "platform", "updated_at"}),
	}).Create(&dev).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur serveur"})
	}
	// Ménage : pas plus de maxDevicesPerPlayer téléphones par joueur.
	var devices []domain.PushDevice
	db.Where("player_id = ?", player.ID).Order("updated_at DESC").Find(&devices)
	for i := maxDevicesPerPlayer; i < len(devices); i++ {
		db.Delete(&domain.PushDevice{}, "token = ?", devices[i].Token)
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true})
}

// UnregisterPushDevice : à la déconnexion, le téléphone ne reçoit plus les
// notifications de ce compte.
func UnregisterPushDevice(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non connecté"})
	}
	token, ok := readPushToken(c)
	if !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Jeton invalide"})
	}
	repository.GetDB().Delete(&domain.PushDevice{}, "token = ? AND player_id = ?", token, player.ID)
	return c.JSON(http.StatusOK, map[string]any{"ok": true})
}

// GetPushSettings : familles activées.
func GetPushSettings(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non connecté"})
	}
	return c.JSON(http.StatusOK, push.LoadSettings(repository.GetDB(), player.ID))
}

// SetPushSettings : enregistre les familles activées.
func SetPushSettings(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Non connecté"})
	}
	db := repository.GetDB()
	cur := push.LoadSettings(db, player.ID)
	next := cur
	if err := c.Bind(&next); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	next.PlayerID = player.ID
	next.LastReminderDay = cur.LastReminderDay
	if err := db.Save(&next).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur serveur"})
	}
	return c.JSON(http.StatusOK, next)
}
