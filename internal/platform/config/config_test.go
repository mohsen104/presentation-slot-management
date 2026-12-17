package config_test

import (
	"net/url"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
)

func TestDSNEscapesCredentials(t *testing.T) {
	cfg := config.PostgresConfig{Host: "::1", Port: "5432", User: "user@name", Password: "p@ss:/?#%", DBName: "app db", SSLMode: "require"}
	parsed, err := url.Parse(cfg.DSN())
	require.NoError(t, err)
	require.Equal(t, cfg.User, parsed.User.Username())
	password, _ := parsed.User.Password()
	require.Equal(t, cfg.Password, password)
	require.Equal(t, "[::1]:5432", parsed.Host)
	require.Equal(t, "/app db", parsed.Path)
}
func TestConfigValidation(t *testing.T) {
	for k, v := range map[string]string{"POSTGRES_HOST": "localhost", "POSTGRES_PORT": "5432", "POSTGRES_USER": "test", "POSTGRES_DB": "test", "REDIS_ADDR": "localhost:6379", "JWT_SECRET": "test-secret-at-least-32-characters-long"} {
		t.Setenv(k, v)
	}
	_, err := config.Load()
	require.NoError(t, err)
	t.Setenv("HTTP_WRITE_TIMEOUT", "1s")
	_, err = config.Load()
	require.ErrorContains(t, err, "HTTP_WRITE_TIMEOUT")
	t.Setenv("HTTP_WRITE_TIMEOUT", "20s")
	t.Setenv("CORS_ALLOWED_ORIGINS", "not-an-origin")
	_, err = config.Load()
	require.ErrorContains(t, err, "CORS origin")
}

func TestProfilingConfiguration(t *testing.T) {
	for k, v := range map[string]string{"POSTGRES_HOST": "localhost", "POSTGRES_PORT": "5432", "POSTGRES_USER": "test", "POSTGRES_DB": "test", "REDIS_ADDR": "localhost:6379", "JWT_SECRET": "test-secret-at-least-32-characters-long"} {
		t.Setenv(k, v)
	}
	cfg, err := config.Load()
	require.NoError(t, err)
	require.False(t, cfg.Pprof.Enabled)
	require.Equal(t, "127.0.0.1:6060", cfg.Pprof.Address)
	t.Setenv("PPROF_ENABLED", "true")
	for _, addr := range []string{":6060", "example.com:6060", "127.0.0.1:8000", "127.0.0.1:0", "127.0.0.1:70000"} {
		t.Run(addr, func(t *testing.T) { t.Setenv("PPROF_ADDR", addr); _, err := config.Load(); require.Error(t, err) })
	}
	t.Setenv("PPROF_ADDR", "127.0.0.1:6060")
	t.Setenv("PPROF_BLOCK_PROFILE_RATE", "1")
	t.Setenv("PPROF_MUTEX_PROFILE_FRACTION", "1")
	cfg, err = config.Load()
	require.NoError(t, err)
	require.True(t, cfg.Pprof.Enabled)
	require.Equal(t, 1, cfg.Pprof.BlockProfileRate)
	t.Setenv("PPROF_MUTEX_PROFILE_FRACTION", "-1")
	_, err = config.Load()
	require.Error(t, err)
}

func TestStorageConfiguration(t *testing.T) {
	for k, v := range map[string]string{"POSTGRES_HOST": "localhost", "POSTGRES_PORT": "5432", "POSTGRES_USER": "test", "POSTGRES_DB": "test", "REDIS_ADDR": "localhost:6379", "JWT_SECRET": "test-secret-at-least-32-characters-long", "STORAGE_ENABLED": "true", "S3_ACCESS_KEY": "test-access", "S3_SECRET_KEY": "test-secret-password"} {
		t.Setenv(k, v)
	}
	cfg, err := config.Load()
	require.NoError(t, err)
	require.True(t, cfg.Storage.Enabled)
	require.Equal(t, int64(10<<20), cfg.Files.MaxFileBytes)
	for _, tc := range []struct{ key, value string }{{"S3_ENDPOINT", "ftp://localhost:9000"}, {"S3_ENDPOINT", "http://user:pass@localhost:9000"}, {"S3_BUCKET", "Invalid_Bucket"}, {"FILES_MAX_BYTES", "0"}, {"FILES_QUOTA_BYTES", "1"}, {"FILES_MAX_CONCURRENT_UPLOADS", "0"}, {"FILES_CLEANUP_INTERVAL", "0s"}, {"FILES_STALE_AFTER", "1s"}, {"FILES_ALLOWED_MIMES", "image/*"}} {
		t.Run(tc.key+tc.value, func(t *testing.T) { t.Setenv(tc.key, tc.value); _, err := config.Load(); require.Error(t, err) })
	}
}

func TestProjectIsolationAndTransferConfiguration(t *testing.T) {
	for k, v := range map[string]string{"POSTGRES_HOST": "localhost", "POSTGRES_PORT": "5432", "POSTGRES_USER": "test", "POSTGRES_DB": "test", "REDIS_ADDR": "localhost:6379", "JWT_SECRET": "test-secret-at-least-32-characters-long", "APP_NAME": "store-api", "APP_ENV": "test", "REDIS_KEY_PREFIX": ""} {
		t.Setenv(k, v)
	}
	cfg, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, "store-api:test", cfg.Redis.KeyPrefix)
	require.Greater(t, cfg.Files.UploadTimeout, cfg.HTTP.ReadTimeout)
	require.Zero(t, cfg.Files.DeletedUserRetention)
	t.Setenv("HTTP_TRUSTED_PROXIES", "127.0.0.1,10.4.0.0/16")
	_, err = config.Load()
	require.NoError(t, err)
	t.Setenv("HTTP_TRUSTED_PROXIES", "0.0.0.0/0")
	_, err = config.Load()
	require.Error(t, err)
	t.Setenv("HTTP_TRUSTED_PROXIES", "")
	t.Setenv("FILES_DELETED_USER_RETENTION", "1s")
	_, err = config.Load()
	require.Error(t, err)
	t.Setenv("FILES_DELETED_USER_RETENTION", "168h")
	_, err = config.Load()
	require.NoError(t, err)
}

func TestSeedConfiguration(t *testing.T) {
	for k, v := range map[string]string{"POSTGRES_HOST": "localhost", "POSTGRES_PORT": "5432", "POSTGRES_USER": "test", "POSTGRES_DB": "test", "REDIS_ADDR": "localhost:6379", "JWT_SECRET": "test-secret-at-least-32-characters-long"} {
		t.Setenv(k, v)
	}
	cfg, err := config.Load()
	require.NoError(t, err)
	require.False(t, cfg.SeedUser.Enabled)
	t.Setenv("SEED_USER_ENABLED", "true")
	t.Setenv("SEED_USER_PASSWORD", "")
	_, err = config.Load()
	require.ErrorContains(t, err, "SEED_USER")
	t.Setenv("SEED_USER_PASSWORD", "test-seed-password-12345!")
	t.Setenv("SEED_USER_EMAIL", " ADMIN@GMAIL.COM ")
	cfg, err = config.Load()
	require.NoError(t, err)
	require.Equal(t, "admin@gmail.com", cfg.SeedUser.Email)
	t.Setenv("SEED_USER_PASSWORD", "short")
	_, err = config.Load()
	require.Error(t, err)
}

func TestSeedPasswordPreservesDotenvSpecialCharacters(t *testing.T) {
	for k, v := range map[string]string{"POSTGRES_HOST": "localhost", "POSTGRES_PORT": "5432", "POSTGRES_USER": "test", "POSTGRES_DB": "test", "REDIS_ADDR": "localhost:6379", "JWT_SECRET": "test-secret-at-least-32-characters-long", "SEED_USER_PASSWORD": ""} {
		t.Setenv(k, v)
	}
	t.Chdir(t.TempDir())
	password := "test-quote-$value#-12345"
	require.NoError(t, os.WriteFile(".env", []byte("SEED_USER_ENABLED=true\nSEED_USER_PASSWORD='"+password+"'\n"), 0600))
	cfg, err := config.Load()
	require.NoError(t, err)
	require.True(t, cfg.SeedUser.Enabled)
	require.Equal(t, password, cfg.SeedUser.Password)
}

func TestNotificationConfiguration(t *testing.T) {
	for k, v := range map[string]string{"POSTGRES_HOST": "localhost", "POSTGRES_PORT": "5432", "POSTGRES_USER": "test", "POSTGRES_DB": "test", "REDIS_ADDR": "localhost:6379", "JWT_SECRET": "test-secret-at-least-32-characters-long"} {
		t.Setenv(k, v)
	}
	cfg, err := config.Load()
	require.NoError(t, err)
	require.True(t, cfg.Notification.Enabled)
	require.False(t, cfg.Notification.AdminEnabled)
	require.Zero(t, cfg.Notification.RetentionDays)
	for key, value := range map[string]string{"NOTIFICATION_MAX_BULK_SIZE": "0", "NOTIFICATION_MAX_PAGE_SIZE": "0", "NOTIFICATION_RETENTION_DAYS": "-1", "NOTIFICATION_REDIS_CHANNEL": "bad channel", "SSE_HEARTBEAT_INTERVAL": "0s", "SSE_SYNC_INTERVAL": "0s", "SSE_CONNECTION_BUFFER_SIZE": "0", "SSE_MAX_CONNECTIONS_PER_USER": "0", "SSE_MAX_CONNECTIONS_PER_REPLICA": "1", "SSE_WRITE_TIMEOUT": "0s", "NOTIFICATION_PUBLISH_TIMEOUT": "0s"} {
		t.Run(key, func(t *testing.T) { t.Setenv(key, value); _, err := config.Load(); require.Error(t, err) })
	}
}
