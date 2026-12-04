package engine

import (
	"math"
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
)

// Un boost de production en cours donne +50 % sur le bâtiment boosté, et
// plus rien une fois terminé.
func TestProductionBoost(t *testing.T) {
	if err := economy.LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatal(err)
	}
	soon, past := time.Now().Add(time.Hour), time.Now().Add(-time.Minute)
	island := &domain.Island{
		Resources: map[domain.ResourceType]float64{},
		Buildings: []domain.Building{
			{Type: "Scierie", Level: 3, BoostUntil: &soon, BoostPercent: 50},
			{Type: "Carrière", Level: 3, BoostUntil: &past, BoostPercent: 50},
		},
	}
	calculateResources(island, time.Hour)
	base := island.ResourceGenerationBase[domain.Wood]
	if base <= 0 {
		t.Fatal("pas de production de base")
	}
	if got := island.ResourceGeneration[domain.Wood]; math.Abs(got-base*1.5) > 1e-6 {
		t.Errorf("Scierie boostée : %v/h, attendu %v", got, base*1.5)
	}
	if island.ResourceGenerationBonus[domain.Stone] != 0 {
		t.Errorf("boost terminé encore actif : %v", island.ResourceGenerationBonus[domain.Stone])
	}
}
