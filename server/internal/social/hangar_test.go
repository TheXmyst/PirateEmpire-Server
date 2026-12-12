package social

import (
	"fmt"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// hangarSetup : kevin (chef) et barbe dans la même guilde, une île chacun.
func hangarSetup(t *testing.T) (*gorm.DB, uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	db, ids := setup(t, "kevin", "barbe")
	if err := db.AutoMigrate(&domain.Island{}, &domain.Ship{}, &domain.Captain{}); err != nil {
		t.Fatal(err)
	}
	g, err := CreateGuild(db, ids[0], "Les Loups", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Join(db, ids[1], g.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		db.Create(&domain.Island{ID: uuid.New(), PlayerID: id, Resources: map[domain.ResourceType]float64{}})
	}
	return db, ids[0], ids[1], g.ID
}

func addShip(t *testing.T, db *gorm.DB, owner uuid.UUID, name string) domain.Ship {
	t.Helper()
	var isl domain.Island
	db.First(&isl, "player_id = ?", owner)
	s := domain.Ship{ID: uuid.New(), PlayerID: owner, IslandID: isl.ID, Name: name, Type: "sloop", State: "Ready"}
	if err := db.Create(&s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func shipState(db *gorm.DB, id uuid.UUID) domain.Ship {
	var s domain.Ship
	db.First(&s, "id = ?", id)
	return s
}

func TestHangarDepositWithdraw(t *testing.T) {
	db, k, b, gid := hangarSetup(t)
	s := addShip(t, db, k, "La Mouette")
	c := domain.Captain{ID: uuid.New(), PlayerID: k, Name: "Anne", Rarity: "rare", Level: 1, AssignedShipID: &s.ID}
	db.Create(&c)
	db.Model(&domain.Ship{}).Where("id = ?", s.ID).Updates(map[string]interface{}{"captain_id": c.ID, "militia_warriors": 4})

	if _, err := HangarDeposit(db, k, s.ID); err != nil {
		t.Fatal(err)
	}
	got := shipState(db, s.ID)
	if got.State != domain.ShipStateGuildHangar || got.HangarGuildID == nil || *got.HangarGuildID != gid || got.CaptainID != nil || got.MilitiaWarriors != 0 {
		t.Fatalf("navire après dépôt : %+v", got)
	}
	var c2 domain.Captain
	db.First(&c2, "id = ?", c.ID)
	if c2.AssignedShipID != nil {
		t.Error("capitaine toujours assigné")
	}
	var isl domain.Island
	db.First(&isl, "player_id = ?", k)
	if isl.Crew[domain.Warrior] != 4 {
		t.Errorf("matelots pas rendus : %v", isl.Crew)
	}
	// Barbe voit le navire, mais ne peut pas le reprendre.
	v, err := Hangar(db, b)
	if err != nil || len(v.Ships) != 1 || v.Ships[0].OwnerName != "kevin" || v.Ships[0].Mine || v.Capacity != 2*HangarPerMember {
		t.Fatalf("hangar vu par barbe : %+v %v", v, err)
	}
	if st := status(t, func() error { _, err := HangarWithdraw(db, b, s.ID); return err }()); st != 403 {
		t.Errorf("barbe reprend le navire de kevin : %d", st)
	}
	if st := status(t, func() error { _, err := HangarDeposit(db, k, s.ID); return err }()); st != 409 {
		t.Errorf("double dépôt : %d", st)
	}
	if _, err := HangarWithdraw(db, k, s.ID); err != nil {
		t.Fatal(err)
	}
	if got := shipState(db, s.ID); got.State != "Ready" || got.HangarGuildID != nil {
		t.Errorf("navire après retrait : %+v", got)
	}
}

func TestHangarLimits(t *testing.T) {
	db, k, _, _ := hangarSetup(t)
	for i := 0; i < HangarPerMember; i++ {
		s := addShip(t, db, k, fmt.Sprint("s", i))
		if _, err := HangarDeposit(db, k, s.ID); err != nil {
			t.Fatal(err)
		}
	}
	extra := addShip(t, db, k, "de trop")
	if st := status(t, func() error { _, err := HangarDeposit(db, k, extra.ID); return err }()); st != 409 {
		t.Errorf("6e navire accepté : %d", st)
	}
	// Navire en flotte ou en construction : refusé.
	fid := uuid.New()
	db.Model(&domain.Ship{}).Where("id = ?", extra.ID).Update("fleet_id", fid)
	if st := status(t, func() error { _, err := HangarDeposit(db, k, extra.ID); return err }()); st != 409 {
		t.Errorf("navire en flotte : %d", st)
	}
	// Sans guilde : refusé.
	db2, ids := setup(t, "solo")
	db2.AutoMigrate(&domain.Island{}, &domain.Ship{}, &domain.Captain{})
	if st := status(t, func() error { _, err := HangarDeposit(db2, ids[0], uuid.New()); return err }()); st == 200 {
		t.Error("dépôt sans guilde accepté")
	}
}

func TestHangarShipsReturnOnLeave(t *testing.T) {
	db, k, b, _ := hangarSetup(t)
	sb := addShip(t, db, b, "Barbe noire")
	sk := addShip(t, db, k, "La Mouette")
	HangarDeposit(db, b, sb.ID)
	HangarDeposit(db, k, sk.ID)

	// Barbe quitte la guilde : son navire rentre, pas celui de kevin.
	if _, err := Leave(db, b); err != nil {
		t.Fatal(err)
	}
	if got := shipState(db, sb.ID); got.State != "Ready" || got.HangarGuildID != nil {
		t.Errorf("navire de barbe pas rentré : %+v", got)
	}
	if got := shipState(db, sk.ID); got.State != domain.ShipStateGuildHangar {
		t.Errorf("navire de kevin sorti à tort : %+v", got)
	}
	// Kevin part à son tour : guilde dissoute, son navire rentre.
	if _, err := Leave(db, k); err != nil {
		t.Fatal(err)
	}
	if got := shipState(db, sk.ID); got.State != "Ready" || got.HangarGuildID != nil {
		t.Errorf("navire de kevin pas rentré à la dissolution : %+v", got)
	}
}
