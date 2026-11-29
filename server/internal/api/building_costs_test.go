package api

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
)

// Les coûts envoyés au client doivent être exactement ceux que le serveur
// débite (bug : le client affichait HdV 3 -> 4 à 2767 or au lieu du vrai prix).
func TestFillBuildingCosts(t *testing.T) {
	if err := economy.LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatalf("config: %v", err)
	}
	island := &dto.IslandDTO{Buildings: []dto.BuildingDTO{{Type: "Hôtel de Ville", Level: 3}}}
	fillBuildingCosts(island)

	stats, _ := economy.GetBuildingStats("Hôtel de Ville", 4)
	got := island.Buildings[0].NextLevelCost["gold"]
	if got != stats.Cost["gold"] || got != 350 {
		t.Fatalf("coût HdV 4 : got %v, want %v (350)", got, stats.Cost["gold"])
	}
	if tm := island.Buildings[0].NextLevelTime; tm != stats.BuildTime.Seconds() || tm != 180 {
		t.Fatalf("chrono HdV 4 : got %v s, want 180 s", tm)
	}
	if island.BuildQueues != 2 {
		t.Fatalf("HdV 3 : 2 files de construction attendues, got %d", island.BuildQueues)
	}
	e1, _ := economy.GetBuildingStats("Entrepôt", 1)
	if c := island.BuildCosts["Entrepôt"]; c["gold"] != e1.Cost["gold"] || c["gold"] <= 0 {
		t.Fatalf("coût Entrepôt niv. 1 : got %v, want %v or", c, e1.Cost["gold"])
	}
	if c := island.BuildCosts["Scierie"]; c["gold"] != 0 {
		t.Fatalf("la Scierie ne coûte pas d'or : got %v", c)
	}
}
