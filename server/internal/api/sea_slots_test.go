package api

import (
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func tooClose(a, b domain.Island) bool {
	dx, dy := a.X-b.X, a.Y-b.Y
	return dx*dx+dy*dy < SeaMinIslandDistance*SeaMinIslandDistance
}

func TestSeaSlotsLayout(t *testing.T) {
	slots := seaSlots()
	if len(slots) < SeaCapacity {
		t.Fatalf("seulement %d emplacements pour %d joueurs", len(slots), SeaCapacity)
	}
	for i, a := range slots {
		if a.X < -SeaHalfSize || a.X > SeaHalfSize || a.Y < -SeaHalfSize || a.Y > SeaHalfSize {
			t.Fatalf("emplacement hors de la mer : %+v", a)
		}
		for _, b := range slots[:i] {
			if tooClose(domain.Island{X: a.X, Y: a.Y}, domain.Island{X: b.X, Y: b.Y}) {
				t.Fatalf("emplacements trop proches : %+v %+v", a, b)
			}
		}
	}
}

// Remplir une mer jusqu'à 50 : jamais de chevauchement, et la 51e est refusée.
func TestPickSeaSlotFillsWithoutOverlap(t *testing.T) {
	for run := 0; run < 200; run++ {
		rng := rand.New(rand.NewSource(int64(run)))
		var islands []domain.Island
		for i := 0; i < SeaCapacity; i++ {
			x, y, ok := pickSeaSlot(islands, rng)
			if !ok {
				t.Fatalf("run %d : pas de place pour le joueur %d", run, i+1)
			}
			islands = append(islands, domain.Island{X: x, Y: y})
		}
		if _, _, ok := pickSeaSlot(islands, rng); ok {
			t.Fatal("une 51e île a été acceptée")
		}
		for i := range islands {
			for j := 0; j < i; j++ {
				if tooClose(islands[i], islands[j]) {
					t.Fatalf("run %d : îles %d et %d se chevauchent", run, i, j)
				}
			}
		}
	}
}

// Les îles placées avec l'ancien tirage ne bougent pas : on évite juste les
// emplacements trop proches d'elles.
func TestPickSeaSlotRespectsOldIslands(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	var islands []domain.Island
	for i := 0; i < 30; i++ { // ancien placement, au hasard
		islands = append(islands, domain.Island{X: rng.Intn(1600) - 800, Y: rng.Intn(1600) - 800})
	}
	old := len(islands)
	for {
		x, y, ok := pickSeaSlot(islands, rng)
		if !ok {
			break
		}
		n := domain.Island{X: x, Y: y}
		for _, o := range islands {
			if tooClose(n, o) {
				t.Fatalf("nouvelle île %+v trop proche de %+v", n, o)
			}
		}
		islands = append(islands, n)
	}
	if len(islands) == old {
		t.Fatal("aucune place trouvée à côté des anciennes îles")
	}
}

// 120 inscriptions en même temps : chaque mer a au plus 50 îles, sans
// chevauchement, et aucun pseudo en double.
func TestRegisterConcurrentSeas(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "t.db")+"?_busy_timeout=10000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1) // comme en prod (repository/db.go)
	if err := db.AutoMigrate(&domain.Player{}, &domain.Sea{}, &domain.Island{}, &domain.Building{}, &domain.Ship{},
		&domain.Fleet{}, &domain.Captain{}, &domain.PlayerItem{}, &domain.Mail{}); err != nil {
		t.Fatal(err)
	}
	old := repository.DB
	repository.DB = db
	t.Cleanup(func() { repository.DB = old })

	const n = 120
	var wg sync.WaitGroup
	codes := make([]int, n+1)
	for i := 0; i <= n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := fmt.Sprintf("pirate%d", i)
			if i == n {
				name = "pirate0" // doublon volontaire
			}
			body := fmt.Sprintf(`{"username":%q,"password":"secret123"}`, name)
			req := httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			rec := httptest.NewRecorder()
			if err := Register(echo.New().NewContext(req, rec)); err != nil {
				t.Error(err)
			}
			codes[i] = rec.Code
		}(i)
	}
	wg.Wait()

	var players int64
	db.Model(&domain.Player{}).Count(&players)
	if players != n {
		t.Fatalf("%d joueurs créés, attendu %d (codes : %v)", players, n, codes)
	}

	var islands []domain.Island
	db.Find(&islands)
	bySea := map[uuid.UUID][]domain.Island{}
	for _, isl := range islands {
		bySea[isl.SeaID] = append(bySea[isl.SeaID], isl)
	}
	if len(bySea) != 3 {
		t.Errorf("%d mers pour %d joueurs, attendu 3", len(bySea), n)
	}
	for sea, list := range bySea {
		if len(list) > SeaCapacity {
			t.Errorf("mer %s : %d îles", sea, len(list))
		}
		for i := range list {
			for j := 0; j < i; j++ {
				if tooClose(list[i], list[j]) {
					t.Errorf("mer %s : îles qui se chevauchent", sea)
				}
			}
		}
	}
}
