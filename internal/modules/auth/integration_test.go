package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
)

type harness struct {
	router *gin.Engine
	pool   *pgxpool.Pool
	cfg    *config.Config
}

func setup(t *testing.T) *harness {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	redisAddr := os.Getenv("TEST_REDIS_ADDR")
	if dbURL == "" || redisAddr == "" {
		t.Skip("set TEST_DATABASE_URL and TEST_REDIS_ADDR for auth integration tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dbURL)
	require.NoError(t, err)
	schema := "auth_" + uuid.NewString()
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
	c, err := cache.NewCache(ctx, config.RedisConfig{Addr: redisAddr})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	cfg := &config.Config{
		App:       config.AppConfig{Environment: config.EnvTest, APIVersion: "v1"},
		HTTP:      config.HTTPConfig{MaxBodyBytes: 2048, RequestTimeout: 10 * time.Second},
		JWT:       config.JWTConfig{Secret: "test-secret-at-least-32-characters-long", Issuer: "test", Audience: "test", AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour},
		Auth:      config.AuthConfig{LoginRateLimit: 1000, RegisterRateLimit: 1000, RateLimitWindow: time.Minute, MaxFailedAttempts: 3, FailureWindow: time.Minute, LockoutBaseDuration: time.Second, LockoutMaxDuration: 4 * time.Second, ProfileCacheTTL: time.Minute},
		RateLimit: config.RateLimitConfig{RequestsPerWindow: 1000, Window: time.Minute},
		CORS:      config.CORSConfig{AllowedOrigins: []string{"http://localhost:3000"}},
	}
	gin.SetMode(gin.TestMode)
	router := app.NewRouter(&app.App{Config: cfg, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: &database.Postgres{Pool: pool}, Cache: c, TxManager: database.NewTxManager(pool)})
	return &harness{router: router, pool: pool, cfg: cfg}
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

const testPassword = "test-password-12345!"

func payload(email string) string {
	b, _ := json.Marshal(map[string]string{"name": "Example User", "email": email, "password": testPassword})
	return string(b)
}
func (h *harness) register(t *testing.T, email string) string {
	t.Helper()
	status, body := h.request("POST", "/api/v1/auth/register", payload(email), "")
	require.Equal(t, 201, status, body)
	return body["data"].(map[string]any)["id"].(string)
}
func (h *harness) login(t *testing.T, email string) (string, string) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"email": email, "password": testPassword})
	status, body := h.request("POST", "/api/v1/auth/login", string(b), "")
	require.Equal(t, 200, status, body)
	data := body["data"].(map[string]any)
	return data["access_token"].(string), data["refresh_token"].(string)
}
func refreshPayload(token string) string {
	b, _ := json.Marshal(map[string]string{"refresh_token": token})
	return string(b)
}
func email() string { return uuid.NewString() + "@example.test" }

func TestAuthAndUserCRUD(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	for _, table := range []string{"roles", "user_roles", "role_permissions", "permissions", "resources"} {
		var exists bool
		require.NoError(t, h.pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))
		require.False(t, exists, table)
	}
	address := email()
	id := h.register(t, "  "+strings.ToUpper(address)+"  ")
	var hash, normalized string
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT password_hash,email FROM users WHERE id=$1", id).Scan(&hash, &normalized))
	require.True(t, strings.HasPrefix(hash, "$argon2id$"))
	require.Equal(t, address, normalized)
	require.NoError(t, security.ComparePassword(hash, testPassword))
	status, _ := h.request("POST", "/api/v1/auth/register", payload(strings.ToUpper(address)), "")
	require.Equal(t, 409, status)
	// Display names are not account identities and may repeat.
	h.register(t, email())
	status, body := h.request("POST", "/api/v1/auth/login", `{"email":"`+address+`","password":"incorrect-password"}`, "")
	require.Equal(t, 401, status)
	wrongMessage := body["message"]
	status, body = h.request("POST", "/api/v1/auth/login", `{"email":"`+email()+`","password":"incorrect-password"}`, "")
	require.Equal(t, 401, status)
	require.Equal(t, wrongMessage, body["message"])
	access, refresh := h.login(t, address)
	var stored string
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT token_hash FROM refresh_tokens WHERE user_id=$1", id).Scan(&stored))
	require.Equal(t, security.HashToken(refresh), stored)
	require.NotEqual(t, refresh, stored)
	status, body = h.request("GET", "/api/v1/me", "", access)
	require.Equal(t, 200, status)
	encoded, _ := json.Marshal(body)
	require.NotContains(t, string(encoded), "password")
	for _, field := range []string{"roles", "permissions", "resources"} {
		require.NotContains(t, body["data"].(map[string]any), field)
	}
	for _, path := range []string{"/debug/pprof/", "/debug/pprof/heap", "/api/v1/me/roles", "/api/v1/me/permissions", "/api/v1/me/access", "/api/v1/admin/users", "/api/v1/roles", "/api/v1/permissions", "/api/v1/resources"} {
		status, _ = h.request("GET", path, "", access)
		require.Equal(t, 404, status)
	}

	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/v1/users/" + id, ""},
		{"PATCH", "/api/v1/users/" + id, `{"name":"new"}`},
		{"DELETE", "/api/v1/users/" + id, ""},
	} {
		status, _ = h.request(tc.method, tc.path, tc.body, "")
		require.Equal(t, 401, status)
	}
	managedID := h.register(t, email())
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		status, _ = h.request(method, "/api/v1/users/"+managedID, "", access)
		require.Equal(t, 404, status)
	}
	changed := email()
	status, body = h.request("PATCH", "/api/v1/users/"+id, `{"email":" `+strings.ToUpper(changed)+` ","name":" Updated "}`, access)
	require.Equal(t, 200, status, body)
	require.Equal(t, changed, body["data"].(map[string]any)["email"])
	status, _ = h.request("DELETE", "/api/v1/users/"+id, "", access)
	require.Equal(t, 200, status)
	status, _ = h.request("GET", "/api/v1/me", "", access)
	require.Equal(t, 401, status) // Even after warming the profile cache.
	status, _ = h.request("POST", "/api/v1/auth/refresh", refreshPayload(refresh), "")
	require.Equal(t, 401, status)
	status, _ = h.request("POST", "/api/v1/auth/login", `{"email":"`+changed+`","password":"`+testPassword+`"}`, "")
	require.Equal(t, 401, status)
	status, _ = h.request("POST", "/api/v1/auth/register", payload(changed), "")
	require.Equal(t, 409, status) // Deleted identities stay reserved.
}

func TestRefreshReuseLogoutAndExpiry(t *testing.T) {
	h := setup(t)
	address := email()
	id := h.register(t, address)
	access, old := h.login(t, address)
	var initialExpiry time.Time
	require.NoError(t, h.pool.QueryRow(context.Background(), "SELECT expires_at FROM refresh_tokens WHERE token_hash=$1", security.HashToken(old)).Scan(&initialExpiry))
	status, body := h.request("POST", "/api/v1/auth/refresh", refreshPayload(old), "")
	require.Equal(t, 200, status, body)
	next := body["data"].(map[string]any)["refresh_token"].(string)
	var nextExpiry time.Time
	require.NoError(t, h.pool.QueryRow(context.Background(), "SELECT expires_at FROM refresh_tokens WHERE token_hash=$1", security.HashToken(next)).Scan(&nextExpiry))
	require.True(t, initialExpiry.Equal(nextExpiry))
	status, _ = h.request("POST", "/api/v1/auth/refresh", refreshPayload(old), "")
	require.Equal(t, 401, status)
	status, _ = h.request("POST", "/api/v1/auth/refresh", refreshPayload(next), "")
	require.Equal(t, 401, status) // Revocation persisted despite returning 401.
	_, a := h.login(t, address)
	_, b := h.login(t, address)
	status, _ = h.request("POST", "/api/v1/auth/logout", refreshPayload(a), access)
	require.Equal(t, 200, status)
	status, _ = h.request("POST", "/api/v1/auth/refresh", refreshPayload(a), "")
	require.Equal(t, 401, status)
	status, _ = h.request("POST", "/api/v1/auth/refresh", refreshPayload(b), "")
	require.Equal(t, 200, status)
	status, _ = h.request("POST", "/api/v1/auth/logout-all", "", access)
	require.Equal(t, 200, status)
	var active int
	require.NoError(t, h.pool.QueryRow(context.Background(), "SELECT count(*) FROM refresh_tokens WHERE user_id=$1 AND status='active'", id).Scan(&active))
	require.Zero(t, active)
	_, expired := h.login(t, address)
	_, err := h.pool.Exec(context.Background(), "UPDATE refresh_tokens SET expires_at=NOW()-INTERVAL '1 second' WHERE token_hash=$1", security.HashToken(expired))
	require.NoError(t, err)
	status, _ = h.request("POST", "/api/v1/auth/refresh", refreshPayload(expired), "")
	require.Equal(t, 401, status)
}

func TestConcurrentRefreshRevokesFamily(t *testing.T) {
	h := setup(t)
	address := email()
	h.register(t, address)
	_, token := h.login(t, address)
	type result struct {
		status int
		body   map[string]any
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, body := h.request("POST", "/api/v1/auth/refresh", refreshPayload(token), "")
			results <- result{status, body}
		}()
	}
	wg.Wait()
	close(results)
	success, denied := 0, 0
	var next string
	for res := range results {
		switch res.status {
		case 200:
			success++
			next = res.body["data"].(map[string]any)["refresh_token"].(string)
		case 401:
			denied++
		default:
			t.Fatalf("unexpected refresh status %d: %v", res.status, res.body)
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, denied)
	status, _ := h.request("POST", "/api/v1/auth/refresh", refreshPayload(next), "")
	require.Equal(t, 401, status)
}

func TestLoginLockoutAndStrictBodies(t *testing.T) {
	h := setup(t)
	address := email()
	h.register(t, address)
	for i := 0; i < 3; i++ {
		status, _ := h.request("POST", "/api/v1/auth/login", `{"email":"`+address+`","password":"incorrect-password"}`, "")
		if i < 2 {
			require.Equal(t, 401, status)
		} else {
			require.Equal(t, 429, status)
		}
	}
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"`+address+`","password":"`+testPassword+`"}`))
	out := httptest.NewRecorder()
	h.router.ServeHTTP(out, req)
	require.Equal(t, 429, out.Code)
	seconds, err := strconv.Atoi(out.Header().Get("Retry-After"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, seconds, 1)
	for _, body := range []string{`{"name":"test","email":"` + email() + `","password":"short"}`, `{"name":"test","email":"` + email() + `","password":"` + testPassword + `","unknown_field":true}`, `null`} {
		status, _ := h.request("POST", "/api/v1/auth/register", body, "")
		require.Equal(t, 400, status)
	}
	large := `{"name":"` + string(bytes.Repeat([]byte("a"), 3000)) + `"}`
	status, _ := h.request("POST", "/api/v1/auth/register", large, "")
	require.Equal(t, 413, status)
}
