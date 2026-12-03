package game

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
)

const maxChatMessages = 500

type Slot struct {
	X, Y        float64
	AllowedType string
}

type LogEntry struct {
	Timestamp time.Time
	Type      string
	Message   string
}

type Game struct {
	// Rapports de combat déjà montrés (flotte -> date du combat).
	seenCombat     map[uuid.UUID]time.Time
	seenCombatInit bool
	api            *client.APIClient
	player         *domain.Player
	lastUpdate     time.Time
	lastPvePoll    time.Time        // Timer for polling PvE targets
	captains       []client.Captain // List of player's captains

	// Connection State
	consecutiveFailures int

	// State
	state GameState
	ui    UIState

	waterShader *ebiten.Shader

	bgImage  *ebiten.Image
	bgScale  float64 // taille du monde / taille de l'image (1 sur PC)
	loginBG  *ebiten.Image
	gameLogo *ebiten.Image

	iconWood      *ebiten.Image
	iconGold      *ebiten.Image
	iconStone     *ebiten.Image
	iconRum       *ebiten.Image
	iconBlueprint *ebiten.Image

	// New UI Assets
	iconHammer1     *ebiten.Image
	iconTownhall    *ebiten.Image
	iconSawmill     *ebiten.Image
	iconGoldMine    *ebiten.Image
	iconStoneQuarry *ebiten.Image
	iconWarehouse   *ebiten.Image
	iconDistillery  *ebiten.Image
	iconShipyard    *ebiten.Image
	iconAcademy     *ebiten.Image
	iconTavern      *ebiten.Image
	iconMilitia     *ebiten.Image
	iconInfirmary   *ebiten.Image

	// Sprites des bâtiments prêts pour l'île (par type), voir island_buildings.go
	buildingSprites map[string]*buildingSprite

	// NPC / Overlay Assets

	// Login Button
	btnBuild *ebiten.Image

	// UI Textures (New Pirate Theme)
	btnNormal  *ebiten.Image
	btnHover   *ebiten.Image
	btnPressed *ebiten.Image

	// 9-Slice Assets
	sliceTopLeft   *ebiten.Image
	sliceTopCenter *ebiten.Image
	sliceTopRight  *ebiten.Image
	sliceMidLeft   *ebiten.Image
	sliceCenter    *ebiten.Image
	sliceMidRight  *ebiten.Image
	sliceBotLeft   *ebiten.Image
	sliceBotCenter *ebiten.Image
	sliceBotRight  *ebiten.Image

	// Animation State
	hammerFrame int
	hammerTimer int

	// Menu State
	isMenuOpen bool

	// Camera
	camX, camY             float64
	camZoom                float64
	lastMouseX, lastMouseY int

	// Construction
	slots []Slot

	// Screen Layout
	screenWidth, screenHeight int

	// Pause State

	// Developer Mode
	isDev       bool
	showDevMenu bool
	devLogs     []string // Dev tool log messages

	// Admin Status Debug

	// Dev Console State

	// Audio
	audioManager *AudioManager
	seaDMS       *SeaDMSMusic

	// Async Updates
	updateChan chan *domain.Player

	// Dev Console
	consoleLog []LogEntry
	logChan    chan LogEntry

	// Live Resource Updates
	visualResources map[domain.ResourceType]float64
	lastFrameTime   time.Time
	dt              float64

	// Chat Overlay (shared across island + world map views)
	chatMessages        []domain.ChatMessage
	chatLastFetch       time.Time
	chatPollTimer       float64
	chatScroll          int
	chatUnread          int       // messages arrivés chat fermé (pastille rouge)
	chatPrimed          bool      // le premier chargement est fait
	chatPreviewUntil    time.Time // aperçu du dernier message jusqu'à cette heure
	chatOldest          time.Time
	chatNextCursor      string
	seenChatIDs         map[uuid.UUID]struct{}
	chatHistoryLoaded   bool
	chatHistoryPlayerID uuid.UUID

	// Le chat se charge en arrière-plan : la requête ne bloque jamais l'image.
	chatFetchBusy    bool
	chatLastAttempt  time.Time
	chatResults      chan chatFetchResult
	leaderboardBusy  bool
	leaderboardTried time.Time

	// Journal de quêtes (quest_ui.go)
	quest     questUI
	inv       invUI
	mail      mailUI      // messagerie (mail_ui.go)
	mailAdmin mailAdminUI // annonce admin du menu dev (mail_admin_ui.go)
	rum       rumGateUI   // fenêtre « Rhum à bord » avant un départ (rum_gate_ui.go)
	tut       tutorialUI

	settingsUI settingsUIState // fenêtre Réglages (settings_ui.go)

	// Social
	socialStateLoaded   bool
	socialStatePlayerID uuid.UUID

	// World Map Assets
	// Carte de la mer en fausse 3D (sea_render.go)
	sea seaGfx

	// Inspection
	selectedBuilding *domain.Building

	// Error Popup
	showError     bool
	errorMessage  string
	errorDebounce int
	errorToastFor string // message dont la durée d'affichage a déjà été réglée

	// Tech UI
	techUI *TechUI
}

func (g *Game) IsCombatActive() bool {
	if g.player == nil || len(g.player.Islands) == 0 {
		return false
	}

	// 1. Check Busy Flags (Pending engagement/request)
	if g.ui.PveEngageBusy || g.ui.PvpAttackBusy {
		return true
	}

	// 2. Check Fleet States (Chasing or Traveling to attack)
	// We check ALL fleets for ALL islands (though usually only 1 island)
	for _, island := range g.player.Islands {
		for _, fleet := range island.Fleets {
			if fleet.State == domain.FleetStateChasingPvE ||
				fleet.State == domain.FleetStateChasingPvP ||
				fleet.State == domain.FleetStateTravelingToAttack {
				return true
			}
		}
	}

	// 3. Victory/Result Modal check?
	// The user said: "sans dépendre d'UI/retour île" for the return to Calm.
	// This implies once the state above is false, it should return to Calm.
	// If the result UI is open, but the fleet is already "Returning", it will return to Calm.
	// This matches the "Automatic Return" requirement.

	return false
}

// chatFetchResult : réponse d'une requête de chat faite en arrière-plan.
type chatFetchResult struct {
	older    bool // messages plus anciens (défilement vers le haut)
	messages []domain.ChatMessage
	next     string
	err      error
}

// pollChatFeed demande les nouveaux messages du chat, en arrière-plan.
// Les réponses sont appliquées par applyChatResults, au début d'une image.
func (g *Game) pollChatFeed() {
	if g.api == nil || g.player == nil || g.chatFetchBusy {
		return
	}
	if g.chatResults == nil {
		g.chatResults = make(chan chatFetchResult, 4)
	}
	g.chatFetchBusy = true
	g.chatLastAttempt = time.Now()
	since := g.chatLastFetch
	api, out := g.api, g.chatResults
	go func() {
		messages, err := api.FetchChat(since)
		out <- chatFetchResult{messages: messages, err: err}
	}()
}

// applyChatResults applique les réponses du chat arrivées depuis la
// dernière image (sans jamais attendre).
func (g *Game) applyChatResults() {
	if g.chatResults == nil {
		return
	}
	for {
		select {
		case r := <-g.chatResults:
			g.chatFetchBusy = false
			if r.err != nil {
				continue
			}
			if r.older {
				g.applyOlderChat(r.messages, r.next)
				continue
			}
			prevLen := len(g.chatMessages)
			for _, m := range r.messages {
				_, seen := g.seenChatIDs[m.ID]
				g.addIncomingChatNoSave(m)
				if !seen && g.chatPrimed {
					g.noteNewChatMessage(m)
				}
				if m.Timestamp.After(g.chatLastFetch) {
					g.chatLastFetch = m.Timestamp
				}
			}
			if len(g.chatMessages) != prevLen {
				g.persistChatHistory()
			}
			if prevLen == 0 && len(g.chatMessages) > 0 {
				g.chatScroll = 0
			}
			g.chatPrimed = true
		default:
			return
		}
	}
}

func (g *Game) addIncomingChat(msg domain.ChatMessage) {
	g.addIncomingChatNoSave(msg)
	g.persistChatHistory()
}

func (g *Game) addIncomingChatNoSave(msg domain.ChatMessage) {
	if g.seenChatIDs == nil {
		g.seenChatIDs = make(map[uuid.UUID]struct{})
	}
	if msg.ID != uuid.Nil {
		if _, ok := g.seenChatIDs[msg.ID]; ok {
			return
		}
		g.seenChatIDs[msg.ID] = struct{}{}
	}

	atBottom := g.chatScroll == 0
	g.chatMessages = append(g.chatMessages, msg)
	if len(g.chatMessages) > maxChatMessages {
		overflow := len(g.chatMessages) - maxChatMessages
		for i := 0; i < overflow; i++ {
			old := g.chatMessages[i]
			if old.ID != uuid.Nil {
				delete(g.seenChatIDs, old.ID)
			}
		}
		g.chatMessages = g.chatMessages[overflow:]
	}

	if g.chatOldest.IsZero() || msg.Timestamp.Before(g.chatOldest) {
		g.chatOldest = msg.Timestamp
	}

	if atBottom {
		g.chatScroll = 0
	}
}

// addOlderChats prepends older messages, keeping scroll position stable.
func (g *Game) addOlderChats(msgs []domain.ChatMessage) {
	if len(msgs) == 0 {
		return
	}
	if g.seenChatIDs == nil {
		g.seenChatIDs = make(map[uuid.UUID]struct{})
	}
	inserted := make([]domain.ChatMessage, 0, len(msgs))
	for _, msg := range msgs {
		if msg.ID != uuid.Nil {
			if _, ok := g.seenChatIDs[msg.ID]; ok {
				continue
			}
			g.seenChatIDs[msg.ID] = struct{}{}
		}
		inserted = append(inserted, msg)
	}
	if len(inserted) == 0 {
		return
	}
	prevLen := len(g.chatMessages)
	g.chatMessages = append(inserted, g.chatMessages...)
	added := len(g.chatMessages) - prevLen
	if added < 0 {
		added = 0
	}
	// Keep view anchored after prepending
	g.chatScroll += added

	// Update oldest timestamp
	first := g.chatMessages[0]
	if g.chatOldest.IsZero() || first.Timestamp.Before(g.chatOldest) {
		g.chatOldest = first.Timestamp
	}

	g.persistChatHistory()
}

// fetchOlderChat demande, en arrière-plan, les messages plus anciens que le
// plus vieux déjà chargé.
func (g *Game) fetchOlderChat() {
	if g.api == nil || g.player == nil || g.chatFetchBusy {
		return
	}
	if g.chatResults == nil {
		g.chatResults = make(chan chatFetchResult, 4)
	}

	before := g.chatOldest
	// If we have a cursor from server, prefer it
	if g.chatNextCursor != "" {
		if t, err := time.Parse(time.RFC3339, g.chatNextCursor); err == nil {
			before = t
		}
	}

	g.chatFetchBusy = true
	api, out := g.api, g.chatResults
	go func() {
		msgs, next, err := api.FetchChatBefore(before, 50)
		out <- chatFetchResult{older: true, messages: msgs, next: next, err: err}
	}()
}

func (g *Game) applyOlderChat(msgs []domain.ChatMessage, next string) {
	if len(msgs) == 0 {
		g.chatNextCursor = ""
		return
	}
	visible := g.visibleChatLines()
	prevMax := g.maxChatScroll(visible)
	g.addOlderChats(msgs)
	g.chatNextCursor = next
	// Re-clamp scroll after adding older messages
	g.clampChatScroll(visible)
	// If we were at top, maintain roughly same viewport
	newMax := g.maxChatScroll(visible)
	g.chatScroll += (newMax - prevMax)
	g.clampChatScroll(visible)
}

func (g *Game) maxChatScroll(visible int) int {
	if len(g.chatMessages) <= visible {
		return 0
	}
	return len(g.chatMessages) - visible
}

// ensureChatLoaded fetches the latest messages when opening chat or after login.
func (g *Game) ensureChatLoaded() {
	if g.api == nil || g.player == nil {
		return
	}
	// Chat vide : on redemande, mais au plus une fois toutes les 2 secondes
	// (avant, c'était à chaque image).
	if len(g.chatMessages) == 0 && !g.chatFetchBusy && time.Since(g.chatLastAttempt) >= 2*time.Second {
		g.chatLastFetch = time.Time{}
		g.chatOldest = time.Time{}
		g.chatNextCursor = ""
		g.pollChatFeed()
	}
}

func (g *Game) chatHistoryPath() string {
	if g.player == nil {
		return ""
	}
	return filepath.Join("client_data", fmt.Sprintf("chat_%s.json", g.player.ID.String()))
}

func (g *Game) loadChatHistory() {
	if g.chatHistoryLoaded || g.player == nil {
		return
	}
	path := g.chatHistoryPath()
	if path == "" {
		return
	}
	data, err := readUserFile(path)
	if err != nil {
		g.chatHistoryLoaded = true
		return
	}
	var stored []domain.ChatMessage
	if err := json.Unmarshal(data, &stored); err != nil {
		g.chatHistoryLoaded = true
		return
	}
	if len(stored) > maxChatMessages {
		stored = stored[len(stored)-maxChatMessages:]
	}
	// Replace current buffer with persisted copy
	g.chatMessages = stored
	g.seenChatIDs = make(map[uuid.UUID]struct{})
	g.chatOldest = time.Time{}
	g.chatLastFetch = time.Time{}
	for _, msg := range g.chatMessages {
		if msg.ID != uuid.Nil {
			g.seenChatIDs[msg.ID] = struct{}{}
		}
		if g.chatOldest.IsZero() || msg.Timestamp.Before(g.chatOldest) {
			g.chatOldest = msg.Timestamp
		}
		if msg.Timestamp.After(g.chatLastFetch) {
			g.chatLastFetch = msg.Timestamp
		}
	}
	g.chatHistoryLoaded = true
}

func (g *Game) persistChatHistory() {
	if g.player == nil || len(g.chatMessages) == 0 {
		return
	}
	path := g.chatHistoryPath()
	if path == "" {
		return
	}
	data, err := json.Marshal(g.chatMessages)
	if err != nil {
		return
	}
	_ = writeUserFile(path, data)
}

func (g *Game) resetChatForPlayer(id uuid.UUID) {
	if g.chatMessages == nil {
		g.chatMessages = make([]domain.ChatMessage, 0, 200)
	} else {
		g.chatMessages = g.chatMessages[:0]
	}
	g.chatScroll = 0
	g.chatOldest = time.Time{}
	g.chatLastFetch = time.Time{}
	g.chatNextCursor = ""
	g.seenChatIDs = make(map[uuid.UUID]struct{})
	g.chatHistoryLoaded = false
	g.chatHistoryPlayerID = id
}

// --- Social Persistence ---

type socialStateFile struct {
	Friends         []SocialProfile `json:"friends"`
	GuildID         uuid.UUID       `json:"guild_id"`
	GuildName       string          `json:"guild_name"`
	GuildMembers    []SocialProfile `json:"guild_members"`
	GuildReputation int             `json:"guild_reputation"`
	GuildRank       int             `json:"guild_rank"`
	HasTicket       bool            `json:"has_ticket"`
}

func (g *Game) socialStatePath() string {
	if g.player == nil {
		return ""
	}
	return filepath.Join("client_data", fmt.Sprintf("social_%s.json", g.player.ID.String()))
}

func (g *Game) resetSocialForPlayer(id uuid.UUID) {
	g.ui.SocialFriends = nil
	g.ui.SocialGuildID = uuid.Nil
	g.ui.SocialGuildName = ""
	g.ui.SocialGuildNameInput = ""
	g.ui.SocialGuildMembers = nil
	g.ui.SocialGuildMemberCount = 0
	g.ui.SocialGuildReputation = 0
	g.ui.SocialGuildRank = 0
	g.ui.SocialGuildHasTicket = true // default test ticket available
	g.ui.SocialStatus = ""
	g.ui.SocialInfo = ""
	g.ui.SocialError = ""
	g.ui.SocialGuildError = ""
	g.ui.SocialGuildInfo = ""
	g.socialStateLoaded = false
	g.socialStatePlayerID = id
}

func (g *Game) loadSocialState() {
	if g.socialStateLoaded || g.player == nil {
		return
	}
	path := g.socialStatePath()
	if path == "" {
		return
	}
	data, err := readUserFile(path)
	if err != nil {
		// No file yet: keep defaults (ticket true)
		g.socialStateLoaded = true
		return
	}
	var stored socialStateFile
	if err := json.Unmarshal(data, &stored); err != nil {
		g.socialStateLoaded = true
		return
	}
	g.ui.SocialFriends = stored.Friends
	g.ui.SocialGuildID = stored.GuildID
	g.ui.SocialGuildName = stored.GuildName
	g.ui.SocialGuildMembers = stored.GuildMembers
	g.ui.SocialGuildReputation = stored.GuildReputation
	g.ui.SocialGuildRank = stored.GuildRank
	g.ui.SocialGuildHasTicket = stored.HasTicket
	if !g.ui.SocialGuildHasTicket && g.ui.SocialGuildName == "" {
		// If no guild persisted but ticket consumed, grant one for testing consistency
		g.ui.SocialGuildHasTicket = true
	}
	g.socialStateLoaded = true
}

func (g *Game) persistSocialState() {
	if g.player == nil {
		return
	}
	path := g.socialStatePath()
	if path == "" {
		return
	}
	state := socialStateFile{
		Friends:         g.ui.SocialFriends,
		GuildID:         g.ui.SocialGuildID,
		GuildName:       g.ui.SocialGuildName,
		GuildMembers:    g.ui.SocialGuildMembers,
		GuildReputation: g.ui.SocialGuildReputation,
		GuildRank:       g.ui.SocialGuildRank,
		HasTicket:       g.ui.SocialGuildHasTicket,
	}
	data, err := json.Marshal(state)
	if err != nil {
		return
	}
	_ = writeUserFile(path, data)
}
