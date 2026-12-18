package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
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
	CoralPearl    ResourceType = "coral_pearl" // perles de corail : fusions à la Forge (07/12/2026)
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

// ZoneOcean : valeur de Fleet.Zone pour une flotte dans l'océan primordial.
const ZoneOcean = "ocean"

// InOcean : la flotte navigue dans l'océan primordial.
func (f *Fleet) InOcean() bool { return f.Zone == ZoneOcean }

// Resource represents a quantity of a specific resource
type Resource struct {
	Type   ResourceType `json:"type" gorm:"-"`
	Amount float64      `json:"amount" gorm:"-"`
}

// ChatMessage is a persistent chat entry scoped by sea.
type ChatMessage struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	SeaID     uuid.UUID `json:"sea_id" gorm:"type:uuid;index"`
	PlayerID  uuid.UUID `json:"player_id" gorm:"type:uuid;index"`
	Author    string    `json:"author"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
	// Vip : l'auteur est VIP (calculé à la lecture, pas en base).
	Vip bool `json:"vip,omitempty" gorm:"-"`
	// Avatar : template_id du capitaine choisi par l'auteur (calculé à la
	// lecture, pas en base).
	Avatar string `json:"avatar,omitempty" gorm:"-"`
}

// ShopGift : journal des packs de la boutique livrés (cadeaux et achats admin).
type ShopGift struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	FromID    uuid.UUID `json:"from_id" gorm:"type:uuid;index"`
	FromName  string    `json:"from_name"`
	ToID      uuid.UUID `json:"to_id" gorm:"type:uuid;index"`
	ToName    string    `json:"to_name"`
	PackID    string    `json:"pack_id" gorm:"size:64"`
	CreatedAt time.Time `json:"created_at"`
}

// Mail : un message de la messagerie en jeu (bouton « Messages » de la barre
// du bas). Un message appartient à son destinataire (PlayerID). Voir
// internal/mail pour l'envoi et le nettoyage.
type Mail struct {
	ID       uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	PlayerID uuid.UUID `json:"-" gorm:"type:uuid;index:idx_mail_player_created,priority:1"`
	// Category : onglet du message : "combat", "prive" ou "annonce".
	Category string `json:"category" gorm:"size:16"`
	// Kind : précision (pve, pvp_attack, pvp_defense, welcome, protection_end, admin).
	Kind     string     `json:"kind,omitempty" gorm:"size:32"`
	FromID   *uuid.UUID `json:"from_id,omitempty" gorm:"type:uuid"`
	FromName string     `json:"from_name"`
	Subject  string     `json:"subject"`
	Body     string     `json:"body"`
	// Report : rapport de combat complet (JSON), envoyé seulement à l'ouverture.
	Report    []byte    `json:"-" gorm:"column:report"`
	Read      bool      `json:"read" gorm:"default:false"`
	CreatedAt time.Time `json:"created_at" gorm:"index:idx_mail_player_created,priority:2"`
}

// ResourceNode represents a resource gathering point (STUB - no logic implemented)
type ResourceNode struct {
	ID           string       `json:"id"`
	Type         ResourceType `json:"type"`
	X            int          `json:"x"`
	Y            int          `json:"y"`
	Amount       float64      `json:"amount"`
	Regeneration float64      `json:"regeneration"`
	Richness     float64      `json:"richness"` // Quality/multiplier of the node
	// RatePerHour : débit de récolte à l'arrivée (base x richesse), avant le bonus de durée.
	RatePerHour float64 `json:"rate_per_hour,omitempty"`
}

// Player represents a user in the game
type Player struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primary_key;"`
	Username  string    `json:"username" gorm:"uniqueIndex"`
	Email     string    `json:"email"`
	Password  string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Role      string    `json:"role"`
	IsAdmin   bool      `json:"is_admin" gorm:"default:false"`
	// IsDev : accès au menu développeur (triches sur son propre compte), donné
	// par un admin depuis le F1. Aucun autre droit admin (handlers_dev_access.go).
	IsDev bool `json:"is_dev" gorm:"default:false"`

	// Profil (api/handlers_profile.go). UsernameChanged : le pseudo a déjà
	// été changé une fois (ensuite il est définitif). Avatar : template_id
	// d'un capitaine débloqué (vide = le premier capitaine obtenu).
	// IslandRenamedAt : dernier changement du nom de l'île (1 par 30 jours).
	UsernameChanged bool       `json:"username_changed" gorm:"default:false"`
	Avatar          string     `json:"avatar" gorm:"default:''"`
	IslandRenamedAt *time.Time `json:"island_renamed_at,omitempty"`

	// Unlocked Technologies (JSON Array of IDs)
	UnlockedTechsJSON []byte   `json:"-" gorm:"column:unlocked_techs"`
	UnlockedTechs     []string `json:"unlocked_techs" gorm:"-"`

	// Active Research
	ResearchingTechID            string    `json:"researching_tech_id" gorm:"default:''"`
	ResearchFinishTime           time.Time `json:"research_finish_time"`
	ResearchTotalDurationSeconds float64   `json:"current_research_total_duration_seconds" gorm:"default:0"` // Total duration in seconds (after bonuses)

	// Gacha Pity System
	PityLegendaryCount int `json:"pity_legendary_count" gorm:"default:0"` // Pulls since last legendary
	PityRareCount      int `json:"pity_rare_count" gorm:"default:0"`      // Pulls since last rare (optional)
	PityUltraCount     int `json:"pity_ultra_count" gorm:"default:0"`     // Pulls since last UL

	// Reset cooldown (anti-farm protection)
	LastResetAt *time.Time `json:"last_reset_at,omitempty" gorm:"column:last_reset_at"` // Nullable, tracks last reset time

	// Shard exchange daily cap (anti-abuse protection)
	DailyShardExchangeCount int    `json:"daily_shard_exchange_count" gorm:"default:0"` // Count of exchanges today
	DailyShardExchangeDay   string `json:"daily_shard_exchange_day" gorm:"default:''"`  // Format: YYYY-MM-DD

	// Rééquilibrage : protection débutant et tickets de gacha
	BeginnerProtectionForfeited bool   `json:"beginner_protection_forfeited" gorm:"default:false"` // Perdue si le joueur attaque un autre joueur
	LastDailyTicketDay          string `json:"last_daily_ticket_day" gorm:"default:''"`            // Dernier jour (AAAA-MM-JJ) où le ticket quotidien a été donné
	TownHallTicketsLevel        int    `json:"town_hall_tickets_level" gorm:"default:0"`           // Dernier niveau d'HdV récompensé en tickets

	// Social
	GuildTicket int        `json:"guild_ticket" gorm:"default:1"` // Guild creation tickets (1 per account)
	GuildID     *uuid.UUID `json:"guild_id,omitempty" gorm:"type:uuid;index"`

	// Reputation System
	Reputation int `json:"reputation" gorm:"default:0"` // Player reputation points (from fleet power + wins)

	// Quêtes de progression : compteurs d'événements (voir economy/quests.go).
	// Les autres objectifs se lisent directement dans l'état du joueur.
	QuestCaptainPulls     int     `json:"quest_captain_pulls" gorm:"default:0"`
	QuestMilitiaRecruited int     `json:"quest_militia_recruited" gorm:"default:0"`
	QuestFleetsSent       int     `json:"quest_fleets_sent" gorm:"default:0"`
	QuestFleetsStationed  int     `json:"quest_fleets_stationed" gorm:"default:0"`
	QuestChatMessages     int     `json:"quest_chat_messages" gorm:"default:0"`
	QuestHarvested        float64 `json:"quest_harvested" gorm:"default:0"`
	QuestSpeedupsUsed     int     `json:"quest_speedups_used" gorm:"default:0"`

	// Tutoriel d'introduction (economy/tutorial.go). TutorialStep : 0 = pas
	// encore commencé (compte d'avant le tuto : il reprend à l'étape qui
	// correspond à son île), sinon numéro de l'étape en cours (à partir de 1).
	TutorialStep int  `json:"tutorial_step" gorm:"default:0"`
	TutorialDone bool `json:"tutorial_done" gorm:"default:false"`

	// Récompenses de connexion (calendrier de 7 jours, configs/daily_rewards.json).
	// DailyRewardDay : cases déjà prises dans le cycle en cours (0 à 6) ;
	// DailyRewardLastDay : dernier jour (AAAA-MM-JJ, heure de Paris) réclamé.
	DailyRewardDay     int    `json:"daily_reward_day" gorm:"default:0"`
	DailyRewardLastDay string `json:"daily_reward_last_day" gorm:"default:''"`

	// Boutique (configs/shop.json) : abonnement VIP et passe de combat premium.
	VipUntil         *time.Time `json:"vip_until,omitempty"`
	PassPremiumUntil *time.Time `json:"pass_premium_until,omitempty"`

	Islands  []Island  `json:"islands,omitempty" gorm:"foreignKey:PlayerID"`
	Captains []Captain `json:"captains,omitempty" gorm:"foreignKey:PlayerID"`
}

func (p *Player) BeforeSave(tx *gorm.DB) (err error) {
	if p.UnlockedTechs != nil {
		data, err := json.Marshal(p.UnlockedTechs)
		if err != nil {
			return err
		}
		p.UnlockedTechsJSON = data
	}
	return nil
}

func (p *Player) AfterFind(tx *gorm.DB) (err error) {
	if len(p.UnlockedTechsJSON) > 0 {
		if err := json.Unmarshal(p.UnlockedTechsJSON, &p.UnlockedTechs); err != nil {
			return err
		}
	}
	if p.UnlockedTechs == nil {
		p.UnlockedTechs = []string{}
	}
	return nil
}

// Sea represents a game world instanced zone
type Sea struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primary_key;"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`

	Islands []Island `json:"islands,omitempty" gorm:"foreignKey:SeaID"`
}

// Island represents a player's base
type Island struct {
	ID       uuid.UUID `json:"id" gorm:"type:uuid;primary_key;"`
	PlayerID uuid.UUID `json:"player_id" gorm:"type:uuid;index"`
	Player   Player    `json:"player" gorm:"foreignKey:PlayerID"`
	SeaID    uuid.UUID `json:"sea_id" gorm:"type:uuid;index"`
	Name     string    `json:"name"`
	Level    int       `json:"level"`

	X int `json:"x"`
	Y int `json:"y"`

	ResourcesJSON []byte                   `json:"-" gorm:"column:resources"`
	Resources     map[ResourceType]float64 `json:"resources" gorm:"-"`
	StorageLimits map[ResourceType]float64 `json:"storage_limits" gorm:"-"`

	CrewJSON []byte           `json:"-" gorm:"column:crew"`
	Crew     map[UnitType]int `json:"militia_stock" gorm:"-"`

	Buildings []Building `json:"buildings,omitempty" gorm:"foreignKey:IslandID"`
	Fleets    []Fleet    `json:"fleets,omitempty" gorm:"foreignKey:IslandID"`
	Ships     []Ship     `json:"ships,omitempty" gorm:"foreignKey:IslandID"` // Initial pool (can be in fleet or unassigned)

	LastUpdated time.Time `json:"last_updated"`

	// Checkpoint throttling: tracks last time island was persisted from /status endpoint
	// Used to reduce DB writes: /status only saves island every 5 seconds max
	LastCheckpointSavedAt *time.Time `json:"-" gorm:"column:last_checkpoint_saved_at"`

	// PVP fields (STUB - no logic implemented)
	ProtectedUntil *time.Time `json:"protected_until,omitempty"`
	ActiveFleetID  *uuid.UUID `json:"active_fleet_id,omitempty" gorm:"type:uuid"`

	// Resource generation (transient, for UI - not persisted)
	ResourceGeneration      map[ResourceType]float64 `json:"resource_generation,omitempty" gorm:"-"`
	ResourceGenerationBase  map[ResourceType]float64 `json:"resource_generation_base,omitempty" gorm:"-"`
	ResourceGenerationBonus map[ResourceType]float64 `json:"resource_generation_bonus,omitempty" gorm:"-"`

	// Militia Recruitment fields
	MilitiaRecruiting      bool       `json:"militia_recruiting" gorm:"default:false"`
	MilitiaRecruitDoneAt   *time.Time `json:"militia_recruit_done_at,omitempty"`
	MilitiaRecruitWarriors int        `json:"militia_recruit_warriors" gorm:"default:0"`
	MilitiaRecruitArchers  int        `json:"militia_recruit_archers" gorm:"default:0"`
	MilitiaRecruitGunners  int        `json:"militia_recruit_gunners" gorm:"default:0"`
}

// Deposit adds a resource to the island, respecting storage limits.
// Returns the actual amount deposited.
func (i *Island) Deposit(res ResourceType, amount float64) float64 {
	if i.Resources == nil {
		i.Resources = make(map[ResourceType]float64)
	}

	current := i.Resources[res]
	limit, ok := i.StorageLimits[res]
	if !ok {
		// If no limit is defined (e.g. non-production resource or error),
		// we default to a safe-ish large number or just accept it?
		// Actually, in our SSOT, engine always populates StorageLimits.
		// Fallback to current if limit is missing to avoid unlimited growth.
		limit = 999999999
	}

	canAccept := limit - current
	if canAccept <= 0 {
		return 0
	}

	toAdd := amount
	if toAdd > canAccept {
		toAdd = canAccept
	}

	i.Resources[res] += toAdd
	return toAdd
}

// Fleet represents a group of ships
type Fleet struct {
	ID           uuid.UUID `json:"id" gorm:"type:uuid;primary_key;"`
	IslandID     uuid.UUID `json:"island_id" gorm:"type:uuid;index"`
	Island       Island    `json:"-" gorm:"foreignKey:IslandID"`
	Name         string    `json:"name"`
	Ships        []Ship    `json:"ships,omitempty" gorm:"foreignKey:FleetID"`
	MoraleCruise *int      `json:"morale_cruise,omitempty" gorm:"column:morale_cruise"` // Morale during cruise (0-100), NULL means uninitialized (defaults to 50)

	// Fleet lock (anti-exploit: prevents captain swap during engagement)
	LockedUntil *time.Time `json:"locked_until,omitempty" gorm:"column:locked_until"` // Nullable, locks fleet until this time

	// Flagship selection (deterministic and explicit)
	FlagshipShipID *uuid.UUID `json:"flagship_ship_id,omitempty" gorm:"type:uuid;index"` // Nullable, explicit flagship ship ID

	// Fleet state and movement
	State   FleetState `json:"state" gorm:"default:'Idle'"` // Idle, Moving, Stationed, Returning, Traveling_To_Attack, Returning_From_Attack, SeaStationed
	FreeNav bool       `json:"free_nav" gorm:"default:false"`
	TargetX *int       `json:"target_x,omitempty"`
	TargetY *int       `json:"target_y,omitempty"`

	// Zone où navigue la flotte : "" = la mer de son île, ZoneOcean = l'océan
	// primordial partagé par toutes les mers. Les coordonnées des navires sont
	// celles de cette zone (chaque mer et l'océan ont leur propre carte).
	Zone string `json:"zone,omitempty" gorm:"default:''"`
	// GateTransit : la flotte file vers le passage de sa zone pour le franchir.
	GateTransit bool `json:"gate_transit,omitempty" gorm:"default:false"`

	// PvP Interception Tracking
	ChasingFleetID          *uuid.UUID `json:"chasing_fleet_id,omitempty" gorm:"type:uuid;index"`
	ChasedByFleetID         *uuid.UUID `json:"chased_by_fleet_id,omitempty" gorm:"type:uuid;index"`
	InterceptStartedAt      *time.Time `json:"intercept_started_at,omitempty" gorm:"column:intercept_started_at"`
	InterceptTargetPlayerID *uuid.UUID `json:"intercept_target_player_id,omitempty" gorm:"type:uuid;index"`

	// PVP fields (STUB - no logic implemented)
	TargetIslandID *uuid.UUID               `json:"target_island_id,omitempty" gorm:"type:uuid"`
	TargetPveID    *uuid.UUID               `json:"target_pve_id,omitempty" gorm:"type:uuid"` // Track specific NPC target (Phase K)
	AttackLootJSON []byte                   `json:"-" gorm:"column:attack_loot"`
	AttackLoot     map[ResourceType]float64 `json:"attack_loot,omitempty" gorm:"-"`

	// Dernier combat de la flotte (JSON dto.FleetCombatReportDTO), pour
	// afficher victoire/défaite au joueur.
	LastCombatJSON []byte `json:"-" gorm:"column:last_combat"`

	// Chargement accepté pour le butin : 100 (léger), 125 ou 150 % de la cale.
	// Au-delà de 100 %, la flotte est ralentie (economy.OverloadSpeedFactor).
	LoadPct int `json:"load_pct" gorm:"default:100"`

	// Stationing fields (STUB - no logic implemented)
	// Cargo Inventory (New System)
	CargoJSON []byte                   `json:"-" gorm:"column:cargo"`
	Cargo     map[ResourceType]float64 `json:"cargo" gorm:"-"`

	// Transient Capacity Fields (Computed in AfterFind)
	CargoCapacity float64 `json:"cargo_capacity" gorm:"-"`
	CargoUsed     float64 `json:"cargo_used" gorm:"-"`
	CargoFree     float64 `json:"cargo_free" gorm:"-"`

	// Stationing fields (DEPRECATED - Use Cargo instead, kept for migration)
	StationedAt     *time.Time `json:"stationed_at,omitempty"`
	StationedNodeID *string    `json:"stationed_node_id,omitempty"`
	StoredAmount    float64    `json:"stored_amount" gorm:"default:0"`    // DEPRECATED
	StoredResource  string     `json:"stored_resource" gorm:"default:''"` // DEPRECATED

	// Richesse du nœud de ressources visé (multiplicateur de récolte, 0 = 1,0)
	NodeRichness float64 `json:"node_richness" gorm:"default:0"`
}

// Fleet hooks for JSON serialization
// Fleet hooks for JSON serialization
func (f *Fleet) BeforeSave(tx *gorm.DB) (err error) {
	if f.AttackLoot != nil {
		data, err := json.Marshal(f.AttackLoot)
		if err != nil {
			return err
		}
		f.AttackLootJSON = data
	}
	// Serialize Cargo
	if f.Cargo != nil {
		data, err := json.Marshal(f.Cargo)
		if err != nil {
			return err
		}
		f.CargoJSON = data
	}
	return nil
}

func (f *Fleet) AfterFind(tx *gorm.DB) (err error) {
	// Deserialize AttackLoot
	if len(f.AttackLootJSON) > 0 {
		if err := json.Unmarshal(f.AttackLootJSON, &f.AttackLoot); err != nil {
			return err
		}
	}
	if f.AttackLoot == nil {
		f.AttackLoot = make(map[ResourceType]float64)
	}

	// Deserialize Cargo
	if len(f.CargoJSON) > 0 {
		if err := json.Unmarshal(f.CargoJSON, &f.Cargo); err != nil {
			return err
		}
	}
	if f.Cargo == nil {
		f.Cargo = make(map[ResourceType]float64)
	}

	// Runtime Migration: Move StoredAmount to Cargo if present
	if f.StoredAmount > 0 && f.StoredResource != "" {
		resType := ResourceType(f.StoredResource)
		f.Cargo[resType] += f.StoredAmount

		// Mark legacy fields as empty in struct (will be persisted on next save)
		// We do NOT save immediately here to avoid write amplification on every read
		f.StoredAmount = 0
		f.StoredResource = ""
	}

	return nil
}

// CargoLoaded returns the total amount of resources currently in cargo.
func (f *Fleet) CargoLoaded() float64 {
	used := 0.0
	if f.Cargo != nil {
		for _, amount := range f.Cargo {
			used += amount
		}
	}
	return used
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

// IsAtSea returns true if the fleet is not docked/idle at island
func (f *Fleet) IsAtSea() bool {
	return f.State != FleetStateIdle && f.State != FleetStateStationed
}

// ConsumesRum returns true if the fleet consumes rum in this state
func (f *Fleet) ConsumesRum() bool {
	// Moving, Returning, PvP Travel, Chasing_PvE, SeaStationed consume rum
	return f.IsMoving() || f.State == FleetStateSeaStationed
}

// BlocksOrders returns true if the fleet cannot accept new manual orders
func (f *Fleet) BlocksOrders() bool {
	// Cannot change orders if Chasing? Or if Traveling to Attack (Locked flow)?
	// Assuming Attack Flows blocks orders.
	// Chasing PvE usually allows user to Cancel? (User said "Chasing_PvE -> Returning OK")
	// So Chasing does NOT strictly block, but might need "Cancel" command explicitly.
	// Traveling_To_Attack IS locked.
	return f.State == FleetStateTravelingToAttack ||
		f.State == FleetStateReturningFromAttack
}

// CanTransitionTo checks if a state transition is valid (SSOT Guard)
func (f *Fleet) CanTransitionTo(next FleetState) bool {
	current := f.State

	// Identity is always OK (no-op)
	if current == next {
		return true
	}

	switch current {
	case FleetStateIdle:
		// Idle can go anywhere except Returning (makes no sense to return if idle)
		// But maybe ReturningFromAttack if setting up for anim?
		return true

	case FleetStateMoving:
		// Can stop (Idle), Arrive (Idle/Stationed?), Return, Chase?
		return true

	case FleetStateStationed:
		// Can only go to Moving (if valid order) or Idle (Recall)
		// User rule: "Stationed -> Moving OK"
		// Stationed -> Idle matches "Recall" (instant in V1?) or "Recall" triggers Return?
		// Usually Stationed -> Moving (Recall trip)
		return next == FleetStateMoving || next == FleetStateIdle

	case FleetStateChasingPvE, FleetStateChasingPvP:
		// Can match "Returning" (Abort/Lost)
		// Can match "Idle" (Cancel immediate?)
		// Can match "Moving" (Redirect?)
		// Can match "SeaStationed" (FreeNav fallback)
		return true

	case FleetStateTravelingToAttack:
		// LOCKED state. Can only go to Returning_From_Attack (Result) or Idle (Reset/Bug)
		return next == FleetStateReturningFromAttack || next == FleetStateIdle

	case FleetStateReturningFromAttack:
		// Can only go to Idle (Arrival)
		return next == FleetStateIdle

	case FleetStateSeaStationed:
		// Can go back to Moving (FreeNav order)
		return next == FleetStateMoving || next == FleetStateIdle
	}

	return true
}

// Building represents a structure on an island
type Building struct {
	ID           uuid.UUID `json:"id" gorm:"type:uuid;primary_key;"`
	IslandID     uuid.UUID `json:"island_id" gorm:"type:uuid;index"`
	Type         string    `json:"type"`
	Level        int       `json:"level"`
	X            float64   `json:"x"`
	Y            float64   `json:"y"`
	Constructing bool      `json:"constructing"`
	FinishTime   time.Time `json:"finish_time"`
	// Boost de production (objet du Sac) : +BoostPercent % jusqu'à BoostUntil.
	BoostUntil   *time.Time `json:"boost_until,omitempty"`
	BoostPercent float64    `json:"boost_percent,omitempty" gorm:"default:0"`
}

func (i *Island) BeforeSave(tx *gorm.DB) (err error) {
	if i.Resources != nil {
		data, err := json.Marshal(i.Resources)
		if err != nil {
			return err
		}
		i.ResourcesJSON = data
	}
	if i.Crew != nil {
		data, err := json.Marshal(i.Crew)
		if err != nil {
			return err
		}
		i.CrewJSON = data
	}
	return nil
}

func (i *Island) AfterFind(tx *gorm.DB) (err error) {
	if len(i.ResourcesJSON) > 0 {
		if err := json.Unmarshal(i.ResourcesJSON, &i.Resources); err != nil {
			return err
		}
	} else {
		i.Resources = make(map[ResourceType]float64)
	}

	if len(i.CrewJSON) > 0 {
		if err := json.Unmarshal(i.CrewJSON, &i.Crew); err != nil {
			return err
		}
	} else {
		i.Crew = make(map[UnitType]int)
	}

	return nil
}

// --- Naval & Combat Models ---

type UnitType string

const (
	Warrior UnitType = "warrior"
	Archer  UnitType = "archer"
	Gunner  UnitType = "gunner"
)

// CaptainRarity represents the rarity level of a captain
type CaptainRarity string

const (
	RarityCommon    CaptainRarity = "common"
	RarityUncommon  CaptainRarity = "uncommon" // peu commun : par montée seulement
	RarityRare      CaptainRarity = "rare"
	RarityEpic      CaptainRarity = "epic" // épique : par montée seulement
	RarityLegendary CaptainRarity = "legendary"
	RarityUltra     CaptainRarity = "ultra" // UL : ultra rare
	RarityLR        CaptainRarity = "lr"    // LR : par montée seulement
)

// Captain represents a ship captain owned by a player
type Captain struct {
	ID         uuid.UUID     `json:"id" gorm:"type:uuid;primary_key;"`
	PlayerID   uuid.UUID     `json:"player_id" gorm:"type:uuid;index"`
	TemplateID string        `json:"template_id"` // e.g. "black_gale", "red_isabella"
	Name       string        `json:"name"`
	Rarity     CaptainRarity `json:"rarity"` // rareté actuelle (common ... lr), voir economy.RarityLadder
	Level      int           `json:"level" gorm:"default:1"`
	XP         int           `json:"xp" gorm:"default:0"`
	Stars      int           `json:"stars" gorm:"default:0"` // 0-based, max depends on rarity
	// AscStars : demi-étoiles de couleur gagnées dans la rareté actuelle
	// quand le capitaine est monté au-dessus de sa rareté d'origine (0..10).
	// Ses 5 étoiles jaunes (Stars) restent ; les demi-étoiles les remplacent
	// à l'affichage. Remis à 0 à chaque montée de rareté.
	AscStars       int        `json:"asc_stars" gorm:"default:0"`
	SkillID        string     `json:"skill_id"`                                            // identifier for the main skill
	AssignedShipID *uuid.UUID `json:"assigned_ship_id" gorm:"type:uuid;index"`             // nullable, indexed
	InjuredUntil   *time.Time `json:"injured_until,omitempty" gorm:"column:injured_until"` // Nullable, captain injury until this time
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	// Equipment : pièces portées, emplacement -> id d'objet (configs/items.json).
	// Lecture seule pour GORM : on ne l'écrit que par un UPDATE dédié
	// (api/handlers_equipment.go), pour qu'un Save d'un autre handler ne
	// puisse jamais effacer ou dupliquer une pièce.
	Equipment map[string]string `json:"equipment,omitempty" gorm:"column:equipment;type:text;serializer:json;<-:false"`

	// Seconds : capitaines des autres navires de la flotte quand ce capitaine
	// commande le navire amiral. Rempli par economy.FleetCaptain, jamais
	// enregistré ni envoyé au client. Ils ajoutent 50 % de leurs effets.
	Seconds []Captain `json:"-" gorm:"-"`
}

// CaptainShardWallet stores shards per player per captain template
type CaptainShardWallet struct {
	ID         uuid.UUID `json:"id" gorm:"type:uuid;primary_key;"`
	PlayerID   uuid.UUID `json:"player_id" gorm:"type:uuid;uniqueIndex:idx_player_template"`
	TemplateID string    `json:"template_id" gorm:"uniqueIndex:idx_player_template"`
	Shards     int       `json:"shards" gorm:"default:0"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Ship struct {
	ID       uuid.UUID  `json:"id" gorm:"type:uuid;primary_key;"`
	PlayerID uuid.UUID  `json:"player_id" gorm:"type:uuid;index"`
	IslandID uuid.UUID  `json:"island_id" gorm:"type:uuid;index"`
	FleetID  *uuid.UUID `json:"fleet_id" gorm:"type:uuid;index"`

	Name string `json:"name"`
	Type string `json:"type"`

	Health    float64 `json:"health"`
	MaxHealth float64 `json:"max_health"`

	State string  `json:"state"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`

	FinishTime time.Time `json:"finish_time"` // For construction/repair

	CaptainID *uuid.UUID `json:"captain_id" gorm:"type:uuid;index"`

	// HangarGuildID : guilde dont le hangar garde ce navire (State =
	// ShipStateGuildHangar). Le navire reste au joueur ; nil = sur son île.
	HangarGuildID *uuid.UUID `json:"hangar_guild_id,omitempty" gorm:"type:uuid;index"`

	// Militia composition per ship (for RPS combat system)
	MilitiaWarriors int `json:"militia_warriors" gorm:"default:0"`
	MilitiaArchers  int `json:"militia_archers" gorm:"default:0"`
	MilitiaGunners  int `json:"militia_gunners" gorm:"default:0"`
	MilitiaCapacity int `json:"militia_capacity" gorm:"default:50"`

	// Legacy crew map (kept for backward compatibility, but RPS uses MilitiaWarriors/Archers/Gunners)
	CrewJSON []byte           `json:"-" gorm:"column:crew"`
	Crew     map[UnitType]int `json:"-" gorm:"-"`
}

// ShipStateGuildHangar : navire déposé au hangar de sa guilde (hors île,
// hors flotte, ne compte pas dans la limite de navires de l'île).
const ShipStateGuildHangar = "GuildHangar"

func (s *Ship) BeforeSave(tx *gorm.DB) (err error) {
	if s.Crew != nil {
		data, err := json.Marshal(s.Crew)
		if err != nil {
			return err
		}
		s.CrewJSON = data
	}
	return nil
}

func (s *Ship) AfterFind(tx *gorm.DB) (err error) {
	if len(s.CrewJSON) > 0 {
		return json.Unmarshal(s.CrewJSON, &s.Crew)
	}
	if s.Crew == nil {
		s.Crew = make(map[UnitType]int)
	}
	return nil
}

// PvPInterceptCooldown tracks anti-harassment cooldowns between players
type PvPInterceptCooldown struct {
	ID               uint      `gorm:"primaryKey"`
	AttackerPlayerID uuid.UUID `gorm:"type:uuid;index:idx_attacker_target,unique"`
	TargetPlayerID   uuid.UUID `gorm:"type:uuid;index:idx_attacker_target,unique"`
	BlockedUntil     time.Time
}

func (PvPInterceptCooldown) TableName() string {
	return "pvp_intercept_cooldowns"
}

// Friend : un lien d'amitié. Depuis les vraies invitations, une amitié est
// toujours mutuelle : deux lignes (A→B et B→A), créées ensemble quand B
// accepte l'invitation de A, et supprimées ensemble.
type Friend struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	PlayerID  uuid.UUID `json:"player_id" gorm:"type:uuid;index:idx_friends_unique,unique"`
	FriendID  uuid.UUID `json:"friend_id" gorm:"type:uuid;index:idx_friends_unique,unique"`
	CreatedAt time.Time `json:"created_at"`
}

func (Friend) TableName() string {
	return "friends"
}

// Guild represents a player-created guild
type Guild struct {
	ID      uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	Name    string    `json:"name" gorm:"uniqueIndex"`
	OwnerID uuid.UUID `json:"owner_id" gorm:"type:uuid;index"` // le chef actuel
	// FounderID : qui a fondé la guilde (et dépensé son ticket). Le ticket
	// lui est rendu si la guilde est dissoute.
	FounderID *uuid.UUID `json:"founder_id,omitempty" gorm:"type:uuid"`
	// Open : guilde ouverte (on rejoint directement) ou sur demande.
	Open      bool      `json:"open" gorm:"default:false"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Guild) TableName() string {
	return "guilds"
}

// GuildMember tracks membership in guilds with join date
type GuildMember struct {
	GuildID  uuid.UUID `json:"guild_id" gorm:"type:uuid;primaryKey;index"`
	PlayerID uuid.UUID `json:"player_id" gorm:"type:uuid;primaryKey;index"`
	// Role : "officier" ou vide (matelot). Le chef est Guild.OwnerID.
	Role     string    `json:"role" gorm:"size:16;default:''"`
	JoinedAt time.Time `json:"joined_at"`
}

func (GuildMember) TableName() string {
	return "guild_members"
}

// FriendRequest : une invitation d'ami en attente (From invite To).
// DeclinedAt est rempli quand To refuse : la ligne reste 24 h pour empêcher
// From de renvoyer l'invitation en boucle.
type FriendRequest struct {
	ID         uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	FromID     uuid.UUID  `json:"from_id" gorm:"type:uuid;index:idx_friend_req_pair,unique,priority:1"`
	ToID       uuid.UUID  `json:"to_id" gorm:"type:uuid;index:idx_friend_req_pair,unique,priority:2;index"`
	CreatedAt  time.Time  `json:"created_at"`
	DeclinedAt *time.Time `json:"declined_at,omitempty"`
}

func (FriendRequest) TableName() string {
	return "friend_requests"
}

// GuildInvite : un lien en attente entre une guilde et un joueur.
//   - Kind "invite"  : la guilde (chef ou officier ByID) invite le joueur ;
//   - Kind "request" : le joueur demande à rejoindre la guilde.
//
// Comme pour les amis, DeclinedAt garde un refus 24 h contre le spam.
type GuildInvite struct {
	ID         uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	GuildID    uuid.UUID  `json:"guild_id" gorm:"type:uuid;index:idx_guild_invite_pair,unique,priority:1"`
	PlayerID   uuid.UUID  `json:"player_id" gorm:"type:uuid;index:idx_guild_invite_pair,unique,priority:2;index"`
	Kind       string     `json:"kind" gorm:"size:16"`
	ByID       *uuid.UUID `json:"by_id,omitempty" gorm:"type:uuid"`
	CreatedAt  time.Time  `json:"created_at"`
	DeclinedAt *time.Time `json:"declined_at,omitempty"`
}

func (GuildInvite) TableName() string {
	return "guild_invites"
}

// PlayerQuestClaim : une quête dont le joueur a réclamé la récompense.
// La clé primaire (joueur, quête) empêche de réclamer deux fois.
type PlayerQuestClaim struct {
	PlayerID  uuid.UUID `json:"player_id" gorm:"type:uuid;primaryKey"`
	QuestID   string    `json:"quest_id" gorm:"primaryKey"`
	ClaimedAt time.Time `json:"claimed_at"`
	// CratesGranted : les caisses de ressources de la quête ont été données
	// (à la réclamation, ou par le rattrapage au démarrage du serveur).
	CratesGranted bool `json:"crates_granted" gorm:"not null;default:false"`
}

func (PlayerQuestClaim) TableName() string {
	return "player_quest_claims"
}

// PlayerCounter : compteur d'événements d'un joueur pour les quêtes (fusions,
// duels gagnés, chargements de rhum…). Les plus anciens compteurs sont des
// colonnes quest_* de players ; les nouveaux vont ici, un par ligne.
type PlayerCounter struct {
	PlayerID uuid.UUID `json:"player_id" gorm:"type:uuid;primaryKey"`
	Counter  string    `json:"counter" gorm:"primaryKey"`
	Value    float64   `json:"value" gorm:"not null;default:0"`
}

func (PlayerCounter) TableName() string {
	return "player_counters"
}

// PlayerPeriodCounter : un compteur d'événements sur une période (quêtes du
// jour et de la semaine). Period = "d:AAAA-MM-JJ" ou "w:<lundi>".
type PlayerPeriodCounter struct {
	PlayerID uuid.UUID `json:"player_id" gorm:"type:uuid;primaryKey"`
	Period   string    `json:"period" gorm:"primaryKey"`
	Counter  string    `json:"counter" gorm:"primaryKey"`
	Value    float64   `json:"value" gorm:"not null;default:0"`
}

func (PlayerPeriodCounter) TableName() string {
	return "player_period_counters"
}

// PlayerDailyPicks : les quêtes du jour tirées pour un joueur (tirées une
// fois, à la première ouverture du jour, pour qu'elles ne changent pas si son
// Hôtel de Ville monte dans la journée). HarvestBase : récolte totale du
// joueur à ce moment (la récolte du jour se compte à partir de là).
type PlayerDailyPicks struct {
	PlayerID    uuid.UUID `json:"player_id" gorm:"type:uuid;primaryKey"`
	Day         string    `json:"day" gorm:"primaryKey"`
	Quests      []string  `json:"quests" gorm:"type:text;serializer:json"`
	HarvestBase float64   `json:"harvest_base"`
}

func (PlayerDailyPicks) TableName() string {
	return "player_daily_picks"
}

// PlayerPeriodClaim : une récompense prise sur une période (coffre
// d'activité « chest:40 » d'un jour, quête de la semaine « weekly:id »).
type PlayerPeriodClaim struct {
	PlayerID  uuid.UUID `json:"player_id" gorm:"type:uuid;primaryKey"`
	Period    string    `json:"period" gorm:"primaryKey"`
	ClaimID   string    `json:"claim_id" gorm:"primaryKey"`
	ClaimedAt time.Time `json:"claimed_at"`
}

func (PlayerPeriodClaim) TableName() string {
	return "player_period_claims"
}

// PvEVictory records a player's victory against a PvE target (monster/NPC)
type PvEVictory struct {
	ID             uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	PlayerID       uuid.UUID `json:"player_id" gorm:"type:uuid;index"`
	Tier           int       `json:"tier"` // 1, 2, or 3 - determines reputation gain
	ReputationGain int       `json:"reputation_gain" gorm:"default:0"`
	CreatedAt      time.Time `json:"created_at"`
}

func (PvEVictory) TableName() string {
	return "pve_victories"
}

// PvPVictory records a player's victory against another player
type PvPVictory struct {
	ID              uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	WinnerID        uuid.UUID `json:"winner_id" gorm:"type:uuid;index"`
	LoserID         uuid.UUID `json:"loser_id" gorm:"type:uuid;index"`
	WinnerRepGain   int       `json:"winner_rep_gain" gorm:"default:0"`
	LoserRepLoss    int       `json:"loser_rep_loss" gorm:"default:0"`
	WinnerRepBefore int       `json:"winner_rep_before" gorm:"default:0"` // For tracking progression
	LoserRepBefore  int       `json:"loser_rep_before" gorm:"default:0"`
	CreatedAt       time.Time `json:"created_at"`
}

func (PvPVictory) TableName() string {
	return "pvp_victories"
}

// PlayerItem : objets du Sac (inventaire) d'un joueur. Le catalogue est dans
// configs/items.json ; ici on ne garde que la quantité possédée.
type PlayerItem struct {
	PlayerID uuid.UUID `json:"player_id" gorm:"type:uuid;primaryKey"`
	ItemID   string    `json:"item_id" gorm:"primaryKey"`
	Qty      int       `json:"qty" gorm:"default:0"`
}

func (PlayerItem) TableName() string {
	return "player_items"
}
