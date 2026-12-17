package notification_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	notif "github.com/yourorg/presentation-slot-management/internal/modules/notification"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/app"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
)

type harness struct {
	router      *gin.Engine
	pool        *pgxpool.Pool
	cfg         *config.Config
	application *app.App
	cache       *cache.Cache
}

func setup(t *testing.T) *harness {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	redisAddr := os.Getenv("TEST_REDIS_ADDR")
	if dbURL == "" || redisAddr == "" {
		t.Skip("set TEST_DATABASE_URL and TEST_REDIS_ADDR for notification integration tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dbURL)
	require.NoError(t, err)
	schema := "notification_" + uuid.NewString()
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE"); admin.Close() })
	cfgPool, err := pgxpool.ParseConfig(dbURL)
	require.NoError(t, err)
	cfgPool.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfgPool)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	paths, err := filepath.Glob("../../../migrations/*.up.sql")
	require.NoError(t, err)
	for _, path := range paths {
		sql, err := os.ReadFile(path)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(sql))
		require.NoError(t, err)
	}
	c, err := cache.NewCache(ctx, config.RedisConfig{Addr: redisAddr, KeyPrefix: schema})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	cfg := &config.Config{
		Notification: config.NotificationConfig{Enabled: true, MaxBulkSize: 1000, DefaultPageSize: 20, MaxPageSize: 100, RedisChannel: "notifications:events", HeartbeatInterval: time.Second, SyncInterval: time.Second, ReconnectInterval: time.Second, BufferSize: 64, MaxConnectionsPerUser: 10, MaxConnections: 100, WriteTimeout: time.Second, PublishTimeout: time.Second},
		App:          config.AppConfig{Environment: config.EnvTest, APIVersion: "v1"},
		HTTP:         config.HTTPConfig{MaxBodyBytes: 2048, RequestTimeout: 10 * time.Second},
		JWT:          config.JWTConfig{Secret: "test-secret-at-least-32-characters-long", Issuer: "test", Audience: "test", AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour},
		Auth:         config.AuthConfig{LoginRateLimit: 1000, RegisterRateLimit: 1000, RateLimitWindow: time.Minute, MaxFailedAttempts: 3, FailureWindow: time.Minute, LockoutBaseDuration: time.Second, LockoutMaxDuration: 4 * time.Second, ProfileCacheTTL: time.Minute},
		RateLimit:    config.RateLimitConfig{RequestsPerWindow: 1000, Window: time.Minute},
		CORS:         config.CORSConfig{AllowedOrigins: []string{"http://localhost:3000"}},
	}
	gin.SetMode(gin.TestMode)
	application := &app.App{Config: cfg, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: &database.Postgres{Pool: pool}, Cache: c, TxManager: database.NewTxManager(pool)}
	router := app.NewRouter(application)
	t.Cleanup(application.Notifications.Hub.Close)
	return &harness{router: router, pool: pool, cfg: cfg, application: application, cache: c}
}
func (h *harness) request(method, path, body, token string) (int, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	out := httptest.NewRecorder()
	h.router.ServeHTTP(out, req)
	var result map[string]any
	_ = json.Unmarshal(out.Body.Bytes(), &result)
	return out.Code, result
}

func (h *harness) user(t *testing.T) (uuid.UUID, string) {
	t.Helper()
	id := uuid.New()
	_, err := h.pool.Exec(context.Background(), "INSERT INTO users (id,name,email,password_hash) VALUES ($1,'Test',$2,'not-used')", id, id.String()+"@example.test")
	require.NoError(t, err)
	token, err := security.NewJWTManager(h.cfg.JWT.Secret, h.cfg.JWT.Issuer, h.cfg.JWT.AccessTokenTTL).WithAudience(h.cfg.JWT.Audience).IssueAccessToken(id)
	require.NoError(t, err)
	return id, token
}
func input(ids ...uuid.UUID) contract.SendInput {
	return contract.SendInput{Target: contract.Users(ids...), Title: "Example", Body: "Hello", Source: "test", Data: map[string]any{"action_url": "/inbox"}}
}
func TestInboxIsolationAndTransactions(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, ta := h.user(t)
	b, tb := h.user(t)
	other, to := h.user(t)
	_ = other
	svc := h.application.Notifications.Service
	in := input(a, b, a)
	in.IdempotencyKey = "unique-test"
	id, err := svc.Send(ctx, in)
	require.NoError(t, err)
	same, err := svc.Send(ctx, in)
	require.NoError(t, err)
	require.Equal(t, id, same)
	in.Body = "different"
	_, err = svc.Send(ctx, in)
	require.Error(t, err)
	var count int
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT count(*) FROM notifications").Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT count(*) FROM notification_recipients").Scan(&count))
	require.Equal(t, 2, count)
	for _, path := range []string{"/notifications", "/notifications/stream", "/notifications/unread-count"} {
		status, _ := h.request("GET", "/api/v1"+path, "", "")
		require.Equal(t, 401, status)
	}
	status, _ := h.request("GET", "/api/v1/notifications/"+id.String(), "", to)
	require.Equal(t, 404, status)
	require.NoError(t, svc.SetRead(ctx, a, id, true))
	n, err := svc.UnreadCount(ctx, a)
	require.NoError(t, err)
	require.Zero(t, n)
	n, err = svc.UnreadCount(ctx, b)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.NoError(t, svc.Delete(ctx, a, id, false))
	require.NoError(t, svc.Delete(ctx, a, id, false))
	status, _ = h.request("GET", "/api/v1/notifications/"+id.String(), "", ta)
	require.Equal(t, 404, status)
	status, _ = h.request("GET", "/api/v1/notifications/"+id.String(), "", tb)
	require.Equal(t, 200, status)
	conn, cleanup, err := h.application.Notifications.Hub.Subscribe(b)
	require.NoError(t, err)
	defer cleanup()
	sentinel := errors.New("business failure")
	var rollback uuid.UUID
	err = h.application.TxManager.WithinTx(ctx, func(tx context.Context) error {
		var e error
		rollback, e = svc.Send(tx, input(b))
		require.NoError(t, e)
		select {
		case <-conn.Messages:
			t.Fatal("published before commit")
		default:
		}
		return sentinel
	})
	require.ErrorIs(t, err, sentinel)
	_, err = svc.AdminGet(ctx, rollback)
	require.Error(t, err)
	select {
	case <-conn.Messages:
		t.Fatal("published after rollback")
	default:
	}
	require.NoError(t, h.application.TxManager.WithinTx(ctx, func(tx context.Context) error {
		_, e := svc.Send(tx, input(b))
		select {
		case <-conn.Messages:
			t.Fatal("published before outer commit")
		default:
		}
		return e
	}))
	select {
	case e := <-conn.Messages:
		require.Equal(t, "notification.created", e.Type)
	case <-time.After(time.Second):
		t.Fatal("missing committed event")
	}
	for i := 0; i < 4; i++ {
		_, err = svc.Send(ctx, input(b))
		require.NoError(t, err)
	}
	page, err := svc.List(ctx, b, notif.ListRequest{Limit: 2})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	require.True(t, page.HasMore)
	next, err := svc.List(ctx, b, notif.ListRequest{Limit: 2, Cursor: page.NextCursor})
	require.NoError(t, err)
	require.NotEqual(t, page.Items[0].ID, next.Items[0].ID)
	require.Error(t, svc.ReadMany(ctx, b, []uuid.UUID{id, uuid.New()}, false))
	n, err = svc.UnreadCount(ctx, b)
	require.NoError(t, err)
	require.Greater(t, n, int64(0))
	require.NoError(t, svc.ReadMany(ctx, b, nil, true))
	n, err = svc.UnreadCount(ctx, b)
	require.NoError(t, err)
	require.Zero(t, n)
	require.NoError(t, svc.Delete(ctx, b, uuid.Nil, true))
	page, err = svc.List(ctx, b, notif.ListRequest{})
	require.NoError(t, err)
	require.Empty(t, page.Items)
	for _, table := range []string{"notification_events", "roles", "permissions", "resources"} {
		var exists bool
		require.NoError(t, h.pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))
		require.False(t, exists)
	}
}
func TestConcurrentIdempotencyExpiryAndAudience(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.user(t)
	b, _ := h.user(t)
	svc := h.application.Notifications.Service
	in := input(a, b)
	in.IdempotencyKey = "race"
	var wg sync.WaitGroup
	ids := make(chan uuid.UUID, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); id, err := svc.Send(ctx, in); ids <- id; errs <- err }()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var first uuid.UUID
	for id := range ids {
		if first == uuid.Nil {
			first = id
		}
		require.Equal(t, first, id)
	}

	expired := time.Now().Add(-time.Hour)
	invalid := input(a)
	invalid.ExpiresAt = &expired
	_, err := svc.Send(ctx, invalid)
	require.Error(t, err)
	var count int
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT count(*) FROM notifications").Scan(&count))
	require.Equal(t, 1, count)
	_, err = h.pool.Exec(ctx, "UPDATE notifications SET created_at=NOW()-INTERVAL '2 days', expires_at=NOW()-INTERVAL '1 day'")
	require.NoError(t, err)
	n, err := svc.UnreadCount(ctx, a)
	require.NoError(t, err)
	require.Zero(t, n)
	_, err = svc.Get(ctx, a, first)
	require.Error(t, err)
	require.Error(t, svc.SetRead(ctx, a, first, true))
	page, err := svc.List(ctx, a, notif.ListRequest{})
	require.NoError(t, err)
	require.Empty(t, page.Items)
	in = input(a)
	in.Target = contract.All()
	_, err = svc.Send(ctx, in)
	require.NoError(t, err)
	in.Target = contract.Group("team")
	_, err = svc.Send(ctx, in)
	require.Error(t, err)
	small := h.cfg.Notification
	small.MaxBulkSize = 1
	limited := notif.NewService(notif.NewRepository(h.pool), h.application.TxManager, small, nil, nil, notif.NewMetrics())
	in.Target = contract.All()
	_, err = limited.Send(ctx, in)
	require.Error(t, err)
}

type admin struct{ allowed bool }

func (a admin) CanManageNotifications(context.Context, uuid.UUID) (bool, error) {
	return a.allowed, nil
}

type resolver struct{ ids []uuid.UUID }

func (r resolver) Resolve(context.Context, contract.Target) ([]uuid.UUID, error) { return r.ids, nil }
func TestManagementExplicitlyConfigured(t *testing.T) {
	h := setup(t)
	a, token := h.user(t)
	status, _ := h.request("GET", "/api/v1/admin/notifications", "", token)
	require.Equal(t, 404, status)
	h.cfg.Notification.AdminEnabled = true
	h.router = app.NewRouter(h.application)
	status, _ = h.request("GET", "/api/v1/admin/notifications", "", token)
	require.Equal(t, 403, status)
	h.application.NotificationAuthorizer = admin{true}
	h.application.NotificationResolver = resolver{[]uuid.UUID{a}}
	status, body := h.request("POST", "/api/v1/admin/notifications", `{"title":"Hi","body":"Test","target":{"type":"group","group":"team"}}`, token)
	require.Equal(t, 201, status, body)
	id := body["data"].(map[string]any)["id"].(string)
	var creator uuid.UUID
	require.NoError(t, h.pool.QueryRow(context.Background(), "SELECT created_by FROM notifications WHERE id=$1", id).Scan(&creator))
	require.Equal(t, a, creator)
	status, _ = h.request("GET", "/api/v1/admin/notifications/"+id+"/recipients", "", token)
	require.Equal(t, 200, status)
}
func TestCrossReplicaPubSubAndRedisFailureLocalDelivery(t *testing.T) {
	h := setup(t)
	a, _ := h.user(t)
	cfg := h.cfg.Notification
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	second := notif.NewModule(h.pool, h.cache, h.application.TxManager, cfg, h.application.Logger, nil, nil)
	defer second.Hub.Close()
	done := make(chan struct{})
	go func() { second.Run(ctx); close(done) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("subscriber shutdown timed out")
		}
	}()
	c, unsub, err := second.Hub.Subscribe(a)
	require.NoError(t, err)
	defer unsub()
	select {
	case e := <-c.Messages:
		require.Equal(t, "notification.sync_required", e.Type)
	case <-time.After(3 * time.Second):
		t.Fatal("subscription not ready")
	}
	id, err := h.application.Notifications.Service.Send(context.Background(), input(a))
	require.NoError(t, err)
	select {
	case e := <-c.Messages:
		require.Equal(t, "notification.created", e.Type)
		require.Contains(t, string(e.Data), id.String())
	case <-time.After(3 * time.Second):
		t.Fatal("cross-replica delivery failed")
	}
	require.NoError(t, h.application.Notifications.Service.SetRead(context.Background(), a, id, true))
	select {
	case e := <-c.Messages:
		require.Equal(t, "notification.read", e.Type)
	case <-time.After(3 * time.Second):
		t.Fatal("read sync failed")
	}

	// A real Redis subscriber disconnect must resubscribe and resume remote delivery.
	require.NoError(t, h.cache.Client().Do(context.Background(), "CLIENT", "KILL", "TYPE", "pubsub").Err())
	require.Eventually(t, func() bool {
		counts, err := h.cache.Client().PubSubNumSub(context.Background(), h.cache.Key(cfg.RedisChannel)).Result()
		return err == nil && counts[h.cache.Key(cfg.RedisChannel)] > 0
	}, 4*time.Second, 20*time.Millisecond)
	resumed, err := h.application.Notifications.Service.Send(context.Background(), input(a))
	require.NoError(t, err)
	timer := time.NewTimer(4 * time.Second)
	resumedOK := false
	for !resumedOK {
		select {
		case e := <-c.Messages:
			if e.Type == "notification.created" {
				require.Contains(t, string(e.Data), resumed.String())
				resumedOK = true
			}
		case <-timer.C:
			t.Fatal("delivery did not resume after Redis reconnect")
		}
	}
	timer.Stop()
	isolated, err := cache.NewCache(context.Background(), config.RedisConfig{Addr: os.Getenv("TEST_REDIS_ADDR"), KeyPrefix: "different-project"})
	require.NoError(t, err)
	local := notif.NewModule(h.pool, isolated, h.application.TxManager, cfg, h.application.Logger, nil, nil)
	defer local.Hub.Close()
	lc, unsubLocal, err := local.Hub.Subscribe(a)
	require.NoError(t, err)
	defer unsubLocal()
	require.NoError(t, isolated.Close())
	_, err = local.Service.Send(context.Background(), input(a))
	require.NoError(t, err)
	select {
	case e := <-lc.Messages:
		require.Equal(t, "notification.created", e.Type)
	case <-time.After(time.Second):
		t.Fatal("Redis outage prevented local delivery")
	}
}
func TestSSEHTTPTimeoutSyncAndExpiry(t *testing.T) {
	h := setup(t)
	a, token := h.user(t)
	h.cfg.HTTP.RequestTimeout = 30 * time.Millisecond
	h.router = app.NewRouter(h.application)
	server := httptest.NewUnstartedServer(h.router)
	server.Config.WriteTimeout = 50 * time.Millisecond
	server.Start()
	defer server.Close()
	defer h.application.Notifications.Hub.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/v1/notifications/stream", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 200, res.StatusCode)
	require.Contains(t, res.Header.Get("Content-Type"), "text/event-stream")
	lines := make(chan string, 30)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	waitEvent := func(name string) {
		t.Helper()
		timer := time.NewTimer(4 * time.Second)
		defer timer.Stop()
		for {
			select {
			case line, ok := <-lines:
				require.True(t, ok, "SSE closed early")
				if line == "event: "+name {
					return
				}
			case <-timer.C:
				t.Fatal("missing SSE event: " + name)
			}
		}
	}
	waitEvent("connected")
	waitEvent("notification.sync_required") // exceeds the ordinary request deadline
	_, err = h.application.Notifications.Service.Send(context.Background(), input(a))
	require.NoError(t, err)
	waitEvent("notification.created")
	_, err = h.pool.Exec(context.Background(), "UPDATE users SET deleted_at=NOW() WHERE id=$1", a)
	require.NoError(t, err)
	end := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-lines:
			if !ok {
				return
			}
		case <-end:
			t.Fatal("inactive user's stream remained open")
		}
	}
}
func TestSSETokenExpiry(t *testing.T) {
	h := setup(t)
	a, _ := h.user(t)
	token, err := security.NewJWTManager(h.cfg.JWT.Secret, h.cfg.JWT.Issuer, 2*time.Second).WithAudience(h.cfg.JWT.Audience).IssueAccessToken(a)
	require.NoError(t, err)
	server := httptest.NewServer(h.router)
	defer server.Close()
	defer h.application.Notifications.Hub.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/v1/notifications/stream", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 200, res.StatusCode)
	_, err = io.Copy(io.Discard, res.Body)
	require.NoError(t, err)
	require.NoError(t, ctx.Err())
}

func TestExpiredRetryAndOptInRetention(t *testing.T) {
	h := setup(t)
	a, _ := h.user(t)
	ctx := context.Background()
	svc := h.application.Notifications.Service
	expiry := time.Now().Add(time.Second)
	in := input(a)
	in.ExpiresAt = &expiry
	in.IdempotencyKey = "expiry-retry"
	id, err := svc.Send(ctx, in)
	require.NoError(t, err)
	timer := time.NewTimer(max(time.Until(expiry)+10*time.Millisecond, time.Millisecond))
	<-timer.C
	retry, err := svc.Send(ctx, in)
	require.NoError(t, err)
	require.Equal(t, id, retry)
	n, err := svc.UnreadCount(ctx, a)
	require.NoError(t, err)
	require.Zero(t, n)
	in.IdempotencyKey = "new-expired"
	_, err = svc.Send(ctx, in)
	require.Error(t, err)
	_, err = h.pool.Exec(ctx, "UPDATE notifications SET created_at=NOW()-INTERVAL '30 days'")
	require.NoError(t, err)
	disabledCtx, stop := context.WithCancel(ctx)
	disabledDone := make(chan struct{})
	go func() { svc.RunRetention(disabledCtx); close(disabledDone) }()
	stop()
	<-disabledDone
	var count int
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT count(*) FROM notifications").Scan(&count))
	require.Equal(t, 1, count)
	cfg := h.cfg.Notification
	cfg.RetentionDays = 7
	enabled := notif.NewService(notif.NewRepository(h.pool), h.application.TxManager, cfg, nil, nil, notif.NewMetrics())
	cleanupCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { enabled.RunRetention(cleanupCtx); close(done) }()
	defer func() { cancel(); <-done }()
	require.Eventually(t, func() bool {
		var n int
		err := h.pool.QueryRow(ctx, "SELECT count(*) FROM notifications").Scan(&n)
		return err == nil && n == 0
	}, 3*time.Second, 20*time.Millisecond)
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT count(*) FROM notification_recipients").Scan(&count))
	require.Zero(t, count)
}
