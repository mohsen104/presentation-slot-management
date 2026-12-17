package file_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/app"
	files "github.com/yourorg/presentation-slot-management/internal/modules/file"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/objectstore"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
)

type harness struct {
	router            *gin.Engine
	pool              *pgxpool.Pool
	store             *objectstore.Store
	svc               *files.Service
	cfg               config.FilesConfig
	tx                database.TxManager
	owner, other      uuid.UUID
	token, otherToken string
	bucket, endpoint  string
}

func setup(t *testing.T, configure ...func(*config.Config)) *harness {
	t.Helper()
	dbURL, redisAddr, endpoint := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_REDIS_ADDR"), os.Getenv("TEST_S3_ENDPOINT")
	if dbURL == "" || redisAddr == "" || endpoint == "" {
		t.Skip("set TEST_DATABASE_URL, TEST_REDIS_ADDR and TEST_S3_ENDPOINT to run file integration tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dbURL)
	require.NoError(t, err)
	schema := "files_" + uuid.NewString()
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE"); admin.Close() })
	poolCfg, err := pgxpool.ParseConfig(dbURL)
	require.NoError(t, err)
	poolCfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	paths, err := filepath.Glob("../../../migrations/*.up.sql")
	require.NoError(t, err)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(raw))
		require.NoError(t, err)
	}
	cacheClient, err := cache.NewCache(ctx, config.RedisConfig{Addr: redisAddr})
	require.NoError(t, err)
	t.Cleanup(func() { _ = cacheClient.Close() })
	storageCfg := config.StorageConfig{Enabled: true, Endpoint: endpoint, Region: "us-east-1", Bucket: "test-files-" + uuid.NewString(), AccessKey: os.Getenv("TEST_S3_ACCESS_KEY"), SecretKey: os.Getenv("TEST_S3_SECRET_KEY"), RequestTimeout: 5 * time.Second}
	store := objectstore.New(storageCfg)
	require.NoError(t, store.EnsureBucket(ctx))
	// Buckets and objects created by this test are isolated and removed afterwards.
	client := s3.New(s3.Options{Region: storageCfg.Region, BaseEndpoint: aws.String(endpoint), UsePathStyle: true, Credentials: credentials.NewStaticCredentialsProvider(storageCfg.AccessKey, storageCfg.SecretKey, "")})
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		objects, err := client.ListObjectsV2(cleanup, &s3.ListObjectsV2Input{Bucket: aws.String(storageCfg.Bucket)})
		if err == nil {
			for _, obj := range objects.Contents {
				_, _ = client.DeleteObject(cleanup, &s3.DeleteObjectInput{Bucket: aws.String(storageCfg.Bucket), Key: obj.Key})
			}
		}
		_, _ = client.DeleteBucket(cleanup, &s3.DeleteBucketInput{Bucket: aws.String(storageCfg.Bucket)})
	})
	fileCfg := config.FilesConfig{MaxFileBytes: 1 << 20, QuotaBytes: 2 << 20, AllowedMIMEs: []string{"text/plain", "image/png", "application/pdf"}, MaxConcurrentUploads: 2, CleanupInterval: time.Second, StaleAfter: 15 * time.Minute}
	cfg := &config.Config{App: config.AppConfig{Environment: config.EnvTest, APIVersion: "v1"}, HTTP: config.HTTPConfig{MaxBodyBytes: 1024, RequestTimeout: 15 * time.Second}, Storage: storageCfg, Files: fileCfg,
		JWT: config.JWTConfig{Secret: "test-secret-at-least-32-characters-long", Issuer: "files-test", Audience: "files-test", AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour}, Auth: config.AuthConfig{ProfileCacheTTL: time.Minute, RateLimitWindow: time.Minute, LoginRateLimit: 100, RegisterRateLimit: 100, MaxFailedAttempts: 5, FailureWindow: time.Minute, LockoutBaseDuration: time.Second, LockoutMaxDuration: time.Minute}, RateLimit: config.RateLimitConfig{RequestsPerWindow: 1000, Window: time.Minute}, CORS: config.CORSConfig{AllowedOrigins: []string{"http://localhost:3000"}}}
	for _, apply := range configure {
		apply(cfg)
	}
	fileCfg = cfg.Files
	owner, other := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{owner, other} {
		_, err = pool.Exec(ctx, "INSERT INTO users(id,name,email,password_hash) VALUES($1,'test',$2,'unused-test-hash')", id, id.String()+"@example.test")
		require.NoError(t, err)
	}
	jwt := security.NewJWTManager(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.AccessTokenTTL).WithAudience(cfg.JWT.Audience)
	token, err := jwt.IssueAccessToken(owner)
	require.NoError(t, err)
	otherToken, err := jwt.IssueAccessToken(other)
	require.NoError(t, err)
	tx := database.NewTxManager(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	gin.SetMode(gin.TestMode)
	router := app.NewRouter(&app.App{Config: cfg, Logger: log, DB: &database.Postgres{Pool: pool}, Cache: cacheClient, Storage: store, TxManager: tx})
	svc := files.NewService(files.NewRepository(pool), store, tx, fileCfg, log)
	return &harness{router: router, pool: pool, store: store, svc: svc, cfg: fileCfg, tx: tx, owner: owner, other: other, token: token, otherToken: otherToken, bucket: storageCfg.Bucket, endpoint: endpoint}
}
func (h *harness) request(method, path, token string, data []byte, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	out := httptest.NewRecorder()
	h.router.ServeHTTP(out, req)
	return out
}
func uploadBody(name string, data []byte) ([]byte, string) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	part, _ := writer.CreateFormFile("file", name)
	_, _ = part.Write(data)
	_ = writer.WriteField("description", "test description")
	_ = writer.Close()
	return buffer.Bytes(), writer.FormDataContentType()
}
func dataOf(t *testing.T, out *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var envelope map[string]any
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope), out.Body.String())
	return envelope["data"].(map[string]any)
}

func TestPrivateFileLifecycle(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	content := bytes.Repeat([]byte("hello file storage\n"), 200) // Exceeds the ordinary JSON body limit.
	payload, ctype := uploadBody("../café-test.png", content)
	require.Equal(t, 401, h.request("POST", "/api/v1/files", "", payload, ctype).Code)
	out := h.request("POST", "/api/v1/files", h.token, payload, ctype)
	require.Equal(t, 201, out.Code, out.Body.String())
	metadata := dataOf(t, out)
	id := metadata["id"].(string)
	require.Equal(t, "text/plain", metadata["detected_mime"])
	require.Equal(t, "café-test.png", metadata["original_name"])
	require.NotContains(t, metadata, "object_key")
	require.NotContains(t, metadata, "owner_id")
	sum := sha256.Sum256(content)
	require.Equal(t, hex.EncodeToString(sum[:]), metadata["sha256"])
	for _, tc := range []struct{ method, path, body string }{{"GET", "/api/v1/files/" + id, ""}, {"GET", "/api/v1/files/" + id + "/download", ""}, {"PATCH", "/api/v1/files/" + id, `{"name":"stolen"}`}, {"DELETE", "/api/v1/files/" + id, ""}} {
		out = h.request(tc.method, tc.path, h.otherToken, []byte(tc.body), "application/json")
		require.Equal(t, 404, out.Code, tc.path)
	}
	out = h.request("GET", "/api/v1/files/"+id+"/download", h.token, nil, "")
	require.Equal(t, 200, out.Code)
	require.Equal(t, content, out.Body.Bytes())
	require.Contains(t, out.Header().Get("Content-Disposition"), "attachment")
	require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
	var key string
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT object_key FROM stored_files WHERE id=$1", id).Scan(&key))
	response, err := http.Get(h.endpoint + "/" + h.bucket + "/" + key)
	require.NoError(t, err)
	response.Body.Close()
	require.Contains(t, []int{403, 401}, response.StatusCode)
	out = h.request("PATCH", "/api/v1/files/"+id, h.token, []byte(`{"name":"renamed.txt","description":""}`), "application/json")
	require.Equal(t, 200, out.Code, out.Body.String())
	require.Equal(t, "renamed.txt", dataOf(t, out)["name"])
	out = h.request("GET", "/api/v1/files?search=renamed&mime=text/plain&sort_by=size_bytes&sort_dir=asc", h.token, nil, "")
	require.Equal(t, 200, out.Code)
	require.Len(t, dataOf(t, out)["items"], 1)
	out = h.request("GET", "/api/v1/files", h.otherToken, nil, "")
	require.Empty(t, dataOf(t, out)["items"])
	out = h.request("GET", "/api/v1/files/usage", h.token, nil, "")
	require.Equal(t, float64(len(content)), dataOf(t, out)["used_bytes"])
	out = h.request("DELETE", "/api/v1/files/"+id, h.token, nil, "")
	require.Equal(t, 200, out.Code, out.Body.String())
	require.Equal(t, 200, h.request("DELETE", "/api/v1/files/"+id, h.token, nil, "").Code)
	require.Equal(t, 404, h.request("GET", "/api/v1/files/"+id, h.token, nil, "").Code)
	_, err = h.store.Get(ctx, key)
	require.ErrorIs(t, err, objectstore.ErrNotFound)
	usage, err := h.svc.Usage(ctx, h.owner.String())
	require.NoError(t, err)
	require.Zero(t, usage.UsedBytes)
	ready := h.request("GET", "/ready", "", nil, "")
	require.Equal(t, 200, ready.Code)
}

func TestFileInputAndQuota(t *testing.T) {
	h := setup(t)
	for _, tc := range []struct {
		name   string
		data   []byte
		status int
	}{{"empty.txt", nil, 400}, {"bad.svg", []byte("<html><script>bad()</script></html>"), 400}, {"large.txt", bytes.Repeat([]byte("a"), (1<<20)+1), 413}} {
		body, ctype := uploadBody(tc.name, tc.data)
		out := h.request("POST", "/api/v1/files", h.token, body, ctype)
		require.Equal(t, tc.status, out.Code, out.Body.String())
	}
	usage, err := h.svc.Usage(context.Background(), h.owner.String())
	require.NoError(t, err)
	require.Zero(t, usage.UsedBytes)
	small := h.cfg
	small.QuotaBytes = 1 << 20
	svc := files.NewService(files.NewRepository(h.pool), h.store, h.tx, small, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var wg sync.WaitGroup
	outcomes := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Upload(context.Background(), h.owner.String(), "test.txt", "", bytes.Repeat([]byte("x"), 3*(1<<18)))
			outcomes <- err
		}()
	}
	wg.Wait()
	close(outcomes)
	success, conflict := 0, 0
	for err := range outcomes {
		if err == nil {
			success++
		} else {
			require.Contains(t, err.Error(), "quota")
			conflict++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, conflict)
	usage, err = svc.Usage(context.Background(), h.owner.String())
	require.NoError(t, err)
	require.Equal(t, int64(3*(1<<18)), usage.UsedBytes)
}

type faultStore struct {
	files.ObjectStore
	putErr, deleteErr bool
}

func (s faultStore) Put(ctx context.Context, key string, data []byte, mime string) error {
	if err := s.ObjectStore.Put(ctx, key, data, mime); err != nil {
		return err
	}
	if s.putErr {
		return errors.New("ambiguous PUT response")
	}
	return nil
}
func (s faultStore) Delete(ctx context.Context, key string) error {
	if s.deleteErr {
		return errors.New("temporary deletion outage")
	}
	return s.ObjectStore.Delete(ctx, key)
}

type failingReady struct{ files.Repository }

func (failingReady) Ready(context.Context, uuid.UUID) (files.File, error) {
	return files.File{}, errors.New("metadata finalization failed")
}
func TestFileRecovery(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := files.NewRepository(h.pool)
	failed := files.NewService(repo, faultStore{ObjectStore: h.store, putErr: true, deleteErr: true}, h.tx, h.cfg, log)
	_, err := failed.Upload(ctx, h.owner.String(), "pending.txt", "", []byte("recover me"))
	require.Error(t, err)
	usage, err := h.svc.Usage(ctx, h.owner.String())
	require.NoError(t, err)
	require.Equal(t, int64(len("recover me")), usage.UsedBytes)
	var state string
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT status FROM stored_files WHERE owner_id=$1", h.owner).Scan(&state))
	require.Equal(t, "deleting", state)
	require.NoError(t, h.svc.Reconcile(ctx))
	require.NoError(t, h.svc.Reconcile(ctx))
	usage, err = h.svc.Usage(ctx, h.owner.String())
	require.NoError(t, err)
	require.Zero(t, usage.UsedBytes)
	failed = files.NewService(failingReady{repo}, h.store, h.tx, h.cfg, log)
	_, err = failed.Upload(ctx, h.owner.String(), "rollback.txt", "", []byte("recover metadata"))
	require.Error(t, err)
	usage, err = h.svc.Usage(ctx, h.owner.String())
	require.NoError(t, err)
	require.Zero(t, usage.UsedBytes)
	// Pending uploads are protected from normal deletion; only stale ones reconcile.
	id := uuid.New()
	f := files.File{}
	f.ID = id
	f.OwnerID = h.owner
	f.ObjectKey = h.owner.String() + "/" + id.String()
	f.Name = "stale.txt"
	f.OriginalName = f.Name
	f.SizeBytes = 10
	f.DetectedMIME = "text/plain"
	f.SHA256 = strings.Repeat("0", 64)
	require.NoError(t, h.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := repo.Reserve(ctx, h.owner, 10, h.cfg.QuotaBytes); err != nil {
			return err
		}
		_, err := repo.Create(ctx, f)
		return err
	}))
	err = h.svc.Delete(ctx, h.owner.String(), id.String())
	require.ErrorContains(t, err, "in progress")
	require.NoError(t, h.svc.Reconcile(ctx))
	usage, err = h.svc.Usage(ctx, h.owner.String())
	require.NoError(t, err)
	require.Equal(t, int64(10), usage.UsedBytes)
	_, err = h.pool.Exec(ctx, "UPDATE stored_files SET created_at=NOW()-INTERVAL '20 minutes' WHERE id=$1", id)
	require.NoError(t, err)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- h.svc.Reconcile(ctx) }()
	}
	wg.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	usage, err = h.svc.Usage(ctx, h.owner.String())
	require.NoError(t, err)
	require.Zero(t, usage.UsedBytes)
}
