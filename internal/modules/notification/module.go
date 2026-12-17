package notification

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/modules/notification/sse"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
)

type Module struct {
	Service  *Service
	Handler  *Handler
	Hub      *sse.Hub
	Realtime *Realtime
	Metrics  *Metrics
}

func NewModule(pool *pgxpool.Pool, c *cache.Cache, tx database.TxManager, cfg config.NotificationConfig, log *slog.Logger, resolver contract.RecipientResolver, authorizer contract.AdminAuthorizer) *Module {
	m := NewMetrics()
	hub := sse.NewHub(cfg.MaxConnectionsPerUser, cfg.MaxConnections, cfg.BufferSize, func() { m.Dropped.WithLabelValues("buffer_full").Inc() })
	realtime := NewRealtime(hub, c, cfg, m, log)
	service := NewService(NewRepository(pool), tx, cfg, realtime, resolver, m)
	return &Module{Service: service, Handler: NewHandler(service, hub, cfg, m, authorizer), Hub: hub, Realtime: realtime, Metrics: m}
}
func (m *Module) Run(ctx context.Context) { m.Realtime.Run(ctx) }
