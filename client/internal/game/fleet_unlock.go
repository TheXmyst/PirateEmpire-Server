package game

// Déblocage des flottes : même règle que le serveur (isFleetUnlocked).
// La Flotte 1 est toujours ouverte, la Flotte 2 demande la techno
// « Amirauté » (nav_fleet_1) et la Flotte 3 « Grande Armada » (nav_fleet_2).

// fleetUnlockTech renvoie la techno qui débloque la flotte n (1 à 3),
// ou des chaînes vides si la flotte est toujours ouverte.
func fleetUnlockTech(n int) (id, name string) {
	switch n {
	case 2:
		return "nav_fleet_1", "Amirauté"
	case 3:
		return "nav_fleet_2", "Grande Armada"
	}
	return "", ""
}

// fleetUnlocked indique si la flotte n (1 à 3) est utilisable.
func (g *Game) fleetUnlocked(n int) bool {
	id, _ := fleetUnlockTech(n)
	return id == "" || g.techUnlocked(id)
}

// fleetLockHint explique au joueur comment débloquer la flotte n.
func fleetLockHint(n int) string {
	_, name := fleetUnlockTech(n)
	if name == "" {
		return ""
	}
	return "Recherche « " + name + " » à l'Académie"
}

// maxShipsPerFleet : 3 navires, +1 par techno « extra_ships » (Amirauté, Grande Armada).
func (g *Game) maxShipsPerFleet() int {
	n := 3
	if g.techUnlocked("nav_fleet_1") {
		n++
	}
	if g.techUnlocked("nav_fleet_2") {
		n++
	}
	return n
}
