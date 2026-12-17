package notification

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/yourorg/presentation-slot-management/internal/modules/notification/sse"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
)

type wireChange struct {
	Origin         string      `json:"origin"`
	Users          []uuid.UUID `json:"users"`
	Event          string      `json:"event"`
	NotificationID uuid.UUID   `json:"notification_id"`
}
type Realtime struct {
	hub     *sse.Hub
	cache   *cache.Cache
	cfg     config.NotificationConfig
	metrics *Metrics
	log     *slog.Logger
	origin  string
}

func NewRealtime(hub *sse.Hub, c *cache.Cache, cfg config.NotificationConfig, m *Metrics, log *slog.Logger) *Realtime {
	return &Realtime{hub: hub, cache: c, cfg: cfg, metrics: m, log: log, origin: uuid.NewString()}
}
func (r *Realtime) channel() string { return r.cache.Key(r.cfg.RedisChannel) }
func (r *Realtime) emit(w wireChange) {
	payload, _ := json.Marshal(struct {
		NotificationID uuid.UUID `json:"notification_id"`
		SyncRequired   bool      `json:"sync_required"`
	}{w.NotificationID, true})
	r.hub.Publish(w.Users, sse.Event{Type: w.Event, Data: payload})
}

// Change delivers locally first. Redis failure never rolls back a committed inbox.
func (r *Realtime) Change(users []uuid.UUID, event string, id uuid.UUID) {
	w := wireChange{Origin: r.origin, Users: users, Event: event, NotificationID: id}
	r.emit(w)
	data, _ := json.Marshal(w)
	ctx, cancel := context.WithTimeout(context.Background(), r.cfg.PublishTimeout)
	defer cancel()
	start := time.Now()
	defer func() { r.metrics.PublishDuration.Observe(time.Since(start).Seconds()) }()
	if err := r.cache.Client().Publish(ctx, r.channel(), data).Err(); err != nil {
		r.metrics.RedisErrors.WithLabelValues("publish").Inc()
		r.log.Warn("notification Redis publish failed; periodic sync will reconcile")
	}
}

// Run tolerates Redis outages, observes reconnect acknowledgements and closes the hub on shutdown.
func (r *Realtime) Run(ctx context.Context) {
	ps := r.cache.Client().Subscribe(ctx, r.channel())
	defer ps.Close()
	defer r.hub.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = ps.Close()
		case <-done:
		}
	}()
	for ctx.Err() == nil {
		value, err := ps.ReceiveTimeout(ctx, time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if e, ok := err.(net.Error); ok && e.Timeout() {
				continue
			}
			r.metrics.RedisErrors.WithLabelValues("subscribe").Inc()
			r.hub.SyncAll()
			timer := time.NewTimer(250 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			continue
		}
		switch v := value.(type) {
		case *redis.Subscription:
			r.hub.SyncAll()
		case *redis.Message:
			var w wireChange
			if len(v.Payload) > 1<<20 || json.Unmarshal([]byte(v.Payload), &w) != nil || len(w.Users) > r.cfg.MaxBulkSize || !oneOf(w.Event, "notification.created", "notification.read", "notification.unread", "notification.read_all", "notification.deleted", "notification.deleted_all") {
				r.metrics.RedisErrors.WithLabelValues("decode").Inc()
				continue
			}
			if w.Origin != r.origin {
				r.emit(w)
			}
		}
	}
}
