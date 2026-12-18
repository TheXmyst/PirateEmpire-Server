package client

import "testing"

// La liste des capitaines va de la rareté la plus haute (LR) à la plus basse
// (commun), y compris les raretés obtenues par montée.
func TestSortCaptainsByRarity(t *testing.T) {
	captains := []Captain{
		{Name: "a", Rarity: "common"},
		{Name: "b", Rarity: "epic"},
		{Name: "c", Rarity: "lr"},
		{Name: "d", Rarity: "uncommon"},
		{Name: "e", Rarity: "legendary"},
		{Name: "f", Rarity: "rare"},
		{Name: "g", Rarity: "ultra"},
	}
	sortCaptainsByRarity(captains)
	want := []string{"lr", "ultra", "legendary", "epic", "rare", "uncommon", "common"}
	for i, c := range captains {
		if c.Rarity != want[i] {
			t.Fatalf("place %d : %s, attendu %s", i+1, c.Rarity, want[i])
		}
	}

	// Un capitaine qui monte de rareté remonte dans la liste.
	captains[6].Rarity = "legendary"
	sortCaptainsByRarity(captains)
	if captains[2].Name != "a" || captains[2].Rarity != "legendary" {
		t.Fatalf("le capitaine monté en légendaire n'a pas remonté : %+v", captains)
	}
}
