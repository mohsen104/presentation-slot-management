// Package app is the application's composition root: it wires together
// configuration and shared infrastructure dependencies (logger, database,
// cache) that are then injected into feature constructors.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/modules/notification"
	"github.com/yourorg/presentation-slot-management/internal/modules/user"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/objectstore"
	"github.com/yourorg/presentation-slot-management/pkg/logger"
)

// App bundles the shared infrastructure dependencies used throughout the
// application. It holds no business logic and no global state — it is
// constructed once in main() and passed explicitly to whatever needs it.
type App struct {
	Notifications          *notification.Module
	NotificationResolver   contract.RecipientResolver
	NotificationAuthorizer contract.AdminAuthorizer
	Storage                *objectstore.Store
	BackgroundTasks        []func(context.Context)
	Config                 *config.Config
	Logger                 *slog.Logger
	DB                     *database.Postgres
	Cache                  *cache.Cache
	TxManager              database.TxManager
}

// New builds the App by loading configuration and establishing connections
// to all external dependencies. It fails fast if any dependency cannot be
// initialized, so a broken deployment never serves traffic.
func New(ctx context.Context) (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("app: failed to load config: %w", err)
	}

	log := logger.New(cfg.Log.Level)

	db, err := database.NewPostgres(ctx, cfg.Postgres)
	if err != nil {
		return nil, fmt.Errorf("app: failed to connect to postgres: %w", err)
	}

	redisCache, err := cache.NewCache(ctx, cfg.Redis)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("app: failed to connect to redis: %w", err)
	}

	var store *objectstore.Store
	if cfg.Storage.Enabled {
		store = objectstore.New(cfg.Storage)
		setupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err = store.EnsureBucket(setupCtx)
		cancel()
		if err != nil {
			_ = redisCache.Close()
			db.Close()
			return nil, fmt.Errorf("app: initialize object storage: %w", err)
		}
	}

	if cfg.SeedUser.Enabled {
		seedCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		created, err := user.SeedInitialUser(seedCtx, user.NewSeedRepository(db.Pool), user.CreateUserRequest{Name: cfg.SeedUser.Name, Email: cfg.SeedUser.Email, Password: cfg.SeedUser.Password})
		cancel()
		if err != nil {
			_ = redisCache.Close()
			db.Close()
			return nil, fmt.Errorf("app: seed initial account: %w", err)
		}
		log.Info("initial account seed completed", slog.Bool("created", created))
	}
	application := &App{
		Storage:   store,
		Config:    cfg,
		Logger:    log,
		DB:        db,
		Cache:     redisCache,
		TxManager: database.NewTxManager(db.Pool),
	}
	initializeNotifications(application)
	return application, nil
}

// Close releases all infrastructure resources held by the App. It should be
// called once during graceful shutdown.
func (a *App) Close() {
	if a.Notifications != nil {
		a.Notifications.Hub.Close()
	}
	if a.Cache != nil {
		if err := a.Cache.Close(); err != nil {
			a.Logger.Error("failed to close redis client", slog.String("error", err.Error()))
		}
	}
	if a.DB != nil {
		a.DB.Close()
	}
}
