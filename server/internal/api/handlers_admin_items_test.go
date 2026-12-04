package api

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func TestAdminGiveItems(t *testing.T) {
	admin, adminIsland := setupShopDB(t)
	other := &domain.Player{ID: uuid.New(), Username: "Matelot"}
	repository.DB.Create(other)
	otherIsland := &domain.Island{ID: uuid.New(), PlayerID: other.ID, SeaID: uuid.New()}
	repository.DB.Create(otherIsland)

	// Refusé pour un joueur normal.
	if code, _ := questCall(t, AdminGiveItems, admin, `{"item_id":"boost_prod_24h","qty":1}`); code != 403 {
		t.Fatalf("non admin : code %d, attendu 403", code)
	}
	if code, _ := questCall(t, AdminItems, admin, ``); code != 403 {
		t.Fatalf("catalogue non admin : code %d, attendu 403", code)
	}
	admin.IsAdmin = true
	repository.DB.Model(&domain.Player{}).Where("id = ?", admin.ID).Update("is_admin", true)

	// Catalogue : tickets + tous les objets.
	code, out := questCall(t, AdminItems, admin, ``)
	if code != 200 {
		t.Fatalf("catalogue : %d %v", code, out)
	}
	if items, _ := out["items"].([]interface{}); len(items) < 10 {
		t.Errorf("catalogue trop court : %v", out["items"])
	}

	// À soi-même (pseudo vide) : pas de message.
	if code, out := questCall(t, AdminGiveItems, admin, `{"item_id":"boost_prod_24h","qty":3}`); code != 200 {
		t.Fatalf("don à soi : %d %v", code, out)
	}
	if itemQty(t, admin, "boost_prod_24h") != 3 {
		t.Errorf("boosts admin : %d, attendu 3", itemQty(t, admin, "boost_prod_24h"))
	}
	questCall(t, AdminGiveItems, admin, `{"item_id":"tickets","qty":7}`)
	if ticketsOf(t, adminIsland.ID) != 7 {
		t.Errorf("tickets admin : %v, attendu 7", ticketsOf(t, adminIsland.ID))
	}

	// À un autre joueur (casse ignorée) : objet + message dans les Annonces.
	if code, out := questCall(t, AdminGiveItems, admin, `{"username":"matelot","item_id":"ticket_legendary","qty":2}`); code != 200 {
		t.Fatalf("don à Matelot : %d %v", code, out)
	}
	if itemQty(t, other, "ticket_legendary") != 2 {
		t.Errorf("tickets légendaires de Matelot : %d", itemQty(t, other, "ticket_legendary"))
	}
	var mails []domain.Mail
	repository.DB.Where("player_id = ?", other.ID).Find(&mails)
	if len(mails) != 1 || mails[0].Category != "annonce" {
		t.Errorf("message : %+v", mails)
	}
	repository.DB.Where("player_id = ?", admin.ID).Find(&mails)
	if len(mails) != 0 {
		t.Errorf("l'admin ne doit pas recevoir de message pour un don à lui-même")
	}

	// Refus : objet inconnu, quantité hors limites, joueur inconnu.
	for _, body := range []string{
		`{"item_id":"nope","qty":1}`,
		`{"item_id":"boost_prod_24h","qty":0}`,
		`{"item_id":"boost_prod_24h","qty":1000}`,
		`{"username":"Personne","item_id":"boost_prod_24h","qty":1}`,
	} {
		if code, _ := questCall(t, AdminGiveItems, admin, body); code == 200 {
			t.Errorf("%s : accepté, attendu un refus", body)
		}
	}
}
