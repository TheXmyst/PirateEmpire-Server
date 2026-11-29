package engine

import (
	"testing"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
)

// Un Entrepôt en travaux garde sa capacité : le stock au-dessus de la
// capacité de base n'est pas détruit, et une Scierie en travaux produit.
func TestUpgradingBuildingsKeepWorking(t *testing.T) {
	if err := economy.LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatal(err)
	}
	stats, err := economy.GetBuildingStats("Entrepôt", 5)
	if err != nil {
		t.Fatal(err)
	}
	stock := stats.Storage[domain.Wood] - 10
	if stock <= economy.BaseStorageLimits[domain.Wood] {
		t.Fatalf("Entrepôt 5 (%v) pas au-dessus de la base", stats.Storage[domain.Wood])
	}
	later := time.Now().Add(time.Hour)
	island := &domain.Island{
		Resources: map[domain.ResourceType]float64{domain.Wood: stock, domain.Stone: 0},
		Buildings: []domain.Building{
			{Type: "Entrepôt", Level: 5, Constructing: true, FinishTime: later},
			{Type: "Carrière", Level: 3, Constructing: true, FinishTime: later},
			{Type: "Mine d'Or", Level: 0, Constructing: true, FinishTime: later},
		},
	}
	calculateResources(island, time.Minute)
	if island.Resources[domain.Wood] < stock {
		t.Errorf("bois %v après le tick, attendu au moins %v (stock détruit)", island.Resources[domain.Wood], stock)
	}
	if island.Resources[domain.Stone] <= 0 {
		t.Errorf("la Carrière en travaux ne produit plus")
	}
	if island.Resources[domain.Gold] > 0 {
		t.Errorf("une Mine d'Or pas encore construite produit")
	}
}
