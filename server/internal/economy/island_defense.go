package economy

// Défense d'une île attaquée en PvP (règle de Kevin, 07/12/2026) :
//   - toutes les flottes amarrées au port de l'île se battent ensemble, comme
//     une seule flotte (les flottes en mer ne comptent pas) ;
//   - le capitaine du meilleur navire amiral commande, les autres capitaines
//     sont ses seconds (50 % de leurs effets, voir FleetCaptain) ;
//   - la réserve de milice de l'île (Island.Crew) forme une garnison qui tire
//     depuis le quai : 1 unité par tranche de 20 hommes, 5 unités au plus.
//     Une unité détruite = ses hommes sont retirés de la réserve.

import (
	"sort"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/gamedata"
	"github.com/google/uuid"
)

const (
	GarrisonMenPerUnit = 20 // hommes de la réserve par unité de garnison
	GarrisonMaxUnits   = 5  // au plus 100 hommes engagés
	garrisonHPPerMan   = 10 // même règle que les PNJ : 1 homme pour 10 PV
)

// IslandDefense : qui défend une île attaquée.
type IslandDefense struct {
	// Fleet : flotte virtuelle qui combat (navires des flottes au port +
	// unités de garnison). Vide si personne ne défend.
	Fleet   domain.Fleet
	Captain *domain.Captain
	// Fleets : les vraies flottes au port engagées (pour le moral et l'XP).
	Fleets []domain.Fleet
	// Garrison : hommes de la réserve à bord de chaque unité de garnison.
	Garrison map[uuid.UUID]map[domain.UnitType]int
}

// FleetAtPort : la flotte est amarrée au port de son île.
func FleetAtPort(f *domain.Fleet) bool {
	return f.State == "" || f.State == domain.FleetStateIdle
}

// IsGarrison : l'unité est une garnison de port (pas un vrai navire).
func (d *IslandDefense) IsGarrison(id uuid.UUID) bool {
	_, ok := d.Garrison[id]
	return ok
}

// GarrisonLosses : hommes perdus par la réserve (unités de garnison détruites).
func (d *IslandDefense) GarrisonLosses(destroyed []uuid.UUID) map[domain.UnitType]int {
	out := map[domain.UnitType]int{}
	for _, id := range destroyed {
		for k, v := range d.Garrison[id] {
			out[k] += v
		}
	}
	return out
}

// BuildIslandDefense prépare la défense d'une île. fleets = flottes de l'île
// avec leurs navires ; captains = capitaines du propriétaire.
func BuildIslandDefense(island *domain.Island, fleets []domain.Fleet, captains []domain.Captain, now time.Time) IslandDefense {
	def := IslandDefense{Garrison: map[uuid.UUID]map[domain.UnitType]int{}}

	// 1. Flottes au port, avec au moins un navire, et pas verrouillées.
	for _, f := range fleets {
		if !FleetAtPort(&f) || (f.LockedUntil != nil && now.Before(*f.LockedUntil)) {
			continue
		}
		alive := 0
		for _, s := range f.Ships {
			if s.State != "Destroyed" {
				alive++
			}
		}
		if alive > 0 {
			def.Fleets = append(def.Fleets, f)
		}
	}
	// Ordre stable : flotte 1, 2, 3...
	sort.SliceStable(def.Fleets, func(i, j int) bool { return def.Fleets[i].Name < def.Fleets[j].Name })

	// 2. Commandant : le meilleur capitaine parmi les navires amiraux.
	var cmdFleet *domain.Fleet
	var best *domain.Captain
	for i := range def.Fleets {
		c := FleetCaptain(&def.Fleets[i], captains)
		if c == nil {
			continue
		}
		if best == nil || c.Level > best.Level || (c.Level == best.Level && c.Stars > best.Stars) {
			best, cmdFleet = c, &def.Fleets[i]
		}
	}
	if cmdFleet == nil && len(def.Fleets) > 0 {
		cmdFleet = &def.Fleets[0]
	}

	v := domain.Fleet{ID: uuid.New(), IslandID: island.ID, Name: "Défense de l'île", State: domain.FleetStateIdle}
	if cmdFleet != nil {
		v.ID = cmdFleet.ID
		if flag, _, _ := SelectFlagshipShip(cmdFleet); flag != nil {
			id := flag.ID
			v.FlagshipShipID = &id
		}
	}

	// Moral : moyenne des flottes engagées.
	if len(def.Fleets) > 0 {
		sum := 0
		for i := range def.Fleets {
			sum += FleetMorale(&def.Fleets[i])
		}
		m := sum / len(def.Fleets)
		v.MoraleCruise = &m
	}
	for _, f := range def.Fleets {
		v.Ships = append(v.Ships, f.Ships...)
	}

	// 3. Garnison du port.
	for _, unit := range garrisonUnits(island.Crew) {
		id := uuid.New()
		fid := v.ID // pas de FleetID vide : sinon l'attaquant aurait son bonus « contre PNJ »
		men := unit[domain.Warrior] + unit[domain.Archer] + unit[domain.Gunner]
		hp := float64(men * garrisonHPPerMan)
		v.Ships = append(v.Ships, domain.Ship{
			ID:              id,
			Name:            "Garnison du port",
			Type:            gamedata.GarrisonShipType,
			Health:          hp,
			MaxHealth:       hp,
			State:           "Ready",
			FleetID:         &fid,
			IslandID:        island.ID,
			MilitiaWarriors: unit[domain.Warrior],
			MilitiaArchers:  unit[domain.Archer],
			MilitiaGunners:  unit[domain.Gunner],
		})
		def.Garrison[id] = unit
	}

	def.Fleet = v
	def.Captain = FleetCaptain(&def.Fleet, captains)
	return def
}

// garrisonUnits répartit la réserve engagée (100 hommes au plus) en unités de
// 20, en gardant les proportions guerriers / archers / canonniers.
func garrisonUnits(crew map[domain.UnitType]int) []map[domain.UnitType]int {
	types := []domain.UnitType{domain.Warrior, domain.Archer, domain.Gunner}
	total := 0
	for _, t := range types {
		if crew[t] > 0 {
			total += crew[t]
		}
	}
	if total <= 0 {
		return nil
	}
	engaged := total
	if max := GarrisonMenPerUnit * GarrisonMaxUnits; engaged > max {
		engaged = max
	}
	// Hommes engagés par type (méthode du plus fort reste).
	pool := map[domain.UnitType]int{}
	given := 0
	type rem struct {
		t domain.UnitType
		r int
	}
	var rems []rem
	for _, t := range types {
		n := 0
		if crew[t] > 0 {
			n = crew[t] * engaged / total
			rems = append(rems, rem{t, crew[t] * engaged % total})
		}
		pool[t] = n
		given += n
	}
	sort.SliceStable(rems, func(i, j int) bool { return rems[i].r > rems[j].r })
	for i := 0; given < engaged && i < len(rems); i++ {
		pool[rems[i].t]++
		given++
	}

	// Découpage en unités de 20 (la dernière peut être plus petite).
	var units []map[domain.UnitType]int
	for engaged > 0 {
		size := GarrisonMenPerUnit
		if engaged < size {
			size = engaged
		}
		u := map[domain.UnitType]int{}
		for i := 0; i < size; i++ {
			// Prend dans le type qui a le plus d'hommes restants.
			bestT := types[0]
			for _, t := range types[1:] {
				if pool[t] > pool[bestT] {
					bestT = t
				}
			}
			pool[bestT]--
			u[bestT]++
		}
		units = append(units, u)
		engaged -= size
	}
	return units
}
