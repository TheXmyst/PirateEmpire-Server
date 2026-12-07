package api

import (
	"math/rand"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
)

func islandPearls(t *testing.T, island *domain.Island) int {
	t.Helper()
	var is domain.Island
	if err := repository.GetDB().First(&is, "id = ?", island.ID).Error; err != nil {
		t.Fatal(err)
	}
	return int(is.Resources[domain.CoralPearl])
}

func setPearls(t *testing.T, island *domain.Island, n float64) {
	t.Helper()
	var is domain.Island
	db := repository.GetDB()
	db.First(&is, "id = ?", island.ID)
	is.Resources[domain.CoralPearl] = n
	if err := saveIslandResources(db, &is); err != nil {
		t.Fatal(err)
	}
}

func TestForgeFuseFlow(t *testing.T) {
	p, island := setupQuestDB(t)
	if err := economy.LoadForgeConfig("../../configs/forge.json"); err != nil {
		t.Fatal(err)
	}
	old := forgeRand
	defer func() { forgeRand = old }()
	roll := 0.0 // valeur du tirage de réussite
	forgeRand = func() *rand.Rand { return rand.New(fixedSource{&roll}) }
	db := repository.GetDB()
	body := `{"item_id":"eq_common_weapon"}`

	// Pas de Forge : refusé.
	giveItems(t, p, map[string]int{"eq_common_weapon": 3})
	setPearls(t, island, 100)
	if code, _ := questCall(t, FuseEquipment, p, body); code != 400 {
		t.Fatalf("sans Forge : %d", code)
	}
	// Forge en chantier (niveau 0) : refusé aussi.
	forge := domain.Building{ID: uuid.New(), IslandID: island.ID, Type: "Forge", Level: 0, Constructing: true}
	db.Create(&forge)
	if code, _ := questCall(t, FuseEquipment, p, body); code != 400 {
		t.Fatalf("Forge en chantier : %d", code)
	}
	db.Model(&forge).Updates(map[string]interface{}{"level": 1, "constructing": false})

	// Réussite : 2 sabres et 10 perles en moins, une arme verte en plus.
	code, out := questCall(t, FuseEquipment, p, body)
	if code != 200 || out["success"] != true {
		t.Fatalf("fusion : %d %v", code, out)
	}
	res := out["result"].(map[string]interface{})
	if res["rarity"] != "uncommon" || res["slot"] != "weapon" {
		t.Fatalf("pièce obtenue : %v", res)
	}
	if n := itemQty(t, p, "eq_common_weapon"); n != 1 {
		t.Fatalf("sabres restants : %d", n)
	}
	if n := itemQty(t, p, res["id"].(string)); n != 1 {
		t.Fatalf("pièce obtenue absente du Sac")
	}
	if n := islandPearls(t, island); n != 90 {
		t.Fatalf("perles : %d, attendu 90", n)
	}
	// Un seul exemplaire : refusé.
	if code, _ := questCall(t, FuseEquipment, p, body); code != 400 {
		t.Fatalf("un seul sabre : %d", code)
	}

	// Échec (2 rares, 75 %) : seules les perles partent.
	giveItems(t, p, map[string]int{"eq_rare_arms_1": 2})
	roll = 0.99
	code, out = questCall(t, FuseEquipment, p, `{"item_id":"eq_rare_arms_1"}`)
	if code != 200 || out["success"] != false {
		t.Fatalf("échec attendu : %d %v", code, out)
	}
	if n := itemQty(t, p, "eq_rare_arms_1"); n != 2 {
		t.Fatalf("pièces après échec : %d, attendu 2", n)
	}
	if n := islandPearls(t, island); n != 0 {
		t.Fatalf("perles après échec : %d, attendu 0", n)
	}
	// Plus assez de perles : refusé, rien ne bouge.
	if code, _ := questCall(t, FuseEquipment, p, `{"item_id":"eq_rare_arms_1"}`); code != 400 {
		t.Fatalf("sans perles : %d", code)
	}
	// Une légendaire ne se fusionne pas.
	giveItems(t, p, map[string]int{"eq_legendary_weapon_1": 2})
	setPearls(t, island, 1000)
	if code, _ := questCall(t, FuseEquipment, p, `{"item_id":"eq_legendary_weapon_1"}`); code != 400 {
		t.Fatalf("légendaire : %d", code)
	}
}

// fixedSource : source d'aléa dont Float64 renvoie *v (et Intn 0).
type fixedSource struct{ v *float64 }

func (f fixedSource) Int63() int64 { return int64(*f.v * (1 << 63)) }
func (f fixedSource) Seed(int64)   {}
