package app

import (
	"context"
	"database/sql"
	"fmt"

	"time"

	"2L1nk/internal/api/handlers"
	"2L1nk/internal/config"
	"2L1nk/internal/db"
	"2L1nk/internal/gate"
	"2L1nk/internal/hub"
	infradb "2L1nk/internal/infrastructure/db"
	"2L1nk/internal/logger"
	"2L1nk/internal/models"
	"2L1nk/internal/server"
	"2L1nk/internal/service"
	"2L1nk/internal/session"
	"2L1nk/internal/utils"

	"go.uber.org/zap"
)

type App struct {
	server *server.Server
	logger *logger.Logger
	db     *sql.DB
}

// New wires up the application. logFile is an optional path for log output.
// suppressStdout silences stdout logging (used for --tempserver direct mode).
func New(cfg *config.Config, g *gate.Gate, logFile string, suppressStdout bool) *App {
	logg, err := logger.New(logger.Config{
		Level:          "debug",
		JSON:           false,
		OutputFile:     logFile,
		SuppressStdout: suppressStdout,
	})
	if err != nil {
		panic(err)
	}

	database, err := db.Setup(cfg.DBPath, logg)
	if err != nil {
		logg.Fatal("failed to initialize database", zap.Error(err))
	}

	gateRepo := infradb.NewGateRepository(database)
	if err := g.SetRepo(gateRepo); err != nil {
		logg.Fatal("failed to initialize gate repo", zap.Error(err))
	}

	sessionStore := session.NewStore()
	nonceStore := utils.NewNonceStore(60 * time.Second)
	// Dedicated replay store for per-message signatures (V-02). Separate
	// namespace from HTTP/WS auth nonces so the two cannot collide and TTLs
	// can evolve independently.
	msgNonceStore := utils.NewNonceStore(60 * time.Second)

	healthRepo := infradb.NewHealthRepository(database)
	roomRepo := infradb.NewRoomRepository(database)
	msgRepo := infradb.NewMessageRepository(database)
	userRepo := infradb.NewUserRepository(database)

	g.SetLogger(logg.Logger)
	maxUsesStr := "unlimited"
	if g.MaxUses() > 0 {
		maxUsesStr = fmt.Sprintf("max %d", g.MaxUses())
	}
	logg.Info("gate initialized", zap.String("key", g.Key()), zap.String("max_uses", maxUsesStr))

	healthSvc := service.NewHealthService(healthRepo, logg)
	gateSvc := service.NewGateService(g, sessionStore, userRepo, logg)
	roomSvc := service.NewRoomService(roomRepo, logg)
	msgSvc := service.NewMessageService(msgRepo, logg)

	services := service.NewContainer(healthSvc, gateSvc, roomSvc, msgSvc)

	mainHub := hub.New(sessionStore, msgNonceStore, logg)
	mainHub.SetRoomLoader(func(roomID string) *hub.LoadedRoom {
		room, err := roomSvc.GetRoomByID(roomID)
		if err != nil || room == nil {
			return nil
		}
		members, err := roomSvc.GetMembersWithPublicKeys(roomID)
		if err != nil {
			return nil
		}
		hubMembers := make([]hub.MemberKeyInfo, len(members))
		for i, m := range members {
			hubMembers[i] = hub.MemberKeyInfo{
				FP:               m.Fingerprint,
				X25519PublicKey:  m.X25519PublicKey,
				Ed25519PublicKey: m.Ed25519PublicKey,
				Mode:             models.UserMode(m.Mode),
			}
		}
		return &hub.LoadedRoom{
			RoomID:       room.ID,
			Name:         room.Name,
			HostFP:       room.HostFP,
			KeyCreatorFP: room.KeyCreatorFP,
			Epoch:        room.CurrentEpoch,
			Members:      hubMembers,
		}
	})
	go mainHub.Run()

	startEventConsumer(mainHub, roomSvc, msgSvc, logg)

	handler := handlers.NewHandler(services, mainHub, sessionStore, logg, nonceStore)
	srv := server.New(cfg, handler, sessionStore, nonceStore)

	return &App{
		server: srv,
		logger: logg,
		db:     database,
	}
}

func (a *App) Start() error {
	defer a.logger.Sync()
	return a.server.Start()
}

func (a *App) Stop(ctx context.Context) error {
	defer a.logger.Sync()
	err := a.server.Stop(ctx)
	// Close the DB so SQLite checkpoints the WAL and releases its file handles;
	// --tempserver can only wipe the files after this.
	if cerr := a.db.Close(); cerr != nil && err == nil {
		err = cerr
	}
	return err
}
