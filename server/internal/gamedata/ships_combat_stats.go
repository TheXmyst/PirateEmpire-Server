package gamedata

import (
	"fmt"
	"sync"
)

// ShipBaseStats : stats de combat d'un type de navire.
// Source : configs/ships.json (enregistrées par economy.LoadShipConfig au
// démarrage). Les valeurs de repli ci-dessous sont les mêmes, pour les tests
// qui ne chargent pas le fichier.
type ShipBaseStats struct {
	HP              float64 // PV (max_health)
	Speed           float64 // vitesse en mer et en combat (base_speed)
	DamageReduction float64 // armure : part des dégâts absorbée (armor)
	RumConsumption  float64 // rhum bu par heure en mer (rum_per_hour)
	Firepower       float64 // dégâts par manche (firepower)
	Evasion         float64 // chance d'esquive de base (evasion)
}

// GarrisonShipType : type des unités de garnison qui défendent une île.
const GarrisonShipType = "garrison"

var (
	statsMu    sync.RWMutex
	shipStats  map[string]ShipBaseStats
	defaultSet = map[string]ShipBaseStats{
		"sloop":      {HP: 100, Speed: 1.2, DamageReduction: 0.0, RumConsumption: 20, Firepower: 14, Evasion: 0.15},
		"brigantine": {HP: 250, Speed: 1.0, DamageReduction: 0.05, RumConsumption: 35, Firepower: 27, Evasion: 0.10},
		"frigate":    {HP: 500, Speed: 1.1, DamageReduction: 0.08, RumConsumption: 55, Firepower: 62, Evasion: 0.10},
		"galleon":    {HP: 1200, Speed: 0.7, DamageReduction: 0.18, RumConsumption: 90, Firepower: 90, Evasion: 0.03},
		"manowar":    {HP: 3000, Speed: 0.6, DamageReduction: 0.20, RumConsumption: 150, Firepower: 240, Evasion: 0.02},
	}
	// Garnison du port (défense d'île, voir economy/island_defense.go) : pas
	// un navire. 20 dégâts par tir, abritée derrière le quai, tire avec les
	// navires. Ses PV réels dépendent des hommes engagés.
	garrisonStats = ShipBaseStats{HP: 200, Speed: 0.5, DamageReduction: 0.15, Firepower: 20}
)

// RegisterShipStats remplace les stats des navires (appelé au chargement de
// configs/ships.json).
func RegisterShipStats(stats map[string]ShipBaseStats) {
	statsMu.Lock()
	defer statsMu.Unlock()
	shipStats = stats
}

// GetShipBaseStats renvoie les stats de combat d'un type de navire.
func GetShipBaseStats(shipType string) (ShipBaseStats, error) {
	if shipType == GarrisonShipType {
		return garrisonStats, nil
	}
	statsMu.RLock()
	s, ok := shipStats[shipType]
	statsMu.RUnlock()
	if ok {
		return s, nil
	}
	if s, ok := defaultSet[shipType]; ok {
		return s, nil
	}
	return ShipBaseStats{}, fmt.Errorf("unknown ship type: %s", shipType)
}
