package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/mail"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// =============================================================================
//  MESSAGERIE  (bouton « Messages » de la barre du bas)
//
//   GET  /mail/unread          nombre de messages non lus par onglet (sondé
//                              toutes les 30 s par le client, pour la pastille)
//   GET  /mail?category=...    liste (sans le rapport de combat), récents d'abord
//   GET  /mail/:id             un message + son rapport de combat ; le marque lu
//   POST /mail/read-all        tout marquer comme lu (un onglet ou tous)
//   POST /mail/delete          supprimer des messages
//   POST /mail/send            message privé à un joueur
//   POST /admin/mail/announce  annonce admin (un joueur ou tout le monde)
//
// Les envois et le ménage sont dans internal/mail.
// =============================================================================

// MailListLimit : nombre maximum de messages renvoyés par GET /mail.
const MailListLimit = 100

// mailRateWindow : délai minimum entre deux messages privés d'un même joueur.
const mailRateWindow = 5 * time.Second

var mailRateLimiter = struct {
	sync.Mutex
	last map[uuid.UUID]time.Time
}{last: make(map[uuid.UUID]time.Time)}

// MailUnreadResponse : non lus par onglet.
type MailUnreadResponse struct {
	Combat  int `json:"combat"`
	Prive   int `json:"prive"`
	Annonce int `json:"annonce"`
	Total   int `json:"total"`
}

// MailListResponse : une page de la boîte.
type MailListResponse struct {
	Messages []domain.Mail      `json:"messages"`
	Unread   MailUnreadResponse `json:"unread"`
}

// MailDetailResponse : un message ouvert.
type MailDetailResponse struct {
	Message domain.Mail     `json:"message"`
	Report  json.RawMessage `json:"report,omitempty"`
}

func mailUnread(db *gorm.DB, playerID uuid.UUID) MailUnreadResponse {
	var rows []struct {
		Category string
		N        int
	}
	db.Model(&domain.Mail{}).Select("category, COUNT(*) AS n").
		Where("player_id = ? AND read = ?", playerID, false).Group("category").Scan(&rows)
	var out MailUnreadResponse
	for _, r := range rows {
		switch r.Category {
		case mail.CatCombat:
			out.Combat = r.N
		case mail.CatPrive:
			out.Prive = r.N
		case mail.CatAnnonce:
			out.Annonce = r.N
		}
		out.Total += r.N
	}
	return out
}

// checkProtectionEnd prévient (une seule fois) un joueur récent que sa
// protection débutant est terminée. Les vieux comptes ne reçoivent rien.
func checkProtectionEnd(db *gorm.DB, player *domain.Player, now time.Time) {
	if player.CreatedAt.IsZero() || now.Sub(player.CreatedAt) > economy.BeginnerProtectionDuration+48*time.Hour {
		return
	}
	if mail.HasKind(db, player.ID, "protection_end") {
		return
	}
	var island domain.Island
	if err := db.Preload("Buildings").Where("player_id = ?", player.ID).First(&island).Error; err != nil {
		return
	}
	if economy.IsBeginnerProtected(player, economy.TownHallLevel(&island), now) {
		return
	}
	body := "Les autres joueurs peuvent maintenant attaquer ton île. Garde une flotte active au port pour la défendre, " +
		"et dépense tes ressources avant qu'on vienne les piller !"
	if player.BeginnerProtectionForfeited {
		body = "Tu as attaqué un autre joueur : ta protection débutant est levée. " + body
	}
	_ = mail.System(db, player.ID, "protection_end", "Ta protection de débutant est terminée", body)
}

// GetMailUnread : GET /mail/unread
func GetMailUnread(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	db := repository.GetDB()
	checkProtectionEnd(db, player, time.Now())
	return c.JSON(http.StatusOK, mailUnread(db, player.ID))
}

// GetMail : GET /mail?category=combat|prive|annonce (vide = tout)
func GetMail(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	db := repository.GetDB()
	q := db.Omit("report").Where("player_id = ?", player.ID)
	if cat := c.QueryParam("category"); cat != "" {
		if !mail.ValidCategory(cat) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "Onglet inconnu"})
		}
		q = q.Where("category = ?", cat)
	}
	limit := MailListLimit
	if v, err := strconv.Atoi(c.QueryParam("limit")); err == nil && v > 0 && v < limit {
		limit = v
	}
	msgs := []domain.Mail{}
	if err := q.Order("created_at desc").Limit(limit).Find(&msgs).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Impossible de charger les messages"})
	}
	return c.JSON(http.StatusOK, MailListResponse{Messages: msgs, Unread: mailUnread(db, player.ID)})
}

// GetMailMessage : GET /mail/:id (marque le message comme lu)
func GetMailMessage(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Message inconnu"})
	}
	db := repository.GetDB()
	var m domain.Mail
	if err := db.Where("id = ? AND player_id = ?", id, player.ID).First(&m).Error; err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Ce message n'existe plus"})
	}
	if !m.Read {
		db.Model(&domain.Mail{}).Where("id = ?", m.ID).Update("read", true)
		m.Read = true
	}
	resp := MailDetailResponse{Message: m}
	if len(m.Report) > 0 {
		resp.Report = json.RawMessage(m.Report)
	}
	return c.JSON(http.StatusOK, resp)
}

// MarkMailRead : POST /mail/read-all {category} (vide = tous les onglets)
func MarkMailRead(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	var req struct {
		Category string `json:"category"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	db := repository.GetDB()
	q := db.Model(&domain.Mail{}).Where("player_id = ? AND read = ?", player.ID, false)
	if req.Category != "" {
		if !mail.ValidCategory(req.Category) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "Onglet inconnu"})
		}
		q = q.Where("category = ?", req.Category)
	}
	q.Update("read", true)
	return c.JSON(http.StatusOK, mailUnread(db, player.ID))
}

// DeleteMail : POST /mail/delete {ids}
func DeleteMail(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := c.Bind(&req); err != nil || len(req.IDs) == 0 || len(req.IDs) > MailListLimit {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	ids := make([]uuid.UUID, 0, len(req.IDs))
	for _, s := range req.IDs {
		if id, err := uuid.Parse(s); err == nil {
			ids = append(ids, id)
		}
	}
	db := repository.GetDB()
	// player_id dans le filtre : on ne peut supprimer que ses propres messages.
	db.Where("player_id = ? AND id IN ?", player.ID, ids).Delete(&domain.Mail{})
	return c.JSON(http.StatusOK, mailUnread(db, player.ID))
}

// cleanMailText : espaces retirés autour, longueur vérifiée (en caractères).
func cleanMailText(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, utf8.RuneCountInString(s) <= max
}

// findPlayerByName : joueur par pseudo, sans tenir compte des majuscules.
func findPlayerByName(db *gorm.DB, name string) (*domain.Player, error) {
	var p domain.Player
	if err := db.Select("id", "username").Where("LOWER(username) = LOWER(?)", name).First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// SendMailRequest : POST /mail/send et /admin/mail/announce.
type SendMailRequest struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// SendMail : POST /mail/send — message privé. L'expéditeur garde une copie
// (Kind "sent", déjà lue) pour suivre la conversation.
func SendMail(c echo.Context) error {
	player := auth.GetAuthenticatedPlayer(c)
	if player == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "Connexion requise, reconnecte-toi"})
	}
	var req SendMailRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	to := strings.TrimSpace(req.To)
	if to == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Indique le pseudo du destinataire"})
	}
	subject, okS := cleanMailText(req.Subject, mail.MaxSubjectRunes)
	body, okB := cleanMailText(req.Body, mail.MaxBodyRunes)
	if body == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Le message est vide"})
	}
	if !okS || !okB {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("Message trop long (%d caractères maximum)", mail.MaxBodyRunes)})
	}
	if containsBannedWord(subject) || containsBannedWord(body) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Message refusé"})
	}
	db := repository.GetDB()
	dest, err := findPlayerByName(db, to)
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "Aucun joueur ne s'appelle « " + to + " »"})
	}
	if dest.ID == player.ID {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Tu ne peux pas t'écrire à toi-même"})
	}

	now := time.Now().UTC()
	mailRateLimiter.Lock()
	if last, ok := mailRateLimiter.last[player.ID]; ok && now.Sub(last) < mailRateWindow {
		wait := mailRateWindow - now.Sub(last)
		mailRateLimiter.Unlock()
		return c.JSON(http.StatusTooManyRequests, map[string]string{"error": fmt.Sprintf("Doucement, moussaillon : attends %ds", int(wait.Seconds())+1)})
	}
	mailRateLimiter.last[player.ID] = now
	mailRateLimiter.Unlock()

	if subject == "" {
		subject = "Message de " + player.Username
	}
	fromID, toID := player.ID, dest.ID
	if err := mail.Send(db, &domain.Mail{
		PlayerID: dest.ID, Category: mail.CatPrive, Kind: "received",
		FromID: &fromID, FromName: player.Username, Subject: subject, Body: body, CreatedAt: now,
	}); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Impossible d'envoyer le message"})
	}
	_ = mail.Send(db, &domain.Mail{
		PlayerID: player.ID, Category: mail.CatPrive, Kind: "sent",
		FromID: &toID, FromName: dest.Username, Subject: subject, Body: body, Read: true, CreatedAt: now,
	})
	return c.JSON(http.StatusOK, map[string]string{"status": "ok", "to": dest.Username})
}

// AdminAnnounce : POST /admin/mail/announce — annonce dans l'onglet Annonces
// d'un joueur (To) ou de tout le monde (To vide).
func AdminAnnounce(c echo.Context) error {
	admin := auth.GetAuthenticatedPlayer(c)
	if err := checkDevAdmin(admin); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Réservé aux admins"})
	}
	var req SendMailRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	subject, okS := cleanMailText(req.Subject, mail.MaxSubjectRunes)
	body, okB := cleanMailText(req.Body, 2000)
	if subject == "" || body == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Il faut un titre et un message"})
	}
	if !okS || !okB {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Titre ou message trop long"})
	}
	db := repository.GetDB()
	var targets []domain.Player
	if to := strings.TrimSpace(req.To); to != "" {
		p, err := findPlayerByName(db, to)
		if err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"error": "Aucun joueur ne s'appelle « " + to + " »"})
		}
		targets = []domain.Player{*p}
	} else if err := db.Select("id", "username").Find(&targets).Error; err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Impossible de lister les joueurs"})
	}
	fromID := admin.ID
	now := time.Now().UTC()
	sent := 0
	for _, t := range targets {
		if err := mail.Send(db, &domain.Mail{
			PlayerID: t.ID, Category: mail.CatAnnonce, Kind: "admin",
			FromID: &fromID, FromName: admin.Username, Subject: subject, Body: body, CreatedAt: now,
		}); err == nil {
			sent++
		}
	}
	return c.JSON(http.StatusOK, map[string]int{"sent": sent})
}
