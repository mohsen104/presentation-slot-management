package item_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/modules/item"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
)

// testPool isolates all test data in a fresh schema, including migration tests.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	require.NoError(t, err)
	schema := "test_" + uuid.New().String()
	identifier := pgx.Identifier{schema}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+identifier)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+identifier+" CASCADE"); admin.Close() })
	cfg, err := pgxpool.ParseConfig(url)
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	up, err := os.ReadFile("../../../migrations/000001_create_items.up.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(up))
	require.NoError(t, err)
	return pool
}

func TestHTTPPostgresCRUD(t *testing.T) {
	pool := testPool(t)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.Recovery(slog.New(slog.NewTextHandler(io.Discard, nil))), middleware.BodyLimit(1024), middleware.Timeout(time.Second))
	item.RegisterRoutes(router.Group("/api/v1"), item.NewHandler(item.NewService(item.NewRepository(pool))))
	request := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		var envelope map[string]any
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope), out.Body.String())
		return out.Code, envelope
	}
	status, body := request(http.MethodPost, "/api/v1/items", `{"name":"  Alpha  ","description":"old","active":true}`)
	require.Equal(t, 201, status)
	data := body["data"].(map[string]any)
	id := data["id"].(string)
	require.Equal(t, "Alpha", data["name"])
	status, _ = request(http.MethodPost, "/api/v1/items", `{"name":"alpha"}`)
	require.Equal(t, 409, status)
	status, _ = request(http.MethodPost, "/api/v1/items", `{"name":"Beta","active":false}`)
	require.Equal(t, 201, status)
	status, body = request(http.MethodPatch, "/api/v1/items/"+id, `{"active":false,"description":""}`)
	require.Equal(t, 200, status)
	data = body["data"].(map[string]any)
	require.Equal(t, false, data["active"])
	require.Equal(t, "", data["description"])
	require.Equal(t, "Alpha", data["name"])
	status, body = request(http.MethodGet, "/api/v1/items?active=false&sort_by=name&sort_dir=asc&limit=1", "")
	require.Equal(t, 200, status)
	data = body["data"].(map[string]any)
	require.Equal(t, float64(2), data["meta"].(map[string]any)["total"])
	require.Equal(t, "Alpha", data["items"].([]any)[0].(map[string]any)["name"])
	_, body = request(http.MethodGet, "/api/v1/items?active=false&sort_by=name&sort_dir=desc&limit=1", "")
	require.Equal(t, "Beta", body["data"].(map[string]any)["items"].([]any)[0].(map[string]any)["name"])
	_, body = request(http.MethodGet, "/api/v1/items?search=missing", "")
	require.Empty(t, body["data"].(map[string]any)["items"])
	_, body = request(http.MethodGet, "/api/v1/items?search=Beta", "")
	require.Len(t, body["data"].(map[string]any)["items"], 1)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/api/v1/items", `{"name":" "}`, 400},
		{"POST", "/api/v1/items", `{"name":"gamma","unknown":true}`, 400},
		{"POST", "/api/v1/items", `null`, 400},
		{"POST", "/api/v1/items", `{"name":"gamma"} {}`, 400},
		{"POST", "/api/v1/items", `{"name":"` + string(bytes.Repeat([]byte("a"), 1200)) + `"}`, 413},
		{"PATCH", "/api/v1/items/" + id, `{}`, 400},
		{"GET", "/api/v1/items?active=invalid", "", 400},
		{"GET", "/api/v1/items/not-a-uuid", "", 404},
	} {
		t.Run(fmt.Sprintf("%s_%d_%d", tc.method, tc.status, len(tc.body)), func(t *testing.T) { s, _ := request(tc.method, tc.path, tc.body); require.Equal(t, tc.status, s) })
	}
	status, _ = request(http.MethodDelete, "/api/v1/items/"+id, "")
	require.Equal(t, 200, status)
	status, _ = request(http.MethodGet, "/api/v1/items/"+id, "")
	require.Equal(t, 404, status)
	status, _ = request(http.MethodPatch, "/api/v1/items/"+id, `{"name":"restored"}`)
	require.Equal(t, 404, status)
	status, _ = request(http.MethodDelete, "/api/v1/items/"+id, "")
	require.Equal(t, 404, status)
	status, _ = request(http.MethodPost, "/api/v1/items", `{"name":"Alpha"}`)
	require.Equal(t, 201, status)
	var deleted int
	require.NoError(t, pool.QueryRow(context.Background(), "SELECT count(*) FROM items WHERE deleted_at IS NOT NULL").Scan(&deleted))
	require.Equal(t, 1, deleted)
}

func TestConcurrentUniqueness(t *testing.T) {
	pool := testPool(t)
	svc := item.NewService(item.NewRepository(pool))
	var wg sync.WaitGroup
	result := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Create(context.Background(), item.CreateRequest{Name: "same"})
			result <- err
		}()
	}
	wg.Wait()
	close(result)
	successes := 0
	conflicts := 0
	for err := range result {
		if err == nil {
			successes++
		} else {
			require.Contains(t, err.Error(), "already exists")
			conflicts++
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 7, conflicts)
}

func TestTransactionsAndMigrationRollback(t *testing.T) {
	pool := testPool(t)
	repo := item.NewRepository(pool)
	tx := database.NewTxManager(pool)
	svc := item.NewService(repo)
	ctx := context.Background()
	failure := errors.New("rollback")
	err := tx.WithinTx(ctx, func(ctx context.Context) error {
		_, err := svc.Create(ctx, item.CreateRequest{Name: "rolled back"})
		require.NoError(t, err)
		return failure
	})
	require.ErrorIs(t, err, failure)
	list, err := svc.List(ctx, item.ListRequest{})
	require.NoError(t, err)
	require.Empty(t, list.Items)
	err = tx.WithinTx(ctx, func(ctx context.Context) error {
		return tx.WithinTx(ctx, func(ctx context.Context) error {
			_, err := svc.Create(ctx, item.CreateRequest{Name: "committed"})
			return err
		})
	})
	require.NoError(t, err)
	// A cancellation still releases the transaction connection.
	err = tx.WithinTx(ctx, func(ctx context.Context) error {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := svc.Create(cancelled, item.CreateRequest{Name: "cancelled"})
		return err
	})
	require.Error(t, err)
	list, err = svc.List(ctx, item.ListRequest{})
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	down, err := os.ReadFile("../../../migrations/000001_create_items.down.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(down))
	require.NoError(t, err)
	up, err := os.ReadFile("../../../migrations/000001_create_items.up.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(up))
	require.NoError(t, err)
}
