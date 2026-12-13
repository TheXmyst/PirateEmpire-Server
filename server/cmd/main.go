package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api"
	"github.com/TheXmyst/Sea-Dogs/server/internal/auth"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/engine"
	"github.com/TheXmyst/Sea-Dogs/server/internal/events"
	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
	"github.com/TheXmyst/Sea-Dogs/server/internal/ocean"
	"github.com/TheXmyst/Sea-Dogs/server/internal/push"
	"github.com/TheXmyst/Sea-Dogs/server/internal/repository"
	"github.com/TheXmyst/Sea-Dogs/server/internal/social"
	"github.com/TheXmyst/Sea-Dogs/server/internal/webclient"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"golang.org/x/time/rate"
)

func main() {
	// Initialize Logger
	logger.Init()

	// Clé de signature des jetons : obligatoire, sauf en développement local.
	if err := auth.InitSecret(envBool("DEV_MODE")); err != nil {
		logger.Error("[BOOT] auth secret", "error", err)
		os.Exit(1)
	}

	// Initialize Database
	repository.InitDB()

	// Amis et guildes : remise à niveau des données de l'ancien système
	// (amitiés à sens unique, guildes vides). Sans effet si déjà faite.
	if converted, dissolved, err := social.MigrateLegacy(repository.GetDB()); err != nil {
		logger.Error("[BOOT] social migration failed", "error", err)
	} else if converted > 0 || dissolved > 0 {
		logger.Info("[BOOT] social migration", "friend_invites", converted, "guilds_dissolved", dissolved)
	}

	// Clean up stale destroyed ships (one-time logic to align with new permanent destruction rule)
	db := repository.GetDB()
	var result struct{ Count int64 }
	db.Model(&domain.Ship{}).Where("state = ?", "Destroyed").Count(&result.Count)
	if result.Count > 0 {
		fmt.Printf("[CLEANUP] Found %d destroyed ships in DB. Purging...\n", result.Count)
		db.Where("state = ?", "Destroyed").Delete(&domain.Ship{})
		fmt.Printf("[CLEANUP] Success. Fleet capacity freed for all players.\n")
	}

	// Clean up ghost captains (assigned to non-existent ships)
	// This happens if a ship was physically deleted but the captain's foreign key wasn't nulled (no CASCADE/SET NULL)
	var ghostCount int64
	db.Model(&domain.Captain{}).
		Where("assigned_ship_id IS NOT NULL AND assigned_ship_id NOT IN (SELECT id FROM ships)").
		Count(&ghostCount)

	if ghostCount > 0 {
		fmt.Printf("[CLEANUP] Found %d ghost captains (assigned to deleted ships). Unassigning...\n", ghostCount)
		err := db.Exec("UPDATE captains SET assigned_ship_id = NULL WHERE assigned_ship_id IS NOT NULL AND assigned_ship_id NOT IN (SELECT id FROM ships)").Error
		if err != nil {
			fmt.Printf("[CLEANUP] Failed to unassign ghost captains: %v\n", err)
		} else {
			fmt.Printf("[CLEANUP] Success. %d captains freed.\n", ghostCount)
		}
	}

	// Noms des capitaines : les capitaines déjà recrutés prennent le nom
	// actuel de leur modèle (renommage des 40 capitaines du 13/12/2026).
	if n, err := economy.SyncCaptainNames(db); err != nil {
		logger.Error("[BOOT] captain names sync failed", "error", err)
	} else if n > 0 {
		logger.Info("[BOOT] captain names synced", "renamed", n)
	}

	// Initialize Economy
	if err := economy.LoadConfig("configs/buildings.json"); err != nil {
		panic(err)
	}
	// Objets du Sac (avant les quêtes : leurs récompenses peuvent en contenir)
	if err := economy.LoadItemsConfig("configs/items.json"); err != nil {
		panic(err)
	}
	// Stats des capitaines (duel) ; l'équipement est dans items.json
	if err := economy.LoadCaptainStatsConfig("configs/captain_stats.json"); err != nil {
		panic(err)
	}
	// Montée de rareté des capitaines (après les objets : Larmes et Cœurs)
	if err := economy.LoadAscensionConfig("configs/captain_ascension.json"); err != nil {
		panic(err)
	}
	// Quêtes de progression (après les bâtiments : les quêtes Bâtiments en dépendent)
	if err := economy.LoadQuestConfig("configs/quests.json"); err != nil {
		panic(err)
	}
	// Tutoriel d'introduction (après les objets et les navires : récompenses vérifiées)
	if err := economy.LoadShipConfig("configs/ships.json"); err != nil {
		panic(err)
	}
	if err := economy.LoadTutorialConfig("configs/tutorial.json"); err != nil {
		panic(err)
	}
	// Forge : règles de fusion d'équipement (07/12/2026)
	if err := economy.LoadForgeConfig("configs/forge.json"); err != nil {
		panic(err)
	}
	// PvE : paliers, butin et pertes (après les navires : compositions vérifiées)
	if err := economy.LoadPveConfig("configs/pve.json"); err != nil {
		panic(err)
	}
	// Boutique et récompenses de connexion (après les objets : contenus vérifiés)
	if err := economy.LoadShopConfig("configs/shop.json"); err != nil {
		panic(err)
	}
	if err := economy.LoadBattlePassConfig("configs/battle_pass.json"); err != nil {
		panic(err)
	}
	if err := economy.LoadWeekEventConfig("configs/week_event.json"); err != nil {
		panic(err)
	}
	if err := economy.LoadDailyQuestConfig("configs/daily_quests.json"); err != nil {
		panic(err)
	}
	if err := economy.LoadDailyRewardsConfig("configs/daily_rewards.json"); err != nil {
		panic(err)
	}
	// Caisses de ressources des quêtes : rattrapage des quêtes déjà réclamées.
	if n, crates, err := api.BackfillQuestCrates(db); err != nil {
		fmt.Printf("[QUESTS] rattrapage des caisses échoué : %v\n", err)
	} else if n > 0 {
		fmt.Printf("[QUESTS] rattrapage : %d caisses données à %d joueurs\n", crates, n)
	}

	// Événements PvE (boss quotidien, configs/events.json).
	if err := events.LoadConfig("configs/events.json"); err != nil {
		panic(err)
	}
	events.Deliver = api.DeliverGrants
	events.Init(db)

	// Notifications de l'appli Android (Firebase). Sans les fichiers
	// /etc/seadogs/firebase-service-account.json et google-services.json,
	// elles sont simplement désactivées.
	push.Init(db)

	// Portes des mers dans l'océan primordial.
	if err := ocean.Load(db); err != nil {
		panic(err)
	}

	// Charger le monde en mémoire (une seule grosse lecture, au démarrage).
	world, err := engine.LoadWorld(db)
	if err != nil {
		panic(err)
	}
	api.SetWorld(world)

	// Echo instance
	e := echo.New()

	// Derrière Caddy (reverse proxy), l'adresse IP réelle du joueur arrive dans
	// l'en-tête X-Forwarded-For. Echo ne lui fait confiance que si la requête
	// vient d'une adresse locale/privée (le proxy), donc un joueur ne peut pas
	// tricher sur son IP en envoyant lui-même cet en-tête.
	e.IPExtractor = echo.ExtractIPFromXFFHeader()

	// Middleware
	e.Use(middleware.Logger())
	e.Use(middleware.Recover())
	// Taille maximale d'une requête : les messages du jeu font quelques Ko.
	// Au-delà, c'est une tentative de saturer le serveur.
	e.Use(middleware.BodyLimit("64K"))

	// Routes
	// Version navigateur du jeu, sur /play (voir docs/version_navigateur.md).
	webDir := webclient.Dir()
	webclient.Register(e, webDir)
	if webclient.Installed(webDir) {
		fmt.Printf("[WEB] Version navigateur servie sur /play depuis %s\n", webDir)
	} else {
		fmt.Printf("[WEB] Pas de version navigateur dans %s (/play désactivé)\n", webDir)
	}

	// Client PC : /version (mises à jour automatiques) et /download/SeaDogs.exe.
	downloadDir := webclient.DownloadDir()
	webclient.RegisterDownloads(e, downloadDir)
	if r, err := webclient.ReadRelease(downloadDir); err == nil {
		fmt.Printf("[WEB] Client PC version %s servi sur /download/%s\n", r.Version, r.File)
	} else {
		fmt.Printf("[WEB] Pas de client PC dans %s (/version désactivé)\n", downloadDir)
	}

	e.GET("/", func(c echo.Context) error {
		// Si la version navigateur est installée, l'adresse du site mène
		// directement au jeu.
		if webclient.Installed(webDir) {
			return c.Redirect(http.StatusFound, "/play/")
		}
		return c.String(http.StatusOK, "Welcome to Sea-Dogs MMO Server!")
	})

	e.GET("/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	// /status lit directement le monde en mémoire (il gère son verrou lui-même).
	// Le jeton est vérifié sans requête SQL (RequireToken) : la route reste
	// aussi légère qu'avant, mais on ne peut lire que son propre état.
	e.GET("/status", api.GetStatus, auth.RequireToken)
	// Flottes des autres joueurs en mer : même principe, relue toutes les 2 s.
	e.GET("/sea/fleets", api.GetSeaFleets, auth.RequireToken)

	// Toutes les autres routes de jeu travaillent encore directement sur la
	// base : elles passent par world.Middleware, qui sauvegarde la mémoire
	// avant la requête et la recharge après si la requête a écrit en base.
	// PlayerRateLimit passe AVANT le verrou du monde : un joueur qui spamme
	// est refusé sans ralentir les autres.
	game := e.Group("", auth.PlayerRateLimit(), world.Middleware)

	// Public routes (no authentication required)
	// Limite de tentatives par adresse IP, contre les essais de mots de passe
	// en rafale : 5 essais d'affilée, puis 1 nouvel essai toutes les 6 s.
	authLimiter := middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate:      rate.Limit(10.0 / 60.0),
			Burst:     5,
			ExpiresIn: 10 * time.Minute,
		}),
		DenyHandler: func(c echo.Context, _ string, _ error) error {
			return c.JSON(http.StatusTooManyRequests, map[string]string{"error": "Trop de tentatives, réessaie dans quelques secondes"})
		},
	})
	game.POST("/register", api.Register, authLimiter)
	game.POST("/login", api.Login, authLimiter)
	// Reconnexion avec le jeton de « Se souvenir de moi ».
	game.POST("/session/resume", api.ResumeSession, authLimiter, auth.RequireAuth)

	// Notifications : configuration Firebase pour l'appli (publique).
	game.GET("/push/config", api.GetPushConfig)

	// Protected routes (require authentication)
	protected := game.Group("")
	protected.Use(auth.RequireAuth)
	{
		// Notifications de l'appli Android (handlers_push.go)
		protected.POST("/push/register", api.RegisterPushDevice)
		protected.POST("/push/unregister", api.UnregisterPushDevice)
		protected.GET("/push/settings", api.GetPushSettings)
		protected.POST("/push/settings", api.SetPushSettings)

		// Chat
		protected.POST("/chat/send", api.SendChat, api.CountsForQuests(economy.QuestCounterChatMessages))
		protected.GET("/chat/feed", api.GetChat)

		// Messagerie (rapports de combat, messages privés, annonces)
		protected.GET("/mail", api.GetMail)
		protected.GET("/mail/unread", api.GetMailUnread)
		protected.GET("/mail/:id", api.GetMailMessage)
		protected.POST("/mail/read-all", api.MarkMailRead)
		protected.POST("/mail/delete", api.DeleteMail)
		protected.POST("/mail/send", api.SendMail)

		protected.POST("/build", api.Build, api.CountsForQuests(economy.DailyCounterBuildsStarted))
		protected.POST("/upgrade", api.Upgrade, api.CountsForQuests(economy.DailyCounterBuildsStarted))
		protected.POST("/research/start", api.StartResearch, api.CountsForQuests(economy.DailyCounterResearchStarted))
		protected.POST("/reset", api.ResetProgress)

		protected.POST("/build-ship", api.StartShipConstruction, api.CountsForQuests(economy.DailyCounterShipsStarted))
		protected.POST("/ships/dismantle", api.DismantleShip)
		protected.POST("/ships/repair", api.RepairShips)
		protected.GET("/ships/catalog", api.GetShipCatalog)
		protected.POST("/fleets/create", api.CreateFleet)
		protected.POST("/fleets/add-ship", api.AddShipToFleet)
		protected.GET("/fleets", api.GetFleets)
		protected.POST("/fleets/set-active", api.SetActiveFleet)
		protected.POST("/fleets/set-flagship", api.SetFlagship, api.CountsForQuests(economy.QuestCounterFlagshipChanges))
		protected.POST("/fleets/remove-ship", api.RemoveShipFromFleet)
		protected.POST("/fleets/replace-ship", api.ReplaceShipInFleet)
		// Captain endpoints
		protected.GET("/captains", api.GetCaptains)
		protected.POST("/captains/assign", api.AssignCaptain)
		protected.POST("/captains/unassign", api.UnassignCaptain)
		protected.POST("/captains/upgrade-stars", api.UpgradeCaptainStars)
		protected.POST("/captains/ascend", api.AscendCaptain) // montée de rareté (10/12/2026)
		protected.GET("/ascension", api.GetAscension)
		protected.POST("/ascension/popup-seen", api.SeenWeekPopup)
		protected.POST("/captains/equip", api.EquipCaptain, api.CountsForQuests(economy.DailyCounterEquips))
		protected.POST("/captains/unequip", api.UnequipCaptain)
		// Forge : fusion d'équipement (07/12/2026)
		protected.GET("/forge", api.GetForge)
		protected.POST("/forge/fuse", api.FuseEquipment)
		// Tavern endpoints
		protected.POST("/tavern/summon-captain", api.SummonCaptain)
		protected.POST("/tavern/exchange-shards", api.ExchangeShards)
		protected.POST("/tavern/summon-guaranteed", api.SummonGuaranteed) // ticket garanti du Sac
		// PVE endpoints
		protected.GET("/pve/targets", api.GetPveTargets)
		protected.GET("/pve/odds", api.GetPveOdds)                                                            // chances avant d'attaquer
		protected.POST("/pve/attack", api.SendPveAttack, api.CountsForQuests(economy.QuestCounterFleetsSent)) // Phase K: PvE Chase Start
		// Ship Militia endpoints
		protected.POST("/ship/militia/assign", api.AssignShipMilitia)
		protected.POST("/ship/militia/unassign", api.UnassignShipMilitia)
		protected.POST("/ship/militia/recruit", api.RecruitMilitia)
		// Weather endpoint
		protected.GET("/weather", api.GetWeather)
		// PvP endpoints
		protected.GET("/pvp/targets", api.GetPvpTargets)
		protected.POST("/pvp/attack", api.AttackPvp)
		protected.POST("/pvp/send-attack", api.SendPvpAttack, api.CountsForQuests(economy.QuestCounterFleetsSent)) // Fix: Register travel route
		protected.POST("/pvp/intercept/start", api.StartIntercept)
		protected.POST("/pvp/intercept/abort", api.AbortIntercept)
		// Stationing endpoints
		protected.POST("/fleets/station", api.StationFleet, api.CountsForQuests(economy.QuestCounterFleetsSent, economy.QuestCounterFleetsStationed))
		protected.POST("/fleets/recall", api.RecallFleet)
		protected.POST("/fleets/navigate", api.NavigateFleet, api.CountsForQuests(economy.QuestCounterFleetsSent))
		// Océan primordial : portes des mers et passage d'une flotte
		protected.GET("/ocean", api.GetOcean)
		protected.POST("/fleets/gate", api.PassGate)
		protected.GET("/fleets/resource-nodes", api.GetResourceNodes)
		// Cargo Transfer endpoints
		protected.POST("/fleets/cargo/transfer-to-fleet", api.TransferToFleet)
		protected.POST("/fleets/cargo/transfer-to-island", api.TransferToIsland)

		// Social endpoints
		protected.GET("/social", api.GetSocial)
		protected.POST("/social/friends/search", api.SearchFriends)
		protected.POST("/social/friends/add", api.AddFriend)
		protected.POST("/social/friends/accept", api.AcceptFriend)
		protected.POST("/social/friends/decline", api.DeclineFriend)
		protected.POST("/social/friends/cancel", api.CancelFriendInvite)
		protected.POST("/social/friends/remove", api.RemoveFriend)
		protected.GET("/social/friends", api.ListFriends)
		protected.POST("/guild/create", api.CreateGuild)
		protected.GET("/guild/me", api.GetGuild)
		protected.GET("/guild/list", api.ListGuilds)
		protected.POST("/guild/join", api.JoinGuild)
		protected.POST("/guild/dismiss", api.DismissGuild)
		protected.POST("/guild/invite", api.InviteToGuild)
		protected.POST("/guild/requests/accept", api.AcceptGuildRequest)
		protected.POST("/guild/requests/decline", api.DeclineGuildRequest)
		protected.POST("/guild/kick", api.KickFromGuild)
		protected.POST("/guild/role", api.SetGuildRole)
		protected.POST("/guild/settings", api.SetGuildSettings)
		protected.POST("/guild/leave", api.LeaveGuild)
		protected.GET("/guild/hangar", api.GetGuildHangar)
		protected.POST("/guild/hangar/deposit", api.DepositHangarShip)
		protected.POST("/guild/hangar/withdraw", api.WithdrawHangarShip)
		protected.GET("/leaderboard/players", api.GetLeaderboardPlayers)

		// Profil : pseudo (1 fois), nom de l'île (30 j), avatar
		protected.GET("/profile", api.GetProfile)
		protected.POST("/profile/username", api.ChangeUsername)
		protected.POST("/profile/island-name", api.RenameIsland)
		protected.POST("/profile/avatar", api.SetAvatar)
		protected.GET("/leaderboard/guilds", api.GetLeaderboardGuilds)

		// Quêtes de progression
		protected.GET("/quests", api.GetQuests)
		protected.GET("/week-event", api.GetWeekEvent)
		protected.POST("/week-event/claim", api.ClaimWeekEvent)
		protected.GET("/daily-quests", api.GetDailyQuests)
		protected.POST("/daily-quests/claim", api.ClaimDailyQuest)
		protected.POST("/quests/claim", api.ClaimQuest)

		// Sac (inventaire), objets et accélérateurs
		protected.GET("/inventory", api.GetInventory)
		protected.POST("/items/use", api.UseItem)
		protected.POST("/timers/speedup", api.SpeedupTimer)

		// Boutique (aucun paiement réel : admin seulement) et récompenses de connexion
		protected.GET("/shop", api.GetShop)
		protected.POST("/shop/buy", api.ShopBuy)
		protected.POST("/shop/gift", api.ShopGift)
		protected.GET("/daily-rewards", api.GetDailyRewards)
		protected.POST("/daily-rewards/claim", api.ClaimDailyReward)
		protected.POST("/daily-rewards/month", api.ClaimMonthlyReward)
		protected.GET("/battle-pass", api.GetBattlePass)
		protected.POST("/battle-pass/claim", api.ClaimBattlePass)

		// Tutoriel d'introduction
		protected.GET("/tutorial", api.GetTutorial)
		protected.POST("/tutorial/advance", api.AdvanceTutorial)
		protected.POST("/tutorial/skip", api.SkipTutorial)

		// Admin (toujours actif, réservé aux comptes admin, vérifié dans le handler).
		protected.POST("/admin/tech-rollback", api.AdminTechRollback)
		protected.POST("/admin/mail/announce", api.AdminAnnounce)
		protected.POST("/admin/guild-ticket", api.AdminGuildTicket)
		protected.GET("/admin/items", api.AdminItems)
		protected.GET("/admin/event/boss", api.AdminBossStatus)
		protected.POST("/admin/event/boss", api.AdminBoss)
		// Boss quotidien : dégâts attendus d'une flotte
		protected.GET("/events/boss/estimate", api.BossEstimate)
		protected.POST("/admin/give-items", api.AdminGiveItems)
		// Accès développeur donné par l'admin (handlers_dev_access.go)
		protected.GET("/admin/devs", api.AdminListDevs)
		protected.POST("/admin/devs", api.AdminSetDev)
	}

	// Dev Routes (require authentication + admin-or-dev check is done in handlers)
	// Only enabled if DEV_ROUTES_ENABLED env var is set to "1", "true", or "TRUE"
	devRoutesEnabled := envBool("DEV_ROUTES_ENABLED")
	logger.Info("[BOOT] dev routes enabled", "enabled", devRoutesEnabled)

	if devRoutesEnabled {
		devRoutes := game.Group("/dev")
		devRoutes.Use(auth.RequireAuth)
		{
			devRoutes.POST("/add-resources", api.DevAddResources)
			devRoutes.POST("/finish-building", api.DevFinishBuilding)
			devRoutes.POST("/finish-research", api.DevFinishResearch)
			devRoutes.POST("/finish-ship", api.DevFinishShip)
			devRoutes.POST("/time-skip", api.DevTimeSkip)
			devRoutes.POST("/grant-captain", api.DevGrantCaptain)
			devRoutes.POST("/grant-tickets", api.DevGrantTickets)
			devRoutes.POST("/grant-pearls", api.DevGrantPearls)
			devRoutes.POST("/ascension", api.DevAscension)
			devRoutes.POST("/simulate-engagement", api.DevSimulateEngagement)
			devRoutes.POST("/set-ship-militia", api.DevSetShipMilitia)
			devRoutes.POST("/set-ship-crew", api.DevSetShipMilitia)
		}
	}

	// Start Game Loop (tick en mémoire + sauvegarde périodique)
	gameEngine := engine.NewEngine(world, saveIntervalFromEnv())
	gameEngine.Start()

	// Start server (dans une goroutine, pour pouvoir attendre Ctrl+C ici)
	serverErr := make(chan error, 1)
	go func() {
		if err := e.Start(listenAddr()); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	// Arrêt propre : sur Ctrl+C (SIGINT) ou SIGTERM (docker stop, systemd...)
	//  1. on arrête d'accepter des requêtes et on laisse finir celles en cours
	//  2. on arrête le tick
	//  3. on sauvegarde une dernière fois tout ce qui est en mémoire
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	select {
	case sig := <-quit:
		logger.Info("[BOOT] shutdown requested", "signal", sig.String())
	case err := <-serverErr:
		logger.Error("[BOOT] http server stopped", "error", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := e.Shutdown(ctx); err != nil {
		logger.Error("[BOOT] http shutdown", "error", err)
	}
	gameEngine.Stop() // inclut la sauvegarde finale
	logger.Info("[BOOT] bye, world saved")
}

// saveIntervalFromEnv lit WORLD_SAVE_INTERVAL_SECONDS (défaut : 5 s).
func saveIntervalFromEnv() time.Duration {
	if v := os.Getenv("WORLD_SAVE_INTERVAL_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return engine.DefaultSaveInterval
}

// envBool lit une variable d'environnement booléenne ("1", "true", "TRUE"...).
func envBool(name string) bool {
	v, err := strconv.ParseBool(os.Getenv(name))
	return err == nil && v
}

// listenAddr lit LISTEN_ADDR (défaut ":8080", toutes les interfaces).
// En production derrière Caddy, mets LISTEN_ADDR=127.0.0.1:8080 pour que le
// serveur ne soit joignable qu'en passant par Caddy (donc en HTTPS).
func listenAddr() string {
	if v := os.Getenv("LISTEN_ADDR"); v != "" {
		return v
	}
	return ":8080"
}
