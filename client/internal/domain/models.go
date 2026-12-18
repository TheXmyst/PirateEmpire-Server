package domain

import (
	"time"

	"github.com/google/uuid"
)

// Resource types
type ResourceType string

const (
	Wood          ResourceType = "wood"
	Gold          ResourceType = "gold"
	Stone         ResourceType = "stone"
	Iron          ResourceType = "iron"
	Food          ResourceType = "food"
	Rum           ResourceType = "rum"
	CaptainTicket ResourceType = "captain_ticket"
)

// FleetState defines the possible states of a fleet
type FleetState string

const (
	FleetStateIdle                FleetState = "Idle"
	FleetStateMoving              FleetState = "Moving"
	FleetStateReturning           FleetState = "Returning"
	FleetStateStationed           FleetState = "Stationed"
	FleetStateChasingPvE          FleetState = "Chasing_PvE"
	FleetStateTravelingToAttack   FleetState = "Traveling_To_Attack"
	FleetStateReturningFromAttack FleetState = "Returning_From_Attack"
	FleetStateSeaStationed        FleetState = "SeaStationed"
	FleetStateChasingPvP          FleetState = "Chasing_PvP"
)

// Resource represents a quantity of a specific resource
type Resource struct {
	Type   ResourceType `json:"type"`
	Amount float64      `json:"amount"`
}

// ChatMessage represents a chat entry from the server.
type ChatMessage struct {
	ID        uuid.UUID `json:"id"`
	SeaID     uuid.UUID `json:"sea_id"`
	PlayerID  uuid.UUID `json:"player_id"`
	Author    string    `json:"author"`
	Text      string    `json:"text"`
	Timestamp time.Time `json:"created_at"`
	Vip       bool      `json:"vip,omitempty"` // l'auteur est VIP (couronne)
	Avatar    string    `json:"avatar,omitempty"` // template_id du capitaine choisi par l'auteur
}

// ResourceNode represents a resource gathering point
type ResourceNode struct {
	ID           string       `json:"id"`
	Type         ResourceType `json:"type"`
	X            int          `json:"x"`
	Y            int          `json:"y"`
	Amount       float64      `json:"amount"`
	Regeneration float64      `json:"regeneration"`
	Richness     float64      `json:"richness"`
	RatePerHour  float64      `json:"rate_per_hour,omitempty"` // débit à l'arrivée (base x richesse)
}

// Requirement represents a building or technology requirement
type Requirement struct {
	Level       int    `json:"level"`
	ReqTownHall int    `json:"req_townhall"`
	ReqTech     string `json:"req_tech"`
	ReqBuilding string `json:"req_building"`
	ReqMinLevel int    `json:"req_min_level"`

	// Client-side display fields
	Kind    string `json:"kind,omitempty"`
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Message string `json:"message,omitempty"`
	Needed  int    `json:"needed,omitempty"`
	Current int    `json:"current,omitempty"`
	Met     bool   `json:"met,omitempty"` // déjà rempli (affiché coché en vert)
}

// Player represents a user in the game
type Player struct {
	ID        uuid.UUID `json:"id"`
	Username  string    `json:"username"`
	Email     string    `json:"email"`
	Password  string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Role      string    `json:"role"`
	IsAdmin   bool      `json:"is_admin"`
	IsDev     bool      `json:"is_dev"` // menu dev (triches sur son compte), donné par un admin
	// Boutique : abonnement VIP (couronne) et passe de combat premium.
	VipUntil         *time.Time `json:"vip_until,omitempty"`
	PassPremiumUntil *time.Time `json:"pass_premium_until,omitempty"`
	// Profil : pseudo déjà changé (définitif), avatar (template_id d'un
	// capitaine, vide = initiale), dernier renommage de l'île (1 par 30 j).
	UsernameChanged bool       `json:"username_changed"`
	Avatar          string     `json:"avatar"`
	IslandRenamedAt *time.Time `json:"island_renamed_at,omitempty"`

	UnlockedTechs []string `json:"unlocked_techs"`

	ResearchingTechID            string    `json:"researching_tech_id"`
	ResearchFinishTime           time.Time `json:"research_finish_time"`
	ResearchTotalDurationSeconds float64   `json:"current_research_total_duration_seconds"` // Total duration in seconds (after bonuses)

	// Gacha Pity System
	PityLegendaryCount int `json:"pity_legendary_count"`
	PityRareCount      int `json:"pity_rare_count"`

	// Reset cooldown
	LastResetAt *time.Time `json:"last_reset_at,omitempty"`

	// Shard exchange daily cap
	DailyShardExchangeCount int    `json:"daily_shard_exchange_count"`
	DailyShardExchangeDay   string `json:"daily_shard_exchange_day"`

	// Rééquilibrage : protection débutant et tickets de gacha
	BeginnerProtectionForfeited bool   `json:"beginner_protection_forfeited"`
	LastDailyTicketDay          string `json:"last_daily_ticket_day"`
	TownHallTicketsLevel        int    `json:"town_hall_tickets_level"`

	Islands  []Island  `json:"islands,omitempty"`
	Captains []Captain `json:"captains,omitempty"`
}

// Island represents a player's base
type Island struct {
	ID       uuid.UUID `json:"id"`
	PlayerID uuid.UUID `json:"player_id"`
	Player   *Player   `json:"player,omitempty"`
	SeaID    string    `json:"sea_id,omitempty"`
	Name     string    `json:"name"`
	Level    int       `json:"level"`

	// Coordinate system (X, Y) for world map placement
	X int `json:"x"`
	Y int `json:"y"`

	// Storing resources as JSON for simplicity
	ResourcesJSON      []byte                   `json:"-"`
	Resources          map[ResourceType]float64 `json:"resources"`
	StorageLimits      map[ResourceType]float64 `json:"storage_limits"`
	ResourceGeneration map[ResourceType]float64 `json:"resource_generation"`

	// Idle Crew on Island
	CrewJSON []byte           `json:"-"`
	Crew     map[UnitType]int `json:"militia_stock"`

	Buildings []Building `json:"buildings,omitempty"`
	Fleets    []Fleet    `json:"fleets,omitempty"`
	Ships     []Ship     `json:"ships,omitempty"`

	LastUpdated time.Time `json:"last_updated"`

	// PVP fields
	ProtectedUntil *time.Time `json:"protected_until,omitempty"`
	ActiveFleetID  *uuid.UUID `json:"active_fleet_id,omitempty"`

	// Militia fields
	MilitiaRecruiting      bool       `json:"militia_recruiting"`
	MilitiaRecruitDoneAt   *time.Time `json:"militia_recruit_done_at,omitempty"`
	MilitiaRecruitWarriors int        `json:"militia_recruit_warriors"`
	MilitiaRecruitArchers  int        `json:"militia_recruit_archers"`
	MilitiaRecruitGunners  int        `json:"militia_recruit_gunners"`

	// Resource generation transient fields
	ResourceGenerationBase  map[ResourceType]float64 `json:"resource_generation_base,omitempty"`
	ResourceGenerationBonus map[ResourceType]float64 `json:"resource_generation_bonus,omitempty"`

	// BuildCosts : coût de construction (niveau 1) par type, calculé par le serveur.
	BuildCosts map[string]map[ResourceType]float64 `json:"build_costs,omitempty"`
	// BuildTimes : chrono (secondes) de construction (niveau 1) par type.
	BuildTimes map[string]float64 `json:"build_times,omitempty"`
	// BuildQueues : chantiers simultanés autorisés (0 = vieux serveur, donc 1).
	BuildQueues int `json:"build_queues,omitempty"`
	// FreeFinishSeconds : sous ce temps restant, un chrono se termine gratuitement.
	FreeFinishSeconds int `json:"free_finish_seconds,omitempty"`
}

// Fleet represents a group of ships
type Fleet struct {
	ID       uuid.UUID `json:"id"`
	IslandID uuid.UUID `json:"island_id"`
	Name     string    `json:"name"`
	Ships    []Ship    `json:"ships,omitempty"`

	State   FleetState `json:"state"`
	FreeNav bool       `json:"free_nav"`
	TargetX *int       `json:"target_x,omitempty"`
	TargetY *int       `json:"target_y,omitempty"`

	// Zone : "" = la mer de ton île, "ocean" = l'océan primordial.
	Zone string `json:"zone,omitempty"`
	// GateTransit : la flotte file vers un passage pour le franchir.
	GateTransit bool `json:"gate_transit,omitempty"`

	// PvP Interception Tracking
	ChasingFleetID          *uuid.UUID `json:"chasing_fleet_id,omitempty"`
	ChasedByFleetID         *uuid.UUID `json:"chased_by_fleet_id,omitempty"`
	InterceptStartedAt      *time.Time `json:"intercept_started_at,omitempty"`
	InterceptTargetPlayerID *uuid.UUID `json:"intercept_target_player_id,omitempty"`

	MoraleCruise   *int       `json:"morale_cruise,omitempty"`
	LockedUntil    *time.Time `json:"locked_until,omitempty"`
	FlagshipShipID *uuid.UUID `json:"flagship_ship_id,omitempty"`

	TargetIslandID  *uuid.UUID               `json:"target_island_id,omitempty"`
	TargetPveID     *string                  `json:"target_pve_id,omitempty"`
	AttackLoot      map[ResourceType]float64 `json:"attack_loot,omitempty"`
	LastCombat      *FleetCombatReport       `json:"last_combat,omitempty"`
	LoadPct         int                      `json:"load_pct,omitempty"`
	Cargo           map[ResourceType]float64 `json:"cargo,omitempty"`
	StationedAt     *time.Time               `json:"stationed_at,omitempty"`
	StationedNodeID *string                  `json:"stationed_node_id,omitempty"`
	StoredAmount    float64                  `json:"stored_amount"`
	StoredResource  string                   `json:"stored_resource"`
	NodeRichness    float64                  `json:"node_richness"`

	// Récolte en cours (calculée par le serveur, seulement si stationnée sur un spot)
	HarvestDurationMult float64 `json:"harvest_duration_mult,omitempty"`
	HarvestRatePerHour  float64 `json:"harvest_rate_per_hour,omitempty"`
	HarvestFullInSec    float64 `json:"harvest_full_in_sec,omitempty"`

	// Capacity Fields (Received from Server)
	CargoCapacity float64 `json:"cargo_capacity"`
	CargoUsed     float64 `json:"cargo_used"`
	CargoFree     float64 `json:"cargo_free"`
}

// IsMoving returns true if the fleet is visually moving on the map
func (f *Fleet) IsMoving() bool {
	return f.State == FleetStateMoving ||
		f.State == FleetStateReturning ||
		f.State == FleetStateChasingPvE ||
		f.State == FleetStateChasingPvP ||
		f.State == FleetStateTravelingToAttack ||
		f.State == FleetStateReturningFromAttack
}

// Building represents a structure on an island
type Building struct {
	ID           uuid.UUID `json:"id"`
	IslandID     uuid.UUID `json:"island_id"`
	Type         string    `json:"type"`
	Level        int       `json:"level"`
	X            float64   `json:"x"`
	Y            float64   `json:"y"`
	Constructing bool      `json:"constructing"`
	FinishTime   time.Time `json:"finish_time"`
	// NextLevelCost : coût réel du niveau suivant, calculé par le serveur.
	NextLevelCost map[ResourceType]float64 `json:"next_level_cost,omitempty"`
	// NextLevelTime : chrono (secondes) du niveau suivant, calculé par le serveur.
	NextLevelTime float64 `json:"next_level_time,omitempty"`
	// ConstructionTotalDuration : durée totale (secondes) du chantier en cours.
	ConstructionTotalDuration float64 `json:"construction_total_duration,omitempty"`
	// Boost de production (objet du Sac) : +BoostPercent % jusqu'à BoostUntil.
	BoostUntil   *time.Time `json:"boost_until,omitempty"`
	BoostPercent float64    `json:"boost_percent,omitempty"`
}

// --- Naval & Combat Models ---

type UnitType string

const (
	Warrior UnitType = "warrior"
	Archer  UnitType = "archer"
	Gunner  UnitType = "gunner"
)

type Captain struct {
	ID             uuid.UUID  `json:"id"`
	PlayerID       uuid.UUID  `json:"player_id"`
	TemplateID     string     `json:"template_id"`
	Name           string     `json:"name"`
	Rarity         string     `json:"rarity"`
	Level          int        `json:"level"`
	XP             int        `json:"xp"`
	Stars          int        `json:"stars"`
	SkillID        string     `json:"skill_id"`
	AssignedShipID *uuid.UUID `json:"assigned_ship_id"`
	Portrait       string     `json:"-"`
	InjuredUntil   *time.Time `json:"injured_until,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	// Stats (legacy, may be unused)
	Command int `json:"-"`
	Naval   int `json:"-"`
	Combat  int `json:"-"`

	// Naval bonuses from stars (computed server-side)
	NavalHPBonusPct            float64 `json:"-"`
	NavalSpeedBonusPct         float64 `json:"-"`
	NavalDamageReductionPct    float64 `json:"-"`
	RumConsumptionReductionPct float64 `json:"-"`

	// Passive effects (computed server-side)
	PassiveID       string          `json:"-"`
	PassiveValue    float64         `json:"-"`
	PassiveIntValue int             `json:"-"`
	Threshold       int             `json:"-"`
	DrainPerMinute  float64         `json:"-"`
	Flags           map[string]bool `json:"-"`
}

// ShipStateGuildHangar : navire au hangar de guilde (hors île, hors flotte).
const ShipStateGuildHangar = "GuildHangar"

type Ship struct {
	ID       uuid.UUID  `json:"id"`
	PlayerID uuid.UUID  `json:"player_id"`
	IslandID uuid.UUID  `json:"island_id"`
	FleetID  *uuid.UUID `json:"fleet_id"`

	Name string `json:"name"`
	Type string `json:"type"`

	Health    float64 `json:"health"`
	MaxHealth float64 `json:"max_health"`

	State string  `json:"state"` // "DOCKED", "SAILING", "COMBAT", "UnderConstruction"
	X     float64 `json:"x"`
	Y     float64 `json:"y"`

	FinishTime time.Time `json:"finish_time"`

	CaptainID *uuid.UUID `json:"captain_id"`

	// HangarGuildID : navire déposé au hangar de sa guilde (State = ShipStateGuildHangar).
	HangarGuildID *uuid.UUID `json:"hangar_guild_id,omitempty"`

	// Militia composition per ship (for RPS combat system)
	MilitiaWarriors int `json:"militia_warriors"`
	MilitiaArchers  int `json:"militia_archers"`
	MilitiaGunners  int `json:"militia_gunners"`
	MilitiaCapacity int `json:"militia_capacity"`

	// Legacy crew map (kept for backward compatibility)
	CrewJSON []byte           `json:"-"`
	Crew     map[UnitType]int `json:"-"`

	// Dynamic positioning fields
	RealX         float64 `json:"-"`
	RealY         float64 `json:"-"`
	ServerChanged bool    `json:"-"`
	LastServerX   float64 `json:"-"`
	LastServerY   float64 `json:"-"`

	ConstructionTotalDuration float64 `json:"-"`
}

// EngagementResult represents the computed engagement morale snapshot and multipliers
type EngagementResult struct {
	FleetAID          string   `json:"fleet_a_id"`
	FleetBID          string   `json:"fleet_b_id"`
	EngagementMoraleA int      `json:"engagement_morale_a"`
	EngagementMoraleB int      `json:"engagement_morale_b"`
	Delta             int      `json:"delta"`
	BonusPercent      float64  `json:"bonus_percent"`
	AtkMultA          float64  `json:"atk_mult_a"`
	DefMultA          float64  `json:"def_mult_a"`
	AtkMultB          float64  `json:"atk_mult_b"`
	DefMultB          float64  `json:"def_mult_b"`
	PanicThresholdA   int      `json:"panic_threshold_a,omitempty"`
	PanicThresholdB   int      `json:"panic_threshold_b,omitempty"`
	Applied           []string `json:"applied,omitempty"`
}

// PvPInterceptCooldown tracks anti-harassment cooldowns
type PvPInterceptCooldown struct {
	AttackerPlayerID uuid.UUID `json:"attacker_player_id"`
	TargetPlayerID   uuid.UUID `json:"target_player_id"`
	BlockedUntil     time.Time `json:"blocked_until"`
}

// PVE Models

// PveTarget represents a PVE target (NPC fleet) on the world map
type PveTarget struct {
	ID   string  `json:"id"`   // Stable ID: UUID (SSOT)
	X    float64 `json:"x"`    // Position X on world map
	Y    float64 `json:"y"`    // Position Y on world map
	Tier int     `json:"tier"` // Palier 1 à 4 (difficulté)
	Name string  `json:"name"` // Display name (e.g., "Corsaires égarés")

	RealX   float64  `json:"real_x,omitempty"`
	RealY   float64  `json:"real_y,omitempty"`
	TargetX *float64 `json:"target_x,omitempty"`
	TargetY *float64 `json:"target_y,omitempty"`
	Speed   float64  `json:"speed,omitempty"`
	IsFleet bool     `json:"is_fleet"`
	FleetID string   `json:"fleet_id,omitempty"`
	// Protected : joueur protégé (débutant ou bouclier) : visible, pas attaquable.
	Protected bool `json:"protected,omitempty"`
	// Ally : "guild" (membre de ma guilde, jamais attaquable) ou "friend" (ami).
	Ally string `json:"ally,omitempty"`
	// SeaName : mer d'origine du joueur (dans l'océan primordial).
	SeaName string `json:"sea_name,omitempty"`
	// Wreck : le « Navire perdu » du tutoriel (toujours battu).
	Wreck bool `json:"wreck,omitempty"`
	// Ships : composition d'une flotte PvE (types de navires).
	Ships []string `json:"ships,omitempty"`
	// LootPct : part pillable d'une île au-delà de sa réserve (25 % réduit
	// si le joueur a bien moins d'HdV que toi, 11/12/2026).
	LootPct int `json:"loot_pct,omitempty"`
	// IsBoss : le boss de l'événement quotidien (Capitaine des brumes),
	// commun à tous les joueurs. Boss = son état (PV, attaques).
	IsBoss bool      `json:"is_boss,omitempty"`
	Boss   *BossInfo `json:"boss,omitempty"`
	// Ennemi d'élite (11/12/2026) : id, niveau (1 à 3) et dessin (« kraken »).
	Elite       string `json:"elite,omitempty"`
	EliteLevel  int    `json:"elite_level,omitempty"`
	EliteSprite string `json:"elite_sprite,omitempty"`
	// Capitaine PNJ (nom, modèle, rareté) : pour les élites, le capitaine
	// de la semaine.
	Captain *PveCaptainInfo `json:"captain,omitempty"`

	// Côté client seulement (flottes des autres joueurs) : dernière position
	// envoyée par le serveur et son heure, pour mesurer la vraie vitesse
	// (vent, rhum, capitaine compris) entre deux mises à jour.
	SrvX  float64   `json:"-"`
	SrvY  float64   `json:"-"`
	SrvAt time.Time `json:"-"`
}

// BossInfo : l'état du boss de l'événement vu par le joueur.
type BossInfo struct {
	HP           float64   `json:"hp"`
	HPMax        float64   `json:"hp_max"`
	EndsAt       time.Time `json:"ends_at"`
	AttemptsUsed int       `json:"attempts_used"`
	InFlight     int       `json:"in_flight"`
	AttemptsMax  int       `json:"attempts_max"`
	Crew         string    `json:"crew"`
	WeakTo       string    `json:"weak_to"`
	Tiers        []int     `json:"tiers"`
	MyDamage     float64   `json:"my_damage"`
	Rank         int       `json:"rank"`
	Players      int       `json:"players"`
}

// BossReport : résultat d'une attaque contre le boss.
type BossReport struct {
	Damage       float64 `json:"damage"`
	HP           float64 `json:"hp"`
	HPMax        float64 `json:"hp_max"`
	MyDamage     float64 `json:"my_damage"`
	AttemptsUsed int     `json:"attempts_used"`
	AttemptsMax  int     `json:"attempts_max"`
	Killed       bool    `json:"killed"`
	Crew         string  `json:"crew"`
	WeakTo       string  `json:"weak_to"`
}

// CombatResult represents the final result of a naval combat
type CombatResult struct {
	FleetAID        string        `json:"fleet_a_id"`
	FleetBID        string        `json:"fleet_b_id"`
	Winner          string        `json:"winner"` // "fleet_a", "fleet_b", or "draw"
	Rounds          []CombatRound `json:"rounds"` // All combat rounds
	ShipsDestroyedA []uuid.UUID   `json:"ships_destroyed_a"`
	ShipsDestroyedB []uuid.UUID   `json:"ships_destroyed_b"`
	CaptainInjuredA *uuid.UUID    `json:"captain_injured_a,omitempty"`
	CaptainInjuredB *uuid.UUID    `json:"captain_injured_b,omitempty"`
	Applied         []string      `json:"applied,omitempty"`
	// Duel des capitaines avant la bataille (nil : pas de duel)
	Duel *DuelReport `json:"duel,omitempty"`
	// Navires engagés + créature d'élite : pour rejouer le combat en animation.
	Ships       []CombatShip `json:"ships,omitempty"`
	EnemySprite string       `json:"enemy_sprite,omitempty"`

	ReasonMessage string `json:"reason_message,omitempty"`
	ReasonCode    string `json:"reason_code,omitempty"`
	DoneAt        string `json:"done_at,omitempty"`
}

// CombatRound represents a single round of combat
type CombatRound struct {
	RoundNumber int            `json:"round_number"`
	Attacks     []CombatAttack `json:"attacks"`
	ShipsAliveA int            `json:"ships_alive_a"`
	ShipsAliveB int            `json:"ships_alive_b"`
}

// CombatAttack represents a single attack in a round
type CombatAttack struct {
	AttackerID         uuid.UUID `json:"attacker_id"`
	AttackerType       string    `json:"attacker_type"`
	TargetID           uuid.UUID `json:"target_id"`
	TargetType         string    `json:"target_type"`
	BaseDamage         float64   `json:"base_damage"`
	EngagementMult     float64   `json:"engagement_mult"`
	CaptainBonus       float64   `json:"captain_bonus"`
	RPSMultiplier      float64   `json:"rps_multiplier"`
	RandomFactor       float64   `json:"random_factor"`
	DamageDealt        float64   `json:"damage_dealt"`
	DamageTaken        float64   `json:"damage_taken"`
	TargetHealthBefore float64   `json:"target_health_before"`
	TargetHealthAfter  float64   `json:"target_health_after"`
	TargetDestroyed    bool      `json:"target_destroyed"`
	Missed             bool      `json:"missed,omitempty"`
	Applied            []string  `json:"applied,omitempty"`
}

// CombatShip : un navire au début du combat (Side "a" = nous, "b" = l'ennemi).
type CombatShip struct {
	ID    uuid.UUID `json:"id"`
	Side  string    `json:"side"`
	Type  string    `json:"type"`
	Name  string    `json:"name"`
	HP    float64   `json:"hp"`
	MaxHP float64   `json:"max_hp"`
}

// FleetCombatReport : dernier combat d'une flotte (envoyé par le serveur).
// DuelReport : duel des capitaines (score du point de vue de A = nous).
type DuelReport struct {
	NameA  string `json:"name_a,omitempty"`
	NameB  string `json:"name_b,omitempty"`
	StatsA struct {
		HP int `json:"hp"`
	} `json:"stats_a"`
	StatsB struct {
		HP int `json:"hp"`
	} `json:"stats_b"`
	HPLeftA int `json:"hp_left_a"`
	HPLeftB int `json:"hp_left_b"`
	Rounds  []struct {
		Number int `json:"number"`
		Hits   []struct {
			Attacker string `json:"attacker"`
			Damage   int    `json:"damage"`
			Crit     bool   `json:"crit,omitempty"`
			Dodged   bool   `json:"dodged,omitempty"`
		} `json:"hits"`
	} `json:"rounds,omitempty"`
	KO           string  `json:"ko,omitempty"`
	Score        float64 `json:"score"`
	DamageBonusA float64 `json:"damage_bonus_a"`
	DamageBonusB float64 `json:"damage_bonus_b"`
	Note         string  `json:"note,omitempty"`
}

// PveCaptainInfo : le capitaine d'une cible PvE (ce qu'en montre le client).
type PveCaptainInfo struct {
	Name       string `json:"name"`
	TemplateID string `json:"template_id"`
	Rarity     string `json:"rarity"`
}

type FleetCombatReport struct {
	At     time.Time          `json:"at"`
	Kind   string             `json:"kind"` // "pve" ou "pvp"
	Enemy  string             `json:"enemy"`
	Side   string             `json:"side,omitempty"` // "defense" : notre île a été attaquée
	Result *CombatResult      `json:"result"`
	Loot   map[string]float64 `json:"loot,omitempty"`

	MilitiaLost         int        `json:"militia_lost,omitempty"`
	LootLeft            float64    `json:"loot_left,omitempty"`
	Overload            string     `json:"-"` // rempli par le client
	CaptainName         string     `json:"captain_name,omitempty"`
	CaptainInjuredUntil *time.Time `json:"captain_injured_until,omitempty"`

	// Boss : attaque contre le boss de l'événement (Kind "boss").
	Boss *BossReport `json:"boss,omitempty"`

	// Élite battue : objets mis dans le Sac et fragments du capitaine de la semaine.
	Items      map[string]int    `json:"items,omitempty"`
	ItemNames  map[string]string `json:"item_names,omitempty"`
	Shards     int               `json:"shards,omitempty"`
	ShardsName string            `json:"shards_name,omitempty"`
}

// ZoneOcean : valeur de Fleet.Zone dans l'océan primordial.
const ZoneOcean = "ocean"

// InOcean : la flotte navigue dans l'océan primordial.
func (f *Fleet) InOcean() bool { return f.Zone == ZoneOcean }

// OceanGate : porte d'une mer dans l'océan primordial.
type OceanGate struct {
	SeaID   string  `json:"sea_id"`
	SeaName string  `json:"sea_name"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
}

// OceanInfo : réponse de GET /ocean.
type OceanInfo struct {
	SeaGateX float64     `json:"sea_gate_x"`
	SeaGateY float64     `json:"sea_gate_y"`
	MyGate   OceanGate   `json:"my_gate"`
	Gates    []OceanGate `json:"gates"`
	Blocked  string      `json:"blocked,omitempty"`
}
