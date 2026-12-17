package presentation_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/app"
	"github.com/yourorg/presentation-slot-management/internal/modules/presentation"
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
		t.Skip("set TEST_DATABASE_URL and TEST_REDIS_ADDR for presentation integration tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dbURL)
	require.NoError(t, err)
	schema := "presentation_" + uuid.NewString()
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
func (h *harness) actor(t *testing.T, organizer bool) (uuid.UUID, string) {
	t.Helper()
	id := uuid.New()
	email := id.String() + "@example.test"
	_, err := h.pool.Exec(t.Context(), "INSERT INTO users(id,name,email,password_hash) VALUES ($1,'Test',$2,'unused')", id, email)
	require.NoError(t, err)
	if organizer {
		changed, err := presentation.SetOrganizer(t.Context(), h.pool, email, true)
		require.NoError(t, err)
		require.True(t, changed)
	}
	token, err := security.NewJWTManager(h.cfg.JWT.Secret, h.cfg.JWT.Issuer, time.Hour).WithAudience(h.cfg.JWT.Audience).IssueAccessToken(id)
	require.NoError(t, err)
	return id, token
}

func (h *harness) request(method, path, token, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	out := httptest.NewRecorder()
	h.router.ServeHTTP(out, req)
	return out
}

func call[T any](t *testing.T, h *harness, method, path, token, key string, body any, status int) T {
	t.Helper()
	var payload string
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		payload = string(data)
	}
	out := h.request(method, path, token, key, payload)
	require.Equal(t, status, out.Code, out.Body.String())
	var result struct {
		Data T `json:"data"`
	}
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &result))
	return result.Data
}

func createSchedule(t *testing.T, h *harness, organizer string, count int) (presentation.Round, []presentation.Slot, presentation.Room) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	round := call[presentation.Round](t, h, "POST", "/presentation-rounds", organizer, "", presentation.RoundInput{
		Title: "Final presentations", Timezone: "Asia/Tehran", BookingOpensAt: now.Add(-time.Hour),
		BookingClosesAt: now.Add(time.Hour), CancellationDeadline: now.Add(90 * time.Minute), RescheduleDeadline: now.Add(90 * time.Minute),
	}, 201)
	room := call[presentation.Room](t, h, "POST", "/presentation-rooms", organizer, "", presentation.RoomInput{Name: uuid.NewString(), Location: "Building A"}, 201)
	start := now.Add(2 * time.Hour)
	slots := call[[]presentation.Slot](t, h, "POST", "/presentation-rounds/"+round.ID.String()+"/slots/generate", organizer, "", presentation.GenerateInput{
		SlotInput: presentation.SlotInput{RoomID: room.ID, StartsAt: start, EndsAt: start.Add(time.Duration(count) * 15 * time.Minute)}, DurationMinutes: 15,
	}, 201)
	require.Len(t, slots, count)
	return round, slots, room
}

func TestBookingAndWaitlistLifecycle(t *testing.T) {
	h := setup(t)
	_, org := h.actor(t, true)
	_, outsider := h.actor(t, true)
	aID, a := h.actor(t, false)
	bID, b := h.actor(t, false)
	cID, c := h.actor(t, false)
	round, slots, room := createSchedule(t, h, org, 3)
	roundPath := "/presentation-rounds/" + round.ID.String()
	slot := func(i int) string { return "/presentation-slots/" + slots[i].ID.String() }
	call[any](t, h, "GET", roundPath, "", "", nil, 401)
	call[any](t, h, "GET", roundPath, a, "", nil, 404)
	call[any](t, h, "PATCH", roundPath, outsider, "", presentation.RoundPatch{}, 404)
	call[any](t, h, "POST", roundPath+"/slots", org, "", presentation.SlotInput{RoomID: room.ID, StartsAt: slots[0].StartsAt.Add(time.Minute), EndsAt: slots[0].EndsAt}, 409)
	call[presentation.Round](t, h, "POST", roundPath+"/publish", org, "", nil, 200)
	bookingA := call[presentation.Booking](t, h, "POST", slot(0)+"/bookings", a, "reserve-a", nil, 201)
	require.Equal(t, bookingA.ID, call[presentation.Booking](t, h, "POST", slot(0)+"/bookings", a, "reserve-a", nil, 201).ID)
	call[any](t, h, "POST", slot(1)+"/bookings", a, "reserve-a", nil, 409)
	call[any](t, h, "POST", slot(1)+"/bookings", a, "", nil, 409)
	call[any](t, h, "DELETE", "/users/"+aID.String(), a, "", nil, 409)
	bookingB := call[presentation.Booking](t, h, "POST", slot(1)+"/bookings", b, "", nil, 201)
	call[any](t, h, "POST", slot(0)+"/waitlist", b, "", presentation.WaitInput{}, 400)
	call[any](t, h, "POST", slot(0)+"/waitlist", b, "", presentation.WaitInput{AutoPromote: true}, 409)
	first := call[presentation.WaitEntry](t, h, "POST", slot(0)+"/waitlist", b, "", presentation.WaitInput{AutoPromote: true, SourceBookingID: &bookingB.ID}, 201)
	require.EqualValues(t, 1, first.Position)
	second := call[presentation.WaitEntry](t, h, "POST", slot(0)+"/waitlist", c, "", presentation.WaitInput{AutoPromote: true}, 201)
	require.EqualValues(t, 2, second.Position)
	call[any](t, h, "DELETE", "/presentation-waitlist/"+first.ID.String(), c, "", nil, 404)
	call[any](t, h, "GET", slot(0)+"/waitlist", a, "", nil, 403)
	call[any](t, h, "POST", "/presentation-bookings/"+bookingA.ID.String()+"/cancel", c, "", nil, 404)
	call[any](t, h, "POST", "/presentation-bookings/"+bookingA.ID.String()+"/reschedule", a, "retry-move", presentation.MoveInput{SlotID: slots[1].ID}, 409)
	require.Equal(t, slots[0].ID, call[[]presentation.Booking](t, h, "GET", "/me/presentation-bookings", a, "", nil, 200)[0].SlotID)
	moved := call[presentation.Booking](t, h, "POST", "/presentation-bookings/"+bookingA.ID.String()+"/reschedule", a, "retry-move", presentation.MoveInput{SlotID: slots[2].ID}, 200)
	require.Equal(t, slots[2].ID, moved.SlotID)
	require.Equal(t, moved, call[presentation.Booking](t, h, "POST", "/presentation-bookings/"+bookingA.ID.String()+"/reschedule", a, "retry-move", presentation.MoveInput{SlotID: slots[2].ID}, 200))
	require.Equal(t, slots[0].ID, call[[]presentation.Booking](t, h, "GET", "/me/presentation-bookings", b, "", nil, 200)[0].SlotID)
	require.Equal(t, "promoted", call[[]presentation.WaitEntry](t, h, "GET", "/me/presentation-waitlist", b, "", nil, 200)[0].Status)
	require.EqualValues(t, 1, call[[]presentation.WaitEntry](t, h, "GET", "/me/presentation-waitlist", c, "", nil, 200)[0].Position)
	call[any](t, h, "POST", "/presentation-bookings/"+bookingB.ID.String()+"/cancel", b, "", nil, 200)
	promoted := call[[]presentation.Booking](t, h, "GET", "/me/presentation-bookings", c, "", nil, 200)[0]
	require.Equal(t, slots[0].ID, promoted.SlotID)
	call[any](t, h, "POST", slot(0)+"/cancel", org, "", presentation.CancelInput{Reason: "Room unavailable"}, 200)
	require.NotNil(t, call[[]presentation.Booking](t, h, "GET", "/me/presentation-bookings", c, "", nil, 200)[0].CancelledAt)
	events := call[[]presentation.Event](t, h, "GET", roundPath+"/events", org, "", nil, 200)
	require.Len(t, events, 8)
	var notices int
	require.NoError(t, h.pool.QueryRow(t.Context(), `SELECT count(*) FROM notification_recipients r JOIN notifications n ON n.id=r.notification_id
        WHERE r.user_id=ANY($1::uuid[]) AND n.source='presentation'`, []uuid.UUID{aID, bID, cID}).Scan(&notices))
	require.Equal(t, 7, notices)
}

func TestConcurrentReservationsAcrossRouters(t *testing.T) {
	h := setup(t)
	_, org := h.actor(t, true)
	round, slots, _ := createSchedule(t, h, org, 1)
	call[any](t, h, "POST", "/presentation-rounds/"+round.ID.String()+"/publish", org, "", nil, 200)
	tokens := make([]string, 12)
	for i := range tokens {
		_, tokens[i] = h.actor(t, false)
	}
	second := *h
	application := &app.App{Config: h.cfg, Logger: h.application.Logger, DB: h.application.DB, Cache: h.cache, TxManager: database.NewTxManager(h.pool)}
	second.router = app.NewRouter(application)
	t.Cleanup(application.Notifications.Hub.Close)
	codes := make(chan int, len(tokens))
	start := make(chan struct{})
	var group sync.WaitGroup
	for i, token := range tokens {
		group.Go(func() {
			<-start
			replica := h
			if i%2 == 1 {
				replica = &second
			}
			codes <- replica.request("POST", "/presentation-slots/"+slots[0].ID.String()+"/bookings", token, "unique-"+token[len(token)-12:], "").Code
		})
	}
	close(start)
	group.Wait()
	close(codes)
	successes := 0
	for code := range codes {
		require.Contains(t, []int{201, 409}, code)
		if code == 201 {
			successes++
		}
	}
	require.Equal(t, 1, successes)
	var booked, notified int
	require.NoError(t, h.pool.QueryRow(t.Context(), "SELECT count(*) FROM presentation_bookings").Scan(&booked))
	require.NoError(t, h.pool.QueryRow(t.Context(), "SELECT count(*) FROM notifications WHERE source='presentation'").Scan(&notified))
	require.Equal(t, 1, booked)
	require.Equal(t, 1, notified)
}

func TestWaitlistWithdrawalDeadlinesAndSlotCancellation(t *testing.T) {
	h := setup(t)
	_, org := h.actor(t, true)
	_, owner := h.actor(t, false)
	_, waiting := h.actor(t, false)
	round, slots, _ := createSchedule(t, h, org, 1)
	roundPath := "/presentation-rounds/" + round.ID.String()
	slotPath := "/presentation-slots/" + slots[0].ID.String()
	call[any](t, h, "POST", roundPath+"/publish", org, "", nil, 200)
	booking := call[presentation.Booking](t, h, "POST", slotPath+"/bookings", owner, "", nil, 201)
	entry := call[presentation.WaitEntry](t, h, "POST", slotPath+"/waitlist", waiting, "", presentation.WaitInput{AutoPromote: true}, 201)
	call[any](t, h, "DELETE", "/presentation-waitlist/"+entry.ID.String(), waiting, "", nil, 200)
	entry = call[presentation.WaitEntry](t, h, "POST", slotPath+"/waitlist", waiting, "", presentation.WaitInput{AutoPromote: true}, 201)
	past := time.Now().Add(-time.Minute)
	call[any](t, h, "PATCH", roundPath, org, "", presentation.RoundPatch{BookingClosesAt: &past, CancellationDeadline: &past, RescheduleDeadline: &past}, 200)
	call[any](t, h, "POST", "/presentation-bookings/"+booking.ID.String()+"/cancel", owner, "", nil, 409)
	call[any](t, h, "POST", slotPath+"/cancel", org, "", presentation.CancelInput{Reason: "Organizer cancelled the session"}, 200)
	events := call[[]presentation.WaitEntry](t, h, "GET", "/me/presentation-waitlist", waiting, "", nil, 200)
	require.Equal(t, entry.ID, events[0].ID)
	require.Equal(t, "cancelled", events[0].Status)
	require.Equal(t, "withdrawn", events[1].Status)
}

func TestMoveAndPromotionRollbackOnNotificationError(t *testing.T) {
	h := setup(t)
	_, org := h.actor(t, true)
	_, owner := h.actor(t, false)
	_, waiter := h.actor(t, false)
	round, slots, _ := createSchedule(t, h, org, 2)
	call[any](t, h, "POST", "/presentation-rounds/"+round.ID.String()+"/publish", org, "", nil, 200)
	slotPath := "/presentation-slots/" + slots[0].ID.String()
	booking := call[presentation.Booking](t, h, "POST", slotPath+"/bookings", owner, "", nil, 201)
	call[presentation.WaitEntry](t, h, "POST", slotPath+"/waitlist", waiter, "", presentation.WaitInput{AutoPromote: true}, 201)
	_, err := h.pool.Exec(t.Context(), `ALTER TABLE notifications ADD CONSTRAINT test_reject_promotion
        CHECK (COALESCE(data->>'event','') <> 'promoted')`)
	require.NoError(t, err)
	movePath := "/presentation-bookings/" + booking.ID.String() + "/reschedule"
	input := presentation.MoveInput{SlotID: slots[1].ID}
	call[any](t, h, "POST", movePath, owner, "rollback-key", input, 500)
	require.Equal(t, slots[0].ID, call[[]presentation.Booking](t, h, "GET", "/me/presentation-bookings", owner, "", nil, 200)[0].SlotID)
	require.Empty(t, call[[]presentation.Booking](t, h, "GET", "/me/presentation-bookings", waiter, "", nil, 200))
	require.Equal(t, "waiting", call[[]presentation.WaitEntry](t, h, "GET", "/me/presentation-waitlist", waiter, "", nil, 200)[0].Status)
	_, err = h.pool.Exec(t.Context(), "ALTER TABLE notifications DROP CONSTRAINT test_reject_promotion")
	require.NoError(t, err)
	call[presentation.Booking](t, h, "POST", movePath, owner, "rollback-key", input, 200)
	require.Equal(t, slots[0].ID, call[[]presentation.Booking](t, h, "GET", "/me/presentation-bookings", waiter, "", nil, 200)[0].SlotID)
}
