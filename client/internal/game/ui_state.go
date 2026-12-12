package game

import (
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
)

// ui_state.go contains all UI-related state variables and types.
// This file was extracted from main.go during Phase 1 refactoring to reduce file size.
// No logic or behavior changes were made - only code organization.

// GameState represents the current state of the game (login, playing, world map, etc.)
type GameState int

const (
	StateLogin GameState = iota
	StatePlaying
	StateWorldMap
)

// UIState contains all UI-related state variables for the game.
// This includes login form state, menu visibility flags, hover states, scroll positions, etc.
type UIState struct {
	Username     string
	Password     string
	IsTypingUser bool
	IsTypingPass bool
	// Inscription : mot de passe retapé, pour éviter les fautes de frappe.
	PasswordConfirm string
	IsTypingConfirm bool
	LoginError      string
	CaretTimer      int
	RememberMe      bool
	// SavedUser / SavedToken : session gardée par « Se souvenir de moi ». Tant
	// que le pseudo n'a pas changé et que le mot de passe est vide, « SET SAIL »
	// reprend cette session sans redemander le mot de passe.
	SavedUser       string
	SavedToken      string
	LoginBusy       bool // une connexion est en cours (évite les doubles envois)
	HoverButton     bool
	IsRegisterMode  bool // Toggles between Login and Register mode
	RegisterError   string
	RegisterSuccess bool

	ShowTechUI       bool
	ShowShipyard     bool
	ShipyardDebounce int

	ShipyardTab     int
	ShipyardScrollY float64

	HoverBuildButton    bool
	BuildButtonScale    float64 // For click animation
	ShowConstruction    bool
	ConstructionScrollY float64

	ShowFleetUI          bool
	HoverFleetButton     bool
	FleetButtonScale     float64 // For click animation
	SelectedFleetID      string  // Selected fleet ID for details panel
	LastLogFleetID       string  // For debug logging dedup of Fleet UI
	FleetListScroll      float64 // Scroll position for fleet list
	FleetDetailsScroll   float64 // Défilement de la fiche (navires + cargaison)
	FleetDetailsContentH float64 // Hauteur de la fiche, pour limiter le défilement
	FleetMessage         string  // Résultat de la dernière action du menu flotte
	FleetMessageErr      bool
	// Réparation payante d'une flotte : 1er clic = prix, 2e clic = confirmer.
	RepairQuoteFleet string
	RepairQuote      string
	RepairQuoteAt    time.Time
	FleetBusy        bool // Une action du menu flotte est en cours

	// Choix d'un navire du port pour une flotte (ajouter ou remplacer)
	ShowShipPicker       bool
	ShipPickerFleetID    uuid.UUID
	ShipPickerReplaceID  *uuid.UUID // nil = ajouter
	ShipPickerScroll     float64
	FleetCaptainsLoading bool

	// Cargo Transfer UI
	TransferSelectedResource string  // "wood", "stone", "gold", "rum"
	TransferAmount           float64 // Amount to transfer
	TransferMessage          string  // Feedback message
	TransferInputActive      bool    // Is the amount input focused?
	TransferInputString      string  // The string being typed

	HoverSeaButton         bool
	SeaButtonScale         float64 // For click animation
	ShowCaptainModal       bool
	SelectedShipForCaptain string  // Ship ID for which we're selecting a captain
	CaptainModalScroll     float64 // Scroll position for captain selection modal

	// Crew assignment modal
	ShowCrewModal       bool
	SelectedShipForCrew string // Ship ID for which we're assigning crew
	CrewModalWarriors   int    // Slider value for warriors
	CrewModalArchers    int    // Slider value for archers
	CrewModalGunners    int    // Slider value for gunners
	CrewModalBusy       bool   // Busy state while calling API
	CrewModalError      string // Error message from server
	// Drag tracking for sliders
	DraggingCrewWarrior bool // True when dragging warrior slider
	DraggingCrewArcher  bool // True when dragging archer slider
	DraggingCrewGunner  bool // True when dragging gunner slider

	// Dev Engagement Test
	DevEngageResult     *domain.EngagementResult
	DevEngageError      string
	DevEngageBusy       bool
	DevEngageSelectedA  int     // Index in fleets array
	DevEngageSelectedB  int     // Index in fleets array
	DevMenuFleetsLogged bool    // Flag to log fleets only once when DevMenu opens
	DevLogScrollY       float64 // Scroll position for dev menu logs (vertical)
	DevLogScrollX       float64 // Scroll position for dev menu logs (horizontal)

	// Auto-Updater
	ShowUpdateModal  bool
	UpdateInfo       UpdateInfo
	UpdateProgress   float64 // 0 à 1 pendant le téléchargement
	UpdateError      string
	UpdateVersion    string
	HoverUpdateBtn   bool
	UpdateInProgress bool

	// Tavern UI
	ShowTavernUI     bool               // Show dedicated Tavern/Gacha modal
	TavernLastResult string             // Last summon result message
	TavernResults    []TavernResultLine // Résultats détaillés du dernier recrutement
	TavernReveal     *gachaReveal       // Animation de révélation en cours (nil = aucune)
	TavernBusy       bool               // Busy state while calling API
	TavernError      string             // Error message from server

	// Militia UI
	ShowMilitiaUI   bool   // Show dedicated Militia recruitment modal
	MilitiaBusy     bool   // Busy state while calling API
	MilitiaError    string // Error message from server
	MilitiaWarriors int    // Slider value for warriors
	MilitiaArchers  int    // Slider value for archers
	MilitiaGunners  int    // Slider value for gunners
	// Drag tracking for Milice sliders
	DraggingMilitiaWarrior bool // True when dragging warrior slider
	DraggingMilitiaArcher  bool // True when dragging archer slider
	DraggingMilitiaGunner  bool // True when dragging gunner slider

	// Dev Tools
	LocalizationMode bool    // Localization mode: hide DevMenu, show coords overlay
	DevActionBusy    bool    // Busy state while executing dev action and refreshing status
	DevSimTier       int     // Selected enemy tier for combat simulator (default 1)
	DevMenuScroll    float64 // défilement du corps du menu dev (F1)
	// Remise à niveau des technos (menu dev, dev_tech_rollback_ui.go)
	DevTechView       bool
	DevTechUser       string
	DevTechFocus      bool
	DevTechResult     *client.TechRollbackResult
	DevTechPreviewFor string // pseudo de l'aperçu affiché (Appliquer n'est possible que pour lui)
	DevTechError      string

	// Captain UI
	ShowCaptainUI       bool       // Show Captain roster/encyclopedia UI
	CaptainUISelectedID *uuid.UUID // Selected captain ID for details panel
	CaptainUIScroll     float64    // Scroll position for captain list
	CaptainDetailScroll float64    // défilement de la fiche (colonne de droite)
	CaptainUIError      string     // Error message from API
	CaptainUIBusy       bool       // Busy state while loading captains
	HoverCaptainButton  bool       // Hover state for Captain button
	CaptainButtonScale  float64    // Scale animation for Captain button click
	CaptainUITab        string     // Current tab: "list", "upgrade" or "equip"
	// Onglet Équipement : emplacement choisi (liste des pièces), défilement
	// de cette liste, requête en cours.
	CaptainEquipSlot   string
	CaptainEquipScroll float64
	CaptainEquipBusy   bool

	// Social UI
	ShowSocialUI      bool
	HoverSocialButton bool
	SocialButtonScale float64

	// Prerequisites Modal
	ShowPrereqModal     bool                 // Show prerequisites modal
	PrereqModalTitle    string               // Modal title
	PrereqModalSubtitle string               // Optional subtitle
	PrereqModalReqs     []domain.Requirement // List of missing requirements
	PrereqModalScroll   float64              // Scroll position for requirements list
	PrereqModalTechID   string               // Techno à rechercher (bouton « Aller à l'Académie »)

	// PVE UI
	// Infirmary UI
	ShowInfirmaryUI  bool    // Show Infirmary modal
	InfirmaryScrollY float64 // Scroll position for captain list

	// Océan primordial (ocean_ui.go)
	OceanView        bool              // true : on regarde l'océan, pas sa mer
	Ocean            *domain.OceanInfo // portes des mers (GET /ocean)
	OceanBusy        bool
	OceanLoadedAt    time.Time
	OceanActiveZone  string // zone de la flotte active à l'image précédente
	OceanActiveFleet string // flotte active à l'image précédente

	// PvP UI
	PvpTargets      []domain.PveTarget // PvP Targets (reusing PveTarget struct)
	PvpTargetsMutex sync.RWMutex       // protège PvpTargets (fusion des réponses, glissement)
	PvpTargetsBusy  bool
	PvpTargetsError string
	HoverPvpTarget  string // Hovered target ID
	// Flottes des autres joueurs relues en direct (sea_players_sync.go).
	SeaFleetsBusy        bool
	SeaFleetsAt          time.Time // dernière demande /sea/fleets
	SeaFleetsLoaded      bool      // au moins une réponse /sea/fleets reçue pour la vue actuelle
	SeaFleetsUnsupported bool      // serveur sans /sea/fleets : on relit /pvp/targets
	PvpIslandsAt         time.Time // dernière demande /pvp/targets

	// PvP Menu State
	ShowPvpUI          bool                 // Show PvP target selection modal
	PvpSelectedTarget  *domain.PveTarget    // Currently selected target for attack
	PvpSelectedFleetID string               // Fleet ID selected for attack
	SeaFleetID         string               // flotte qui reçoit les ordres en mer (fleet_dispatch.go)
	ShowPvpFleetSelect bool                 // Show fleet selection dialog
	ShowPvpConfirm     bool                 // Show final confirmation dialog
	LoadChoice         int                  // chargement choisi à l'envoi : 100, 125 ou 150
	PvpAttackBusy      bool                 // Attack in progress
	PvpAttackError     string               // Error from attack
	PvpCombatResult    *domain.CombatResult // Combat result to display
	PvpLoot            map[string]float64   // Loot gained from attack
	ShowPvpResultUI    bool                 // Show PvP combat result
	PvpResultScroll    float64              // Scroll position for result UI

	// PvP Interception State
	ShowInterceptConfirm     bool
	InterceptTargetFleetID   string
	InterceptAttackerFleetID string
	InterceptBusy            bool
	InterceptError           string
	InterceptTargetName      string // Target fleet name
	InterceptAttackerName    string // Attacker fleet name

	PveChases          map[string]string         // flotte -> cible PvE poursuivie (cibles partagées)
	PveTargetsMutex    sync.RWMutex              // Protects PveTargets map/slice
	PveTargets         []domain.PveTarget        // Cached PVE targets
	PveTargetsBusy     bool                      // Loading targets
	PveTargetsError    string                    // Error loading targets
	PveEngageBusy      bool                      // Engaging target
	PveEngageError     string                    // Error engaging
	PveEngageErrorCode string                    // Error code from server (reason_code)
	ShowPveEngageError bool                      // Show engagement error modal
	PveCombatResult    *domain.CombatResult      // Combat result to display
	ShowPveResultUI    bool                      // Show combat result UI
	PveResultScroll    float64                   // Scroll position for result UI
	PveResultReport    *domain.FleetCombatReport // rapport complet (butin, pertes) pour la bannière
	PveResultDetail    bool                      // false : bannière ; true : rapport détaillé
	HoverPveTarget     string                    // Hovered target ID

	// Chat Overlay
	ShowChat          bool    // Chat panel target visibility
	ChatMinimized     bool    // Collapsed panel to avoid blocking view
	ChatInput         string  // Current input text
	ChatInputFocus    bool    // Capture keyboard for chat
	ChatSlideProgress float64 // 0 hidden, 1 fully visible
	ChatSlideTarget   float64 // Target slide value controlled by toggle

	// PvE Chase Confirm Modal
	ShowPveConfirmModal  bool               // Show confirmations before chase
	PveConfirmTargetID   string             // Target to chase
	PveConfirmTargetName string             // Name of target
	PveConfirmTier       int                // Tier of target
	PveConfirmFleetID    string             // Fleet to use
	PveConfirmFleetName  string             // Name of fleet
	PveConfirmBoss       bool               // la cible est le boss de l'événement (boss_ui.go)
	PveBossReport        *domain.BossReport // rapport d'attaque du boss dans « Résultat du combat »

	// Déplacement libre : repère posé sur l'eau + bouton « Naviguer ici »
	ShowSeaNavMarker      bool
	NavFreeConfirmTargetX int
	NavFreeConfirmTargetY int
	NavFreeConfirmType    string // "retarget", "stop_chasing"
	SeaPressOnMap         bool   // le dernier appui a commencé sur la carte (pas sur un bouton)

	// Resource Stationing UI
	ResourceNodesMutex sync.RWMutex
	ResourceNodes      []domain.ResourceNode
	ResourceNodesBusy  bool
	ResourceNodesError string
	HoverResourceNode  string
	ShowStationMenu    bool   // Show menu to pick fleet when node clicked
	StationMenuNodeID  string // Node currently selected for stationing

	// Wind System
	WindDirection  float64
	WindNextChange time.Time

	// Thread Safety
	PlayerMutex    sync.RWMutex
	PlayerDataBusy bool
}

// TavernResultLine : un capitaine obtenu à la Taverne.
type TavernResultLine struct {
	Name      string
	Rarity    string
	Duplicate bool
	Shards    int
}
