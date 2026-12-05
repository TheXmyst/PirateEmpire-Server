// Package ocean décrit l'océan primordial : la grande carte partagée qui relie
// toutes les mers.
//
// Chaque mer (50 joueurs) a sa propre carte, avec un passage au nord
// (SeaGateX, SeaGateY). Une flotte qui le franchit arrive dans l'océan, devant
// la porte de sa mer. Les portes des mers sont posées en spirale autour du
// centre de l'océan : la 1re mer près du centre, les suivantes de plus en plus
// loin. Ajouter une mer ne déplace jamais les portes déjà posées.
package ocean

import (
	"math"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	// Passage d'une mer, en coordonnées de la mer (les îles sont entre -800
	// et +800).
	SeaGateX = 0
	SeaGateY = -1000

	// GateSpacing règle l'écart entre deux portes dans l'océan (~1 200).
	GateSpacing = 700.0

	// ExitOffset : distance à laquelle une flotte réapparaît devant le
	// passage qu'elle vient de franchir (pour ne pas repartir aussitôt).
	ExitOffset = 80.0
)

// goldenAngle : angle d'or, qui répartit les portes régulièrement.
var goldenAngle = math.Pi * (3 - math.Sqrt(5))

// Gate : porte d'une mer dans l'océan.
type Gate struct {
	SeaID   uuid.UUID `json:"sea_id"`
	SeaName string    `json:"sea_name"`
	X       float64   `json:"x"`
	Y       float64   `json:"y"`
}

var (
	mu    sync.RWMutex
	gates = map[uuid.UUID]Gate{}
	order []uuid.UUID
)

// GatePosition : position de la porte n° index (0 = 1re mer) dans l'océan.
func GatePosition(index int) (float64, float64) {
	r := GateSpacing * math.Sqrt(float64(index)+1)
	a := float64(index) * goldenAngle
	return math.Round(r * math.Cos(a)), math.Round(r * math.Sin(a))
}

// Load lit les mers (dans l'ordre de création) et calcule leurs portes. À
// appeler au démarrage et après la création d'une mer.
func Load(db *gorm.DB) error {
	var seas []domain.Sea
	if err := db.Order("created_at asc, id asc").Find(&seas).Error; err != nil {
		return err
	}
	m := make(map[uuid.UUID]Gate, len(seas))
	ids := make([]uuid.UUID, 0, len(seas))
	for i, s := range seas {
		x, y := GatePosition(i)
		m[s.ID] = Gate{SeaID: s.ID, SeaName: s.Name, X: x, Y: y}
		ids = append(ids, s.ID)
	}
	mu.Lock()
	gates, order = m, ids
	mu.Unlock()
	return nil
}

// SetForTests remplace la liste des mers (tests seulement).
func SetForTests(seaIDs ...uuid.UUID) {
	m := make(map[uuid.UUID]Gate, len(seaIDs))
	for i, id := range seaIDs {
		x, y := GatePosition(i)
		m[id] = Gate{SeaID: id, X: x, Y: y}
	}
	mu.Lock()
	gates, order = m, append([]uuid.UUID(nil), seaIDs...)
	mu.Unlock()
}

// GateOf : porte de la mer dans l'océan. ok=false si la mer est inconnue.
func GateOf(seaID uuid.UUID) (Gate, bool) {
	mu.RLock()
	defer mu.RUnlock()
	g, ok := gates[seaID]
	return g, ok
}

// Gates : toutes les portes, dans l'ordre de création des mers.
func Gates() []Gate {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Gate, 0, len(order))
	for _, id := range order {
		out = append(out, gates[id])
	}
	return out
}

// ExitIntoOcean : où réapparaît une flotte qui entre dans l'océan par la porte
// de sa mer (un peu vers le centre de l'océan).
func ExitIntoOcean(g Gate) (float64, float64) {
	d := math.Hypot(g.X, g.Y)
	if d < 1 {
		return g.X, g.Y + ExitOffset
	}
	return g.X - g.X/d*ExitOffset, g.Y - g.Y/d*ExitOffset
}

// ExitIntoSea : où réapparaît une flotte qui rentre dans sa mer (un peu au
// sud du passage, vers les îles).
func ExitIntoSea() (float64, float64) {
	return SeaGateX, SeaGateY + ExitOffset
}

// SameWaters : deux flottes naviguent sur la même carte (même mer, ou toutes
// les deux dans l'océan), donc peuvent se croiser et se combattre.
func SameWaters(zoneA string, seaA uuid.UUID, zoneB string, seaB uuid.UUID) bool {
	if zoneA == domain.ZoneOcean || zoneB == domain.ZoneOcean {
		return zoneA == zoneB
	}
	return seaA == seaB
}
