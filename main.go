package main

import (
	_ "embed" // for embedding template
	"flag"
	"fmt"
	"io"
	"log"
	"net/http" // for http.TimeFormat
	"runtime/pprof"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/gofiber/contrib/v3/websocket"
	"github.com/gofiber/fiber/v3"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

var FRIGATE_URL string
var PORT string

type CameraImage struct {
	Data      []byte
	Timestamp time.Time
}

var (
	cameraImages          = sync.Map{} // map[string]CameraImage
	vdevManager           *VdevManager
	mqttAdapter           *MQTTAdapter
	frigateSnapshotMapper *FrigateSnapshotMapper
	vdevHistoryRepo       *VirtualDeviceHistoryRepository
	gormDB                *gorm.DB
	dhcpService           *DhcpService
	bambuService          *BambuService
	anycubicService       *AnycubicService
	pushService           *PushService
	exitBoardService      *ExitBoardService
	printerStreamRegistry *PrinterStreamRegistry
	printerSnapshotter    *PrinterSnapshotter
	snapshotStore         *SnapshotStore
)

func main() {
	devFrontend := flag.Bool("dev-frontend", false, "Start frontend in dev mode")
	flag.Parse()

	cfg := MustLoadConfig()

	err := initAuth()
	if err != nil {
		log.Fatalf("failed to initialize authentication: %v", err)
	}

	vdevManager = NewVdevManager()

	// Initialize database
	db, err := gorm.Open(sqlite.Open(cfg.Database.Path), &gorm.Config{})
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("failed to get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1) // SQLite does not support concurrent writers
	if err := AutoMigrateModels(db); err != nil {
		log.Fatalf("failed to run database migrations: %v", err)
	}
	gormDB = db
	log.Printf("Database initialized at %s", cfg.Database.Path)

	// Create history repository (registers itself as listener)
	vdevHistoryRepo = NewVirtualDeviceHistoryRepository(db, vdevManager)

	mqttAdapter, err = NewMQTTAdapter(cfg, vdevManager)
	if err != nil {
		log.Fatalf("failed to initialize MQTT adapter: %v", err)
	}

	snapshotStore = NewSnapshotStore()
	frigateSnapshotMapper = NewFrigateSnapshotMapper(vdevManager, cfg, snapshotStore)
	err = frigateSnapshotMapper.Start()
	// if err != nil {
	// 	log.Fatalf("failed to start Frigate snapshot mapper: %v", err)
	// }

	vdevManager.OnVirtualDeviceUpdated = append(
		vdevManager.OnVirtualDeviceUpdated,
		handleVirtualDeviceStateUpdate,
	)

	// Wire up the state provider for persistence restoration
	vdevManager.SetStateProvider(vdevHistoryRepo)

	// Optional DHCP lease tracking service.
	if cfg.Dhcp != nil {
		dhcpService, err = NewDhcpService(cfg, db)
		if err != nil {
			log.Fatalf("failed to initialize DHCP service: %v", err)
		}
		dhcpService.Start()
		log.Printf("DHCP lease tracking started")
	}

	// Web push service (VAPID keys persisted in the database).
	pushService, err = NewPushService(db)
	if err != nil {
		log.Fatalf("failed to initialize push service: %v", err)
	}

	// Optional Bambu Labs printer monitoring.
	if len(cfg.BambuPrinters) > 0 {
		printerStreamRegistry = NewPrinterStreamRegistry()
		bambuService, err = NewBambuService(cfg, vdevManager, pushService, db, printerStreamRegistry)
		if err != nil {
			log.Fatalf("failed to initialize Bambu service: %v", err)
		}
		bambuService.Start()
		log.Printf("Bambu printer monitoring started for %d printer(s)", len(cfg.BambuPrinters))

		// Periodic camera snapshots (requires ffmpeg for H.264 -> JPEG decoding).
		printerSnapshotter = NewPrinterSnapshotter(printerStreamRegistry, snapshotStore, bambuService)
		printerSnapshotter.Start()
	}

	// Optional Anycubic resin printer monitoring (TCP polling).
	if len(cfg.AnycubicPrinters) > 0 {
		anycubicService = NewAnycubicService(cfg, vdevManager, pushService, db)
		anycubicService.Start()
		log.Printf("Anycubic printer monitoring started for %d printer(s)", len(cfg.AnycubicPrinters))
	}

	// Optional exit-board MQTT publisher.
	if cfg.ExitBoard != nil && cfg.ExitBoard.MQTTPrefix != "" {
		exitBoardService = NewExitBoardService(cfg, vdevManager, mqttAdapter)
		exitBoardService.Start()
		log.Printf("Exit board publishing to %s/<room_id>", cfg.ExitBoard.MQTTPrefix)
	}

	fiberCfg := fiber.Config{}
	// When behind a trusted reverse proxy (e.g. Traefik), derive the real
	// client IP from the X-Forwarded-For header instead of the proxy's IP.
	if len(cfg.Web.TrustedProxies) > 0 {
		fiberCfg.TrustProxy = true
		fiberCfg.TrustProxyConfig = fiber.TrustProxyConfig{Proxies: cfg.Web.TrustedProxies}
		fiberCfg.ProxyHeader = fiber.HeaderXForwardedFor
	}
	app := fiber.New(fiberCfg)

	// Prometheus
	promRegistry := prometheus.NewRegistry()
	promCollector := NewPrometheusCollector(vdevManager, cfg)
	promRegistry.MustRegister(promCollector)

	// Routes
	app.Use(func(c fiber.Ctx) error {
		hostname := c.Hostname()
		for _, domain := range cfg.Web.SpaceapiDomains {
			if domain == hostname {
				return handleSpaceAPI(c)
			}
		}
		return c.Next()
	})

	app.Get("/metrics", adaptor.HTTPHandler(promhttp.HandlerFor(promRegistry, promhttp.HandlerOpts{})))
	app.Get("/image/:name", AuthMiddleware, handleImage)
	app.Get("/robots.txt", handleRobots)
	app.Get("/api/v1/all-devices", handleDevices)
	app.Get("/api/v1/live-ws", websocket.New(handleLiveWs))
	app.Get("/api/v1/room-states", handleGetRoomStates)
	app.Get("/api/v1/camera-snapshot/:filename", AuthMiddleware, snapshotStore.HandleSnapshot)
	app.Get("/api/v1/auth/login", handleLoginRequest)
	app.Get("/api/v1/auth/callback", handleAuthCallback)
	app.Get("/api/v1/auth/me", handleMe)
	app.Post("/api/v1/auth/logout", handleLogout)
	app.Post("/api/v1/auth/backchannel-logout", handleBackchannelLogout)
	app.Post("/api/v1/auth/tablet-auth", handleTabletAuth)
	app.Get("/api/v1/reservations", TabletAuthMiddleware, handleReservations)
	app.Post("/api/v1/control-relay", AuthMiddleware, handleControlRelay)
	app.Get("/api/v1/spaceapi", handleSpaceAPI)
	app.Get("/api/v1/app-config", handleAppConfig)
	app.Get("/health", handleHealth)
	app.Get("/api/v1/device-history", handleDeviceHistory)
	app.Get("/api/v1/stats/usage-heatmap", handleUsageHeatmap)
	app.Get("/api/v1/stats/power", handlePowerStats)
	app.Get("/api/v1/problems", AuthMiddleware, handleProblems)
	app.Get("/api/v1/debug/pprof-heap", AuthMiddleware, DebugAccessAuthMiddleware, handlePprofHeap)
	app.Get("/api/v1/dhcp/leases", AuthMiddleware, handleDhcpLeases)
	app.Get("/api/v1/printer-thumbnail/+", handlePrinterThumbnail)
	app.Get("/api/v1/printer-stream/+", AuthMiddleware, requirePrinterStream, websocket.New(handlePrinterStreamWs))
	app.Get("/api/v1/push/vapid-public-key", handlePushVapidKey)
	app.Post("/api/v1/push/subscribe", handlePushSubscribe)
	app.Post("/api/v1/push/unsubscribe", handlePushUnsubscribe)
	app.Get("/api/v1/emergency-entry", handleEmergencyEntryStatus)
	app.Post("/api/v1/emergency-entry/open", handleEmergencyEntryOpen)

	SetupFrontend(app, *devFrontend)

	log.Printf("Starting Fiber server on %s", cfg.Web.ListenAddress)
	if err := app.Listen(cfg.Web.ListenAddress); err != nil {
		log.Fatalf("Fiber server failed: %v", err)
	}
}

func handleDeviceHistory(c fiber.Ctx) error {
	deviceName := c.Query("device")
	if deviceName == "" {
		return c.Status(fiber.StatusBadRequest).SendString("Missing device query parameter")
	}

	// 24 hours in milliseconds
	duration := int64(24 * 60 * 60 * 1000)
	history, err := vdevHistoryRepo.GetDeviceHistory(deviceName, duration)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
	}

	return c.JSON(history)
}

type ControlRelayRequest struct {
	ID    string `json:"id"`
	State string `json:"state"` // "ON" or "OFF"
}

func handleControlRelay(c fiber.Ctx) error {
	var req ControlRelayRequest
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(err.Error())
	}

	if mqttAdapter == nil {
		return c.Status(fiber.StatusServiceUnavailable).SendString("MQTT adapter not initialized")
	}

	log.Printf("User %s requested to turn %s relay %s", c.Locals("username"), req.State, req.ID)

	if err := mqttAdapter.ControlDevice(req.ID, req.State); err != nil {
		// Differentiate between user error (bad ID/State) and system error?
		// For now, simpler to just return 400 or 500 based on error content,
		// but standardizing on 500 for control failures is acceptable for this scope
		// unless we strictly parse validation errors.
		// Given validation happens in ControlDevice, let's treat it as potentially bad request if verification fails.
		// Use 400 if validation error, 500 if MQTT error.
		// For simplicity/speed, returning 400 is safer for "invalid state" etc.
		return c.Status(fiber.StatusBadRequest).SendString(err.Error())
	}

	return c.SendStatus(fiber.StatusOK)
}

func fetchAndCacheImage(name string) {
	url := fmt.Sprintf("%s/api/%s/latest.webp?height=900&cache=%d", FRIGATE_URL, name, time.Now().Unix())
	resp, err := http.Get(url)
	if err != nil {
		log.Printf("Error fetching image for camera %s: %v", name, err)
		return
	}
	defer resp.Body.Close()

	imgBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("Error reading image for camera %s: %v", name, err)
		return
	}

	cameraImages.Store(name, CameraImage{
		Data:      imgBytes,
		Timestamp: time.Now(),
	})
}

func handleImage(c fiber.Ctx) error {
	name := c.Params("name")
	if val, ok := cameraImages.Load(name); ok {
		img := val.(CameraImage)
		c.Set("Content-Type", "image/webp")
		c.Set("Cache-Control", "no-cache")
		c.Set("Last-Modified", img.Timestamp.Format(http.TimeFormat))
		c.Set("Content-Length", fmt.Sprintf("%d", len(img.Data)))
		return c.Status(fiber.StatusOK).Send(img.Data)
	}
	return fiber.ErrNotFound
}

var robotsTxt = []byte(`User-agent: *
Disallow: /`)

func handleRobots(c fiber.Ctx) error {
	c.Set("Content-Type", "text/plain")
	c.Set("Cache-Control", "no-cache")
	return c.Status(fiber.StatusOK).Send(robotsTxt)
}

func handleDevices(c fiber.Ctx) error {
	if mqttAdapter == nil {
		return c.Status(fiber.StatusServiceUnavailable).SendString("MQTT adapter not initialized")
	}
	devices := vdevManager.Devices()

	c.Set("Cache-Control", "no-cache")
	return c.Status(fiber.StatusOK).JSON(devices)
}

type roomMapEntry struct {
	SlugName   string          `json:"slug_name"`
	Name       LocalizedString `json:"name"`
	MapSquares [][2]int        `json:"map_squares"`
}

func handleAppConfig(c fiber.Ctx) error {
	cfg := MustLoadConfig()

	audioURL := ""
	var audioHelpURL LocalizedString
	if cfg.AudioSystem != nil {
		audioURL = cfg.AudioSystem.AmdusiasWsURL
		audioHelpURL = cfg.AudioSystem.LocalizedHelpURL
	}

	var roomsMap []roomMapEntry
	for _, r := range cfg.Rooms {
		if len(r.MapSquares) > 0 {
			roomsMap = append(roomsMap, roomMapEntry{
				SlugName:   r.SlugName,
				Name:       r.LocalizedName,
				MapSquares: r.MapSquares,
			})
		}
	}

	return c.JSON(fiber.Map{
		"branding":               cfg.Branding,
		"nav_links":              cfg.NavLinks,
		"has_extra_power_meters": len(cfg.ExtraPowerMeters) > 0,
		"has_emergency_entry":    cfg.EmergencyEntry != nil,
		"audio_system_ws_url":    audioURL,
		"audio_system_help_url":  audioHelpURL,
		"rooms_map":              roomsMap,
		"version": fiber.Map{
			"git_repo_url":    GitRepoURL,
			"git_commit_hash": GitCommitHash,
			"git_commit_date": GitCommitDate,
		},
	})
}

func handleHealth(c fiber.Ctx) error {
	return c.SendString("OK")
}

func handlePprofHeap(c fiber.Ctx) error {
	c.Set("Content-Type", "application/octet-stream")
	c.Set("Content-Disposition", "attachment; filename=heap.pprof")
	if err := pprof.WriteHeapProfile(c.Response().BodyWriter()); err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
	}
	return nil
}
