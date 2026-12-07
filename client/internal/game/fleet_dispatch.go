package game

// Envoi automatique des flottes (demande de Kevin, 07/12/2026) : plus de
// bouton « Activer ». Quand le joueur attaque une cible PvE ou le boss, le jeu
// prend la première flotte libre dans l'ordre 1, 2, 3 (au port, débloquée,
// avec des navires). Les flottes déjà en mer continuent leur route.
//
// En mer, les ordres (déplacement libre, Retour au port, passages de l'océan)
// vont à la flotte choisie dans la barre « Flotte 1 / 2 / 3 » (ui.SeaFleetID).
// La dernière flotte envoyée y est choisie toute seule.

import (
	"fmt"
	"sort"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
)

// fleetNumber : 1, 2, 3... d'après le nom « Flotte N » (0 si inconnu).
func fleetNumber(f *domain.Fleet) int {
	n := 0
	fmt.Sscanf(f.Name, "Flotte %d", &n)
	return n
}

// orderedFleets : les flottes de l'île, dans l'ordre Flotte 1, 2, 3.
// Pointeurs vers g.player : à lire sous PlayerMutex si besoin.
func (g *Game) orderedFleets() []*domain.Fleet {
	if g.player == nil || len(g.player.Islands) == 0 {
		return nil
	}
	is := &g.player.Islands[0]
	out := make([]*domain.Fleet, 0, len(is.Fleets))
	for i := range is.Fleets {
		out = append(out, &is.Fleets[i])
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := fleetNumber(out[i]), fleetNumber(out[j])
		if a == 0 || b == 0 {
			return a != 0 && b == 0
		}
		return a < b
	})
	return out
}

// fleetUsable : la flotte est débloquée par les technos.
func (g *Game) fleetUsable(f *domain.Fleet) bool {
	n := fleetNumber(f)
	return n == 0 || g.fleetUnlocked(n)
}

// nextFreeFleet : première flotte au port, débloquée et prête au combat.
// Sinon, msg explique pourquoi aucune flotte ne peut partir.
func (g *Game) nextFreeFleet() (fleet *domain.Fleet, code, msg string) {
	code, msg = "FLEET_INVALID_NO_SHIPS", "Aucune flotte disponible : ajoute des navires à une flotte au Chantier naval."
	atSea := 0
	for _, f := range g.orderedFleets() {
		if !g.fleetUsable(f) {
			continue
		}
		if !shipDocked(f) {
			atSea++
			continue
		}
		if ok, c, m := g.validateFleetForCombat(f); !ok {
			if len(f.Ships) > 0 { // une flotte vide n'explique rien
				code, msg = c, f.Name+" : "+m
			}
			continue
		}
		return f, "", ""
	}
	if atSea > 0 && code == "FLEET_INVALID_NO_SHIPS" {
		code, msg = "ALL_FLEETS_AT_SEA", "Toutes tes flottes sont déjà en mer. Rappelle-en une ou attends son retour."
	}
	return nil, code, msg
}

// nextFreeFleetID : identifiant de la flotte qui partirait (pastille de risque).
func (g *Game) nextFreeFleetID() string {
	if f, _, _ := g.nextFreeFleet(); f != nil {
		return f.ID.String()
	}
	return ""
}

// commandFleet : la flotte qui reçoit les ordres en mer. Celle choisie dans
// la barre des flottes si elle est en mer ; à défaut la première flotte en
// mer ; à défaut nil (une flotte au port ne reçoit pas d'ordre de navigation).
func (g *Game) commandFleet() *domain.Fleet {
	fleets := g.orderedFleets()
	for _, f := range fleets {
		if f.ID.String() == g.ui.SeaFleetID && !shipDocked(f) && len(f.Ships) > 0 {
			return f
		}
	}
	for _, f := range fleets {
		if !shipDocked(f) && len(f.Ships) > 0 {
			return f
		}
	}
	return nil
}

// selectSeaFleet : la flotte qui recevra les prochains ordres en mer.
func (g *Game) selectSeaFleet(id string) {
	g.ui.SeaFleetID = id
}
