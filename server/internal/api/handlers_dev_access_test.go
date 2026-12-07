package api

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func TestDevAccessGrantRevoke(t *testing.T) {
	admin, _ := setupShopDB(t)
	mate := &domain.Player{ID: uuid.New(), Username: "Matelot"}
	repository.DB.Create(mate)

	// Un joueur normal ne peut ni lister ni donner l'accès.
	if code, _ := questCall(t, AdminSetDev, admin, `{"username":"Matelot","grant":true}`); code != 403 {
		t.Fatalf("non admin : code %d, attendu 403", code)
	}
	if code, _ := questCall(t, AdminListDevs, admin, ``); code != 403 {
		t.Fatalf("liste non admin : code %d, attendu 403", code)
	}
	admin.IsAdmin = true
	repository.DB.Model(&domain.Player{}).Where("id = ?", admin.ID).Update("is_admin", true)

	// Donner (casse ignorée) : flag en base + message dans les Annonces.
	if code, out := questCall(t, AdminSetDev, admin, `{"username":"matelot","grant":true}`); code != 200 {
		t.Fatalf("donner : %d %v", code, out)
	}
	var got domain.Player
	repository.DB.First(&got, "id = ?", mate.ID)
	if !got.IsDev || got.IsAdmin {
		t.Fatalf("après don : is_dev=%v is_admin=%v", got.IsDev, got.IsAdmin)
	}
	var mails []domain.Mail
	repository.DB.Where("player_id = ?", mate.ID).Find(&mails)
	if len(mails) != 1 || mails[0].Category != "annonce" {
		t.Errorf("message au joueur : %+v", mails)
	}

	// Liste.
	code, out := questCall(t, AdminListDevs, admin, ``)
	if code != 200 {
		t.Fatalf("liste : %d %v", code, out)
	}
	devs, _ := out["devs"].([]interface{})
	if len(devs) != 1 || devs[0].(map[string]interface{})["username"] != "Matelot" {
		t.Errorf("liste : %v", out["devs"])
	}

	// Refus : pseudo vide, joueur inconnu, admin.
	for _, body := range []string{`{"username":"","grant":true}`, `{"username":"Personne","grant":true}`,
		`{"username":"` + admin.Username + `","grant":true}`} {
		if code, _ := questCall(t, AdminSetDev, admin, body); code == 200 {
			t.Errorf("%s : accepté, attendu un refus", body)
		}
	}

	// Retirer.
	if code, out := questCall(t, AdminSetDev, admin, `{"username":"Matelot","grant":false}`); code != 200 {
		t.Fatalf("retirer : %d %v", code, out)
	}
	repository.DB.First(&got, "id = ?", mate.ID)
	if got.IsDev {
		t.Errorf("après retrait : toujours dev")
	}
}

// Un dev a les triches sur son propre compte, mais aucune commande admin.
func TestDevAccessScope(t *testing.T) {
	dev, _ := setupShopDB(t)
	dev.IsDev = true

	if checkDevAccess(dev) != nil {
		t.Fatalf("un dev doit passer checkDevAccess")
	}
	if checkDevAdmin(dev) == nil {
		t.Fatalf("un dev ne doit pas passer checkDevAdmin")
	}
	if checkDevAccess(&domain.Player{}) == nil {
		t.Fatalf("un joueur normal ne doit pas passer checkDevAccess")
	}
	if code, out := questCall(t, AdminGuildTicket, dev, ``); code != 200 {
		t.Errorf("ticket de guilde pour soi : %d %v", code, out)
	}
	for name, call := range map[string]func() int{
		"give-items": func() int {
			c, _ := questCall(t, AdminGiveItems, dev, `{"item_id":"boost_prod_24h","qty":1}`)
			return c
		},
		"items":         func() int { c, _ := questCall(t, AdminItems, dev, ``); return c },
		"announce":      func() int { c, _ := questCall(t, AdminAnnounce, dev, `{"subject":"a","body":"b"}`); return c },
		"boss":          func() int { c, _ := questCall(t, AdminBoss, dev, `{"action":"spawn"}`); return c },
		"tech-rollback": func() int { c, _ := questCall(t, AdminTechRollback, dev, `{}`); return c },
		"devs":          func() int { c, _ := questCall(t, AdminSetDev, dev, `{"username":"x","grant":true}`); return c },
	} {
		if code := call(); code != 403 {
			t.Errorf("%s : code %d pour un dev, attendu 403", name, code)
		}
	}
}
