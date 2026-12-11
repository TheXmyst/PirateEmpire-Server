package economy

// Ennemis d'élite (11/12/2026), plan validé le 10/12 (doc « Plan : montée de
// rareté des capitaines ») : 3 niveaux, Élite I / II / III, partant des
// paliers PvE 4 / 7 / 9 avec une coque plus solide, un meilleur moral et un
// capitaine plus fort : le capitaine de la semaine en version PNJ (épique /
// légendaire / UL, avec 1 / 2 / 3 pièces). Ce sont des cibles partagées de
// la mer (premier arrivé, premier servi). Battues, elles lâchent des Larmes
// de Kraken, des fragments du capitaine de la semaine, parfois un Cœur de
// Léviathan (Élite III), et le butin de leur palier x loot_factor. La règle
// « flotte trop forte » s'applique aussi. Dessin en mer : sprite (le Kraken
// animé de Kevin pour les trois, plus gros à chaque niveau). Réglages :
// section elites de configs/pve.json.

import (
	"fmt"
	"math"
	"math/rand"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/gamedata"
	"github.com/google/uuid"
)

// EliteItemRange : quantité d'un objet lâché (tirée entre min et max).
type EliteItemRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// PveEliteConfig : un niveau d'élite.
type PveEliteConfig struct {
	ID             string                    `json:"id"`              // « elite_1 »
	Level          int                       `json:"level"`           // 1, 2 ou 3 (Élite I, II, III)
	Name           string                    `json:"name"`            // nom affiché
	Sprite         string                    `json:"sprite"`          // dessin en mer (« kraken »)
	Tier           int                       `json:"tier"`            // palier de base (butin, XP, règle « flotte trop forte »)
	Ships          []string                  `json:"ships"`           // composition fixe
	HullMult       float64                   `json:"hull_mult"`       // PV des navires x ce facteur
	Morale         int                       `json:"morale"`          // moral de la flotte
	CaptainRarity  domain.CaptainRarity      `json:"captain_rarity"`  // capitaine de la semaine en PNJ
	CaptainLevel   int                       `json:"captain_level"`   // son niveau
	CaptainGear    []string                  `json:"captain_gear"`    // ses pièces
	PerSea         int                       `json:"per_sea"`         // nombre par mer (0 = désactivé)
	RespawnMinutes float64                   `json:"respawn_minutes"` // délai de réapparition
	SpeedFactor    float64                   `json:"speed_factor"`    // vitesse x celle de sa flotte
	LootFactor     float64                   `json:"loot_factor"`     // butin du palier x ce facteur
	Items          map[string]EliteItemRange `json:"items"`           // objets lâchés (ids de items.json)
	WeekShards     int                       `json:"week_shards"`     // fragments du capitaine de la semaine
	HeartChance    float64                   `json:"heart_chance"`    // chance d'un Cœur de Léviathan
}

func validatePveElites(c *PveConfig) error {
	seen := map[string]bool{}
	for _, e := range c.Elites {
		if e.ID == "" || seen[e.ID] {
			return fmt.Errorf("pve config: élite sans id ou en double (%q)", e.ID)
		}
		seen[e.ID] = true
		if e.Name == "" || e.Sprite == "" || e.Level < 1 || e.Tier < 1 || e.Tier > len(c.Tiers) || e.PerSea < 0 ||
			e.RespawnMinutes <= 0 || e.SpeedFactor <= 0 || e.LootFactor < 0 || e.HullMult <= 0 ||
			e.Morale < 1 || e.Morale > 100 || e.CaptainLevel < 1 || e.WeekShards < 0 ||
			e.HeartChance < 0 || e.HeartChance > 1 || len(e.Ships) == 0 {
			return fmt.Errorf("pve config: élite %q invalide", e.ID)
		}
		for _, s := range e.Ships {
			if _, err := GetShipStats(s); err != nil {
				return fmt.Errorf("pve config: élite %q, navire inconnu %q", e.ID, s)
			}
		}
		if RarityIndex(e.CaptainRarity) < 0 {
			return fmt.Errorf("pve config: élite %q, rareté %q inconnue", e.ID, e.CaptainRarity)
		}
		for id, r := range e.Items {
			if r.Min < 0 || r.Max < r.Min {
				return fmt.Errorf("pve config: élite %q, quantités de %q invalides", e.ID, id)
			}
		}
		// Objets et pièces vérifiés seulement si items.json est chargé (au
		// démarrage il l'est ; certains tests chargent pve.json seul).
		if len(ItemDefs()) > 0 {
			for id := range e.Items {
				if _, ok := GetItemDef(id); !ok {
					return fmt.Errorf("pve config: élite %q, objet inconnu %q", e.ID, id)
				}
			}
			for _, id := range e.CaptainGear {
				if _, ok := EquipmentOf(id); !ok {
					return fmt.Errorf("pve config: élite %q, pièce inconnue %q", e.ID, id)
				}
			}
		}
	}
	return nil
}

// GetPveElite : réglages d'un niveau d'élite.
func GetPveElite(id string) (PveEliteConfig, bool) {
	if id == "" {
		return PveEliteConfig{}, false
	}
	for _, e := range GetPveConfig().Elites {
		if e.ID == id {
			return e, true
		}
	}
	return PveEliteConfig{}, false
}

// EliteCaptain : le capitaine de la semaine en version PNJ pour cette élite
// (il garde le profil du vrai capitaine : Bretteur, Roc, Vif...).
func EliteCaptain(e PveEliteConfig, week CaptainTemplate) domain.Captain {
	c := NewNpcCaptain(uuid.New(), week.Name, e.CaptainRarity, e.CaptainLevel, e.CaptainGear)
	if week.TemplateID != "" {
		c.TemplateID = week.TemplateID
	}
	return c
}

// globalWeekCaptain : le capitaine de la semaine de tout le monde.
func globalWeekCaptain(now time.Time) CaptainTemplate {
	w, _, _ := AscensionWeek(now)
	t, _ := WeekCaptainByIndex(w)
	return t
}

// GenerateEliteFleet : la flotte d'une élite (coque x hull_mult, pleine).
func GenerateEliteFleet(e PveEliteConfig, targetID string) domain.Fleet {
	fleet := domain.Fleet{ID: uuid.New(), Name: fmt.Sprintf("Elite %s", targetID)}
	for i, st := range e.Ships {
		bs, err := gamedata.GetShipBaseStats(st)
		if err != nil {
			continue
		}
		hp := bs.HP * e.HullMult
		ship := domain.Ship{ID: uuid.New(), Name: fmt.Sprintf("Elite %s %d", st, i+1), Type: st,
			Health: hp, MaxHealth: hp, State: "Ready"}
		crew := int(bs.HP / 10)
		ship.MilitiaWarriors = crew - 2*(crew/3)
		ship.MilitiaArchers = crew / 3
		ship.MilitiaGunners = crew / 3
		fleet.Ships = append(fleet.Ships, ship)
	}
	if len(fleet.Ships) > 0 {
		fleet.FlagshipShipID = &fleet.Ships[0].ID
	}
	m := e.Morale
	fleet.MoraleCruise = &m
	return fleet
}

// EliteDrop : ce que lâche une élite battue.
type EliteDrop struct {
	Items      map[string]int // objets du Sac
	ShardsTpl  string         // capitaine dont on gagne des fragments
	ShardsName string
	Shards     int
}

// RollEliteDrop : tirage du butin spécial d'une élite. factor : règle
// « flotte trop forte » (1 ou reward_factor) ; une victoire donne toujours
// au moins 1 Larme et 1 fragment.
func RollEliteDrop(e PveEliteConfig, week CaptainTemplate, factor float64, rng *rand.Rand) EliteDrop {
	d := EliteDrop{Items: map[string]int{}}
	scale := func(n int) int {
		if n <= 0 {
			return 0
		}
		return int(math.Max(1, math.Round(float64(n)*factor)))
	}
	for item, r := range e.Items {
		n := r.Min
		if r.Max > r.Min {
			n += rng.Intn(r.Max - r.Min + 1)
		}
		if n = scale(n); n > 0 {
			d.Items[item] = n
		}
	}
	if e.HeartChance > 0 && rng.Float64() < e.HeartChance*factor {
		d.Items[GetAscensionConfig().HeartItem]++
	}
	if week.TemplateID != "" {
		d.ShardsTpl, d.ShardsName, d.Shards = week.TemplateID, week.Name, scale(e.WeekShards)
	}
	return d
}

// fillElites : complète les élites de la mer (vivantes + en attente).
// Appelé verrou pris.
func (p *seaPvePool) fillElites(now time.Time) {
	for _, e := range GetPveConfig().Elites {
		have := 0
		for _, t := range p.Targets {
			if t.Elite == e.ID {
				have++
			}
		}
		for _, r := range p.Pending {
			if r.Elite == e.ID {
				have++
			}
		}
		for ; have < e.PerSea; have++ {
			p.spawnElite(e, now)
		}
	}
}

// spawnElite : fait apparaître une élite dans la zone de son palier.
func (p *seaPvePool) spawnElite(e PveEliteConfig, now time.Time) {
	p.spawn(e.Tier, now)
	t := &p.Targets[len(p.Targets)-1]
	t.Elite = e.ID
	t.Name = e.Name
	t.Ships = append([]string(nil), e.Ships...)
	dummy := domain.Fleet{}
	for _, st := range e.Ships {
		dummy.Ships = append(dummy.Ships, domain.Ship{Type: st})
	}
	t.Speed = ComputeTravelSpeed(&dummy, true) * e.SpeedFactor
	t.Captain = EliteCaptain(e, globalWeekCaptain(now))
}

// refreshEliteCaptain : le lundi, le capitaine des élites change avec celui
// de la semaine. Appelé verrou pris.
func refreshEliteCaptain(t *PveTarget, now time.Time) {
	if t.Elite == "" {
		return
	}
	week := globalWeekCaptain(now)
	if week.TemplateID == "" || t.Captain.TemplateID == week.TemplateID {
		return
	}
	if e, ok := GetPveElite(t.Elite); ok {
		t.Captain = EliteCaptain(e, week)
	}
}

// DevSpawnElites : fait apparaître tout de suite les élites manquantes de la
// mer du joueur (menu dev). Renvoie le nombre d'élites présentes ensuite.
func DevSpawnElites(playerID uuid.UUID) (int, error) {
	pveCacheMutex.Lock()
	defer pveCacheMutex.Unlock()
	p := pvePools[playerSea[playerID]]
	if p == nil {
		return 0, fmt.Errorf("ouvre d'abord la vue mer")
	}
	kept := p.Pending[:0]
	for _, r := range p.Pending {
		if r.Elite == "" {
			kept = append(kept, r)
		}
	}
	p.Pending = kept
	p.fillElites(time.Now())
	n := 0
	for _, t := range p.Targets {
		if t.Elite != "" {
			n++
		}
	}
	return n, nil
}

// defaultPveElites : les 3 niveaux d'élite (identiques à configs/pve.json).
func defaultPveElites() []PveEliteConfig {
	tear := func(n int) map[string]EliteItemRange {
		return map[string]EliteItemRange{"mat_kraken_tear": {Min: n, Max: n}}
	}
	return []PveEliteConfig{
		{ID: "elite_1", Level: 1, Name: "Kraken des récifs", Sprite: "kraken", Tier: 4,
			Ships: []string{"galleon", "frigate", "frigate"}, HullMult: 1.8, Morale: 55,
			CaptainRarity: domain.RarityEpic, CaptainLevel: 50, CaptainGear: []string{"eq_common_weapon"},
			PerSea: 4, RespawnMinutes: 30, SpeedFactor: 0.6, LootFactor: 1.5, Items: tear(3), WeekShards: 3},
		{ID: "elite_2", Level: 2, Name: "Kraken des abysses", Sprite: "kraken", Tier: 7,
			Ships: []string{"manowar", "galleon", "galleon"}, HullMult: 1.2, Morale: 70,
			CaptainRarity: domain.RarityLegendary, CaptainLevel: 70, CaptainGear: []string{"eq_common_weapon", "eq_common_necklace"},
			PerSea: 2, RespawnMinutes: 60, SpeedFactor: 0.6, LootFactor: 1.5, Items: tear(6), WeekShards: 6},
		{ID: "elite_3", Level: 3, Name: "Kraken du Léviathan", Sprite: "kraken", Tier: 9,
			Ships: []string{"manowar", "manowar", "manowar", "galleon", "galleon"}, HullMult: 1.0, Morale: 50,
			CaptainRarity: domain.RarityUltra, CaptainLevel: 80, CaptainGear: []string{"eq_common_weapon", "eq_common_necklace", "eq_common_arms"},
			PerSea: 1, RespawnMinutes: 180, SpeedFactor: 0.6, LootFactor: 2, Items: tear(12), WeekShards: 10, HeartChance: 0.05},
	}
}

// ElitesPerSea : nombre total d'élites d'une mer.
func ElitesPerSea() int {
	n := 0
	for _, e := range GetPveConfig().Elites {
		n += e.PerSea
	}
	return n
}
