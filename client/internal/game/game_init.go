package game

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	_ "image/jpeg"
	"io"
	"log"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
)

// game_init.go contains game initialization, assets loading, and credentials handling.
// This file was extracted from main.go during Phase 1.7 refactoring to reduce file size.
// No logic or behavior changes were made - only code organization.

// loadImage is a global function variable for loading images from embedded assets.
// It is initialized in loadAssets() and can be used throughout the package.
var loadImage func(path string) *ebiten.Image

// Credentials : ce que « Se souvenir de moi » garde (credentials.json sur PC,
// stockage du site dans le navigateur). Jamais le mot de passe : seulement un
// jeton de connexion de 30 jours, renouvelé à chaque connexion.
type Credentials struct {
	Username string `json:"username"`
	Token    string `json:"token,omitempty"`
	// Password : anciens fichiers seulement (avant le jeton). Relu pour ne pas
	// perdre l'identifiant des joueurs qui l'avaient, puis effacé à la
	// prochaine connexion.
	Password string `json:"password,omitempty"`
}

// NewGame creates and initializes a new Game instance.
func NewGame() *Game {
	config := LoadConfig()
	g := &Game{
		api:             client.NewAPIClient(config.APIURL),
		state:           StateLogin,
		lastUpdate:      time.Now(),
		updateChan:      make(chan *domain.Player),
		visualResources: make(map[domain.ResourceType]float64),
		logChan:         make(chan LogEntry, 100),
		camZoom:         1.0,
		// Chat defaults
		chatMessages:  make([]domain.ChatMessage, 0, 200),
		chatPollTimer: 0,
		chatScroll:    0,
		seenChatIDs:   make(map[uuid.UUID]struct{}),
		slots:         islandSlots,
	}

	// Default Focus on Username
	g.ui.IsTypingUser = true
	// Le chat démarre fermé : seule la bulle est visible.
	g.ui.ShowChat = false
	g.loadCredentials()

	g.loadAssets()

	// Réglages du joueur (taille du texte, police, volume...) : avant
	// tout le reste pour que le premier écran soit déjà à son goût.
	loadSettings()

	// Init Audio System
	g.audioManager = NewAudioManager()
	// En arrière-plan : le jeu démarre tout de suite, la musique arrive
	// dès qu'elle est prête (dans le navigateur, elle est téléchargée).
	g.audioManager.LoadMusicAsync("title", "resources/Music/title.mp3")
	g.audioManager.LoadMusicAsync("island", "resources/Music/island-theme.mp3")

	// Init DMS
	g.seaDMS = NewSeaDMSMusic(g.audioManager)

	// Init Tech UI
	g.techUI = NewTechUI()
	if err := g.techUI.Load(); err != nil {
		g.Log("Failed to load Tech UI: %v", err)
	}

	// Mises à jour automatiques du client PC (voir updater.go).
	CleanupOldUpdate()
	go func() {
		defer updateCheckDone.Store(true)
		if !updateMandatory {
			time.Sleep(500 * time.Millisecond)
		}
		available, info, err := CheckForUpdates(config.APIURL)
		if err == nil && available {
			g.Log("[UPDATER] Nouvelle version %s (actuelle %s)", info.Version, ClientVersion)
			g.ui.UpdateInfo = info
			g.ui.UpdateVersion = info.Version
			g.ui.ShowUpdateModal = true
		} else if err != nil {
			g.Log("[UPDATER] Check failed: %v", err)
		}
	}()

	return g
}

// loadCredentials loads saved credentials from credentials.json if it exists.
func (g *Game) loadCredentials() {
	data, err := readUserFile("credentials.json")
	if err != nil {
		return
	}
	var creds Credentials
	if err := json.Unmarshal(data, &creds); err == nil && creds.Username != "" {
		g.ui.Username = creds.Username
		g.ui.Password = creds.Password
		g.ui.SavedUser = creds.Username
		g.ui.SavedToken = creds.Token
		g.ui.RememberMe = true
		// Le pseudo est déjà là : le curseur va sur le mot de passe (Entrée
		// suffit quand la session est mémorisée).
		g.ui.IsTypingUser = false
		g.ui.IsTypingPass = true
	}
}

// loadAssets loads all game assets (images, icons, etc.) from embedded resources.
func (g *Game) loadAssets() {
	loadImage = func(path string) *ebiten.Image {
		data, err := readAsset(path)
		if err != nil {
			log.Printf("Failed to open %s: %v", path, err)
			return nil
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			log.Printf("Failed to decode %s: %v", path, err)
			return nil
		}
		return ebiten.NewImageFromImage(img)
	}

	g.bgImage = loadImage("resources/images/island.jpg")
	g.bgScale = 1
	const islandWorldWidth = 5000.0 // largeur de l'île dans le monde du jeu
	if g.bgImage != nil {
		// Dans le navigateur l'image est plus petite : on l'agrandit pour
		// garder la même taille de monde (et les bâtiments au même endroit).
		g.bgScale = islandWorldWidth / float64(g.bgImage.Bounds().Dx())
	}
	g.loginBG = loadImage("resources/images/login_bg.jpg")

	// btn_connect removed/missing - handled in Draw

	g.btnBuild = loadImage("resources/assets/UI/icon_build_btn.png")

	g.iconWood = loadImage("resources/images/icon_wood.png")
	g.iconStone = loadImage("resources/images/icon_stone.png")
	g.iconRum = loadImage("resources/images/icon_rum.png")
	g.iconGold = loadImage("resources/images/icon_gold.png")
	g.iconBlueprint = loadImage("resources/images/icon_blueprint_btn.png")

	// Bâtiments : harmonisés (couleurs, ombre, pied) au chargement, voir
	// island_buildings.go.
	g.buildingSprites = map[string]*buildingSprite{}
	loadB := func(t, path string) *ebiten.Image {
		bs := loadBuildingSprite(path)
		if bs == nil {
			return nil
		}
		g.buildingSprites[t] = bs
		return bs.img
	}
	// Nouvelle série (planches de Kevin, 11/12/2026) : largeur sur l'île en
	// pixels monde. Académie et Chantier naval gardent l'ancien sprite.
	const hdW, hdTownhallW = 385.0, 460.0
	loadHD := func(t, path string, w float64) *ebiten.Image {
		bs := loadBuildingSpriteHD(path, w)
		if bs == nil {
			return nil
		}
		g.buildingSprites[t] = bs
		return bs.img
	}
	g.iconTownhall = loadHD("Hôtel de Ville", "resources/assets/townhall/Build_townhall_LvA.png", hdTownhallW)
	g.iconSawmill = loadHD("Scierie", "resources/assets/sawmill/build_sawmill_LvA.png", hdW)
	g.iconGoldMine = loadHD("Mine d'Or", "resources/assets/gold_mine/build_Goldmine_LvA.png", hdW)
	g.iconStoneQuarry = loadHD("Carrière", "resources/assets/stone_quarry/build_stonequarry_LvA.png", hdW)
	g.iconWarehouse = loadHD("Entrepôt", "resources/assets/warehouse/build_warehouse_LvA.png", hdW)
	g.iconDistillery = loadHD("Distillerie", "resources/assets/distillery/build_distillery_LvA.png", hdW)
	g.iconTavern = loadHD("Tavern", "resources/assets/Tavern/build_tavern_LvA.png", hdW)
	g.iconMilitia = loadHD("Milice", "resources/assets/militia/build_millitia_LvA.png", hdW)
	g.iconInfirmary = loadHD("Infirmary", "resources/assets/infirmary/build_infirmary_LvA.png", hdW)
	g.iconForge = loadHD("Forge", "resources/assets/forge/build_forge_LvA.png", hdW)
	g.iconShipyard = loadB("Chantier Naval", "resources/assets/shipyard/build_shipyard_LvA.png")
	g.iconAcademy = loadB("Académie", "resources/assets/academy/build_academy_LvA.png")

	// Repli si une image manque : carré de couleur.
	if g.iconInfirmary == nil {
		inf := placeholderBuilding(color.NRGBA{255, 105, 180, 255})
		g.buildingSprites["Infirmary"] = inf
		g.iconInfirmary = inf.img
	}
	if g.iconForge == nil {
		forge := placeholderBuilding(color.NRGBA{200, 40, 40, 255})
		g.buildingSprites["Forge"] = forge
		g.iconForge = forge.img
	}

	g.iconHammer1 = loadImage("resources/images/icon_hammer_1.png")

	// 9-slice (Corrected folder)
	g.sliceTopLeft = loadImage("resources/images/ui_9slice/top_left.png")
	g.sliceTopCenter = loadImage("resources/images/ui_9slice/top_center.png")
	g.sliceTopRight = loadImage("resources/images/ui_9slice/top_right.png")
	g.sliceMidLeft = loadImage("resources/images/ui_9slice/mid_left.png")
	g.sliceCenter = loadImage("resources/images/ui_9slice/center.png")
	g.sliceMidRight = loadImage("resources/images/ui_9slice/mid_right.png")
	g.sliceBotLeft = loadImage("resources/images/ui_9slice/bot_left.png")
	g.sliceBotCenter = loadImage("resources/images/ui_9slice/bot_center.png")
	g.sliceBotRight = loadImage("resources/images/ui_9slice/bot_right.png")

	// Load water shader for World Map
	waterShaderFile, err := assetsFS.Open("resources/shaders/water.kage")
	if err != nil {
		log.Printf("Failed to open water shader: %v", err)
	} else {
		defer waterShaderFile.Close()
		shaderSource, err := io.ReadAll(waterShaderFile)
		if err != nil {
			log.Printf("Failed to read water shader: %v", err)
		} else {
			shader, err := ebiten.NewShader(shaderSource)
			if err != nil {
				log.Printf("Failed to compile water shader: %v", err)
			} else {
				g.waterShader = shader
				log.Printf("Water shader loaded successfully")
			}
		}
	}

	// Load Pirate UI Atlas (Overrides)
	g.loadUIAtlas()
}
