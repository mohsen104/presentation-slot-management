package file_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
	files "github.com/yourorg/presentation-slot-management/internal/modules/file"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
	"github.com/yourorg/presentation-slot-management/internal/platform/observability/metrics"
)

type truncatedStore struct{ files.ObjectStore }

func (s truncatedStore) Get(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(strings.Repeat("x", 8192))), nil
}
func TestTruncatedDownloadAbortsAndRecordsFailure(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	data := bytes.Repeat([]byte("download me\n"), 1000)
	f, err := h.svc.Upload(ctx, h.owner.String(), "download.txt", "", data)
	require.NoError(t, err)
	svc := files.NewService(files.NewRepository(h.pool), truncatedStore{h.store}, h.tx, h.cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m := metrics.New(prometheus.NewRegistry())
	r := gin.New()
	r.Use(m.HTTPMiddleware(), middleware.Recovery(slog.New(slog.NewTextHandler(io.Discard, nil))))
	r.GET("/:id", func(c *gin.Context) { c.Set(middleware.ContextKeyUserID, h.owner.String()); c.Next() }, files.NewHandler(svc, h.cfg).WithDownloadObserver(m).Download)
	server := httptest.NewServer(r)
	defer server.Close()
	resp, err := server.Client().Get(server.URL + "/" + f.ID)
	require.NoError(t, err)
	require.Equal(t, 200, resp.StatusCode) // Header was committed before the source failed.
	received, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.Error(t, readErr)
	require.NotContains(t, string(received), "unexpected error")
	require.Less(t, len(received), len(data))
	require.Equal(t, float64(1), testutil.ToFloat64(m.FileDownloadsTotal.WithLabelValues("error")))
	require.Equal(t, float64(0), testutil.ToFloat64(m.HTTPRequestsInFlight))
}

type slowReader struct {
	*bytes.Reader
	pause time.Duration
}

func (r slowReader) Read(p []byte) (int, error) {
	time.Sleep(r.pause)
	if len(p) > 8192 {
		p = p[:8192]
	}
	return r.Reader.Read(p)
}
func TestUploadHasSeparateDeadlineAndReportsTimeout(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(map[bool]string{false: "slow_valid", true: "deadline"}[expired], func(t *testing.T) {
			h := setup(t, func(cfg *config.Config) {
				cfg.Files.UploadTimeout = 2 * time.Second
				cfg.HTTP.RequestTimeout = 50 * time.Millisecond
				if expired {
					cfg.Files.UploadTimeout = 100 * time.Millisecond
				}
			})
			server := httptest.NewUnstartedServer(h.router)
			server.Config.ReadTimeout = 20 * time.Millisecond
			server.Config.WriteTimeout = 30 * time.Millisecond
			server.Start()
			defer server.Close()
			payload, ctype := uploadBody("slow.txt", bytes.Repeat([]byte("a"), 128*1024))
			req, err := http.NewRequest("POST", server.URL+"/api/v1/files", slowReader{bytes.NewReader(payload), 15 * time.Millisecond})
			require.NoError(t, err)
			req.ContentLength = int64(len(payload))
			req.Header.Set("Content-Type", ctype)
			req.Header.Set("Authorization", "Bearer "+h.token)
			resp, err := server.Client().Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			want := 201
			if expired {
				want = 408
			}
			require.Equal(t, want, resp.StatusCode, string(body))
		})
	}
}
func TestDeletedAccountRetentionPolicy(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	f, err := h.svc.Upload(ctx, h.owner.String(), "retention.txt", "", []byte("retained then purged"))
	require.NoError(t, err)
	out := h.request("DELETE", "/api/v1/users/"+h.owner.String(), h.token, nil, "")
	require.Equal(t, 200, out.Code)
	require.NoError(t, h.svc.Reconcile(ctx)) // Default policy retains files.
	var status string
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT status FROM stored_files WHERE id=$1", f.ID).Scan(&status))
	require.Equal(t, "ready", status)
	cfg := h.cfg
	cfg.DeletedUserRetention = 24 * time.Hour
	svc := files.NewService(files.NewRepository(h.pool), faultStore{ObjectStore: h.store, deleteErr: true}, h.tx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, err = h.pool.Exec(ctx, "UPDATE users SET deleted_at=NOW()-interval '2 days' WHERE id=$1", h.owner)
	require.NoError(t, err)
	require.Error(t, svc.Reconcile(ctx))
	usage, err := h.svc.Usage(ctx, h.owner.String())
	require.NoError(t, err)
	require.Positive(t, usage.UsedBytes)
	svc = files.NewService(files.NewRepository(h.pool), h.store, h.tx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, svc.Reconcile(ctx))
	require.NoError(t, svc.Reconcile(ctx))
	usage, err = svc.Usage(ctx, h.owner.String())
	require.NoError(t, err)
	require.Zero(t, usage.UsedBytes)
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT status FROM stored_files WHERE id=$1", f.ID).Scan(&status))
	require.Equal(t, "deleted", status)
}
