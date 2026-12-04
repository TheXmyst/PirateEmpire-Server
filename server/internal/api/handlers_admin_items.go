package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/mail"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// =====================================================================
// Admin : donner des objets du Sac (menu F1, « Donner des objets »).
// Toujours actif (pas besoin de DEV_ROUTES_ENABLED), réservé aux admins.
//   - GET  /admin/items : le catalogue (items.json) + les tickets ;
//   - POST /admin/give-items {username, item_id, qty} : username vide = soi.
// Un joueur qui reçoit un objet d'un admin (autre que lui) a un message
// dans ses Annonces.
// =====================================================================

// AdminGiveMaxQty : quantité maximale par don (évite une faute de frappe géante).
const AdminGiveMaxQty = 999

// adminTicketsID : « objet » spécial pour les tickets de recrutement.
const adminTicketsID = "tickets"

// AdminItemEntry : une ligne du catalogue admin.
type AdminItemEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// AdminGiveRequest : POST /admin/give-items.
type AdminGiveRequest struct {
	Username string `json:"username"`
	ItemID   string `json:"item_id"`
	Qty      int    `json:"qty"`
}

// AdminItems : le catalogue des objets que l'admin peut donner.
func AdminItems(c echo.Context) error {
	if err := checkDevAdmin(auth.GetAuthenticatedPlayer(c)); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Accès refusé: admin uniquement"})
	}
	out := []AdminItemEntry{{ID: adminTicketsID, Name: "Ticket de recrutement", Category: "tickets"}}
	for _, d := range economy.ItemDefs() {
		out = append(out, AdminItemEntry{ID: d.ID, Name: d.Name, Category: d.Category})
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"items": out, "max_qty": AdminGiveMaxQty})
}

// AdminGiveItems : donne qty exemplaires d'un objet à un joueur (ou à soi).
func AdminGiveItems(c echo.Context) error {
	admin := auth.GetAuthenticatedPlayer(c)
	if err := checkDevAdmin(admin); err != nil {
		return c.JSON(http.StatusForbidden, map[string]string{"error": "Accès refusé: admin uniquement"})
	}
	req := new(AdminGiveRequest)
	if err := c.Bind(req); err != nil || req.ItemID == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Requête invalide"})
	}
	if req.Qty < 1 || req.Qty > AdminGiveMaxQty {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("Quantité entre 1 et %d", AdminGiveMaxQty)})
	}
	grant := economy.Grant{Item: req.ItemID, Qty: float64(req.Qty)}
	name := "Ticket de recrutement"
	if req.ItemID == adminTicketsID {
		grant = economy.Grant{Resource: "tickets", Qty: float64(req.Qty)}
	} else {
		def, ok := economy.GetItemDef(req.ItemID)
		if !ok {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "Cet objet n'existe pas"})
		}
		name = def.Name
	}

	db := repository.GetDB()
	target := *admin
	if to := strings.TrimSpace(req.Username); to != "" {
		var found domain.Player // nouvelle variable : First filtrerait aussi sur l'id de l'admin
		if err := db.Where("LOWER(username) = LOWER(?)", to).First(&found).Error; err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"error": "Aucun joueur ne s'appelle « " + to + " »"})
		}
		target = found
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		return deliverGrants(tx, target.ID, []economy.Grant{grant})
	})
	if err != nil {
		fmt.Printf("[ADMIN] give %s x%d -> %s failed: %v\n", req.ItemID, req.Qty, target.Username, err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Erreur du serveur, réessaie"})
	}
	what := fmt.Sprintf("%d x %s", req.Qty, name)
	if target.ID != admin.ID {
		// Le message part après la livraison : un échec ici ne reprend pas le cadeau.
		fromID := admin.ID
		if err := mail.Send(db, &domain.Mail{
			PlayerID: target.ID, Category: mail.CatAnnonce, Kind: "gift",
			FromID: &fromID, FromName: admin.Username, Subject: "Un cadeau de l'équipe !",
			Body:      "Cadeau de l'équipe : " + what + ".\n\nC'est déjà dans ton Sac. Bonne chasse !",
			CreatedAt: time.Now().UTC(),
		}); err != nil {
			fmt.Printf("[ADMIN] give mail to %s failed: %v\n", target.Username, err)
		}
	}
	fmt.Printf("[ADMIN] %s donne %s à %s\n", admin.Username, what, target.Username)
	return c.JSON(http.StatusOK, map[string]string{"message": what + " donné(s) à " + target.Username})
}
