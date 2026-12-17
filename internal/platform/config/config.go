// Package config provides typed, validated application configuration
// loaded from environment variables (and optional .env file) via Viper.
package config

import (
	"fmt"
	"mime"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

// Environment represents the runtime environment of the application.
type Environment string

// Environment values.
const (
	EnvDevelopment Environment = "development"
	EnvProduction  Environment = "production"
	EnvTest        Environment = "test"
)

// Config is the root typed configuration for the application.
type Config struct {
	Notification NotificationConfig
	SeedUser     SeedUserConfig
	Storage      StorageConfig
	Files        FilesConfig
	Pprof        PprofConfig
	JWT          JWTConfig
	Auth         AuthConfig
	App          AppConfig
	HTTP         HTTPConfig
	Postgres     PostgresConfig
	Redis        RedisConfig
	RateLimit    RateLimitConfig
	CORS         CORSConfig
	Log          LogConfig
}

// SeedUserConfig controls optional, insert-only account creation at startup.
// Password is supplied by the environment and is never a source-code default.
type SeedUserConfig struct {
	Enabled  bool
	Name     string `validate:"required,min=1,max=100"`
	Email    string `validate:"required,email,max=254"`
	Password string `json:"-" validate:"required,min=12,max=128"`
}

// NotificationConfig bounds in-app persistence and ephemeral real-time delivery.
type NotificationConfig struct {
	Enabled               bool
	AdminEnabled          bool
	MaxBulkSize           int
	DefaultPageSize       int
	MaxPageSize           int
	RetentionDays         int
	RedisChannel          string
	HeartbeatInterval     time.Duration
	SyncInterval          time.Duration
	ReconnectInterval     time.Duration
	BufferSize            int
	MaxConnectionsPerUser int
	MaxConnections        int
	WriteTimeout          time.Duration
	PublishTimeout        time.Duration
}

// AppConfig holds general application settings.
type AppConfig struct {
	Name        string
	Version     string
	Environment Environment
	APIVersion  string
}

// HTTPConfig holds HTTP server settings.
type HTTPConfig struct {
	Port              string
	ReadTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	TrustedProxies    []string
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	RequestTimeout    time.Duration
	MaxBodyBytes      int64
	ShutdownTimeout   time.Duration
}

// StorageConfig configures an optional private S3-compatible object store.
type StorageConfig struct {
	Enabled        bool
	Endpoint       string
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
	RequestTimeout time.Duration
}

// FilesConfig bounds uploads, quota and reconciliation work.
type FilesConfig struct {
	MaxFileBytes         int64
	QuotaBytes           int64
	AllowedMIMEs         []string
	MaxConcurrentUploads int
	CleanupInterval      time.Duration
	StaleAfter           time.Duration
	UploadTimeout        time.Duration
	DownloadTimeout      time.Duration
	DeletedUserRetention time.Duration
}

// PprofConfig controls the optional dedicated runtime diagnostics listener.
type PprofConfig struct {
	Enabled              bool
	Address              string
	BlockProfileRate     int
	MutexProfileFraction int
}

// PostgresConfig holds PostgreSQL connection settings.
type PostgresConfig struct {
	Host            string
	Port            string
	User            string
	Password        string
	DBName          string
	SSLMode         string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

// DSN builds a PostgreSQL connection string from the configured values.
func (p PostgresConfig) DSN() string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(p.User, p.Password), Host: net.JoinHostPort(p.Host, p.Port), Path: "/" + p.DBName}
	q := u.Query()
	q.Set("sslmode", p.SSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

// RedisConfig holds Redis connection settings.
type RedisConfig struct {
	KeyPrefix string
	Addr      string
	Password  string
	DB        int
}

// JWTConfig holds JWT authentication settings.
type JWTConfig struct {
	Secret          string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	Issuer          string
	Audience        string
}

// AuthConfig holds authentication protection settings: per-endpoint rate
// limits, failed-login lockout, and profile caching.
type AuthConfig struct {
	LoginRateLimit      int
	RegisterRateLimit   int
	RateLimitWindow     time.Duration
	MaxFailedAttempts   int
	FailureWindow       time.Duration
	LockoutBaseDuration time.Duration
	LockoutMaxDuration  time.Duration
	ProfileCacheTTL     time.Duration
}

// RateLimitConfig holds Redis-based rate limiting settings.
type RateLimitConfig struct {
	RequestsPerWindow int
	Window            time.Duration
}

// CORSConfig holds CORS settings.
type CORSConfig struct {
	AllowedOrigins []string
	AllowedMethods []string
	AllowedHeaders []string
	ExposedHeaders []string
}

// LogConfig holds structured logging settings.
type LogConfig struct {
	Level string
}

// Load reads configuration from environment variables (and .env if present)
// into a typed Config struct, applying defaults and failing fast if any
// required value is missing or invalid.
func Load() (*Config, error) {
	v := viper.New()

	v.SetConfigName(".env")
	v.SetConfigType("env")
	v.AddConfigPath(".")
	v.AutomaticEnv()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	setDefaults(v)

	// .env is optional: environment variables alone must be sufficient
	// (e.g. in containers/CI where no .env file is present).
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("config: failed to read config file: %w", err)
		}
	}

	cfg := &Config{
		Notification: NotificationConfig{Enabled: v.GetBool("NOTIFICATION_ENABLED"), AdminEnabled: v.GetBool("NOTIFICATION_ADMIN_ENABLED"), MaxBulkSize: v.GetInt("NOTIFICATION_MAX_BULK_SIZE"), DefaultPageSize: v.GetInt("NOTIFICATION_DEFAULT_PAGE_SIZE"), MaxPageSize: v.GetInt("NOTIFICATION_MAX_PAGE_SIZE"), RetentionDays: v.GetInt("NOTIFICATION_RETENTION_DAYS"), RedisChannel: v.GetString("NOTIFICATION_REDIS_CHANNEL"), HeartbeatInterval: v.GetDuration("SSE_HEARTBEAT_INTERVAL"), SyncInterval: v.GetDuration("SSE_SYNC_INTERVAL"), ReconnectInterval: v.GetDuration("SSE_RECONNECT_INTERVAL"), BufferSize: v.GetInt("SSE_CONNECTION_BUFFER_SIZE"), MaxConnectionsPerUser: v.GetInt("SSE_MAX_CONNECTIONS_PER_USER"), MaxConnections: v.GetInt("SSE_MAX_CONNECTIONS_PER_REPLICA"), WriteTimeout: v.GetDuration("SSE_WRITE_TIMEOUT"), PublishTimeout: v.GetDuration("NOTIFICATION_PUBLISH_TIMEOUT")},
		SeedUser:     SeedUserConfig{Enabled: v.GetBool("SEED_USER_ENABLED"), Name: strings.TrimSpace(v.GetString("SEED_USER_NAME")), Email: strings.ToLower(strings.TrimSpace(v.GetString("SEED_USER_EMAIL"))), Password: v.GetString("SEED_USER_PASSWORD")},
		Storage:      StorageConfig{Enabled: v.GetBool("STORAGE_ENABLED"), Endpoint: v.GetString("S3_ENDPOINT"), Region: v.GetString("S3_REGION"), Bucket: v.GetString("S3_BUCKET"), AccessKey: v.GetString("S3_ACCESS_KEY"), SecretKey: v.GetString("S3_SECRET_KEY"), RequestTimeout: v.GetDuration("S3_REQUEST_TIMEOUT")},
		Files:        FilesConfig{MaxFileBytes: v.GetInt64("FILES_MAX_BYTES"), QuotaBytes: v.GetInt64("FILES_QUOTA_BYTES"), AllowedMIMEs: splitCSV(v.GetString("FILES_ALLOWED_MIMES")), MaxConcurrentUploads: v.GetInt("FILES_MAX_CONCURRENT_UPLOADS"), CleanupInterval: v.GetDuration("FILES_CLEANUP_INTERVAL"), StaleAfter: v.GetDuration("FILES_STALE_AFTER"), UploadTimeout: v.GetDuration("FILES_UPLOAD_TIMEOUT"), DownloadTimeout: v.GetDuration("FILES_DOWNLOAD_TIMEOUT"), DeletedUserRetention: v.GetDuration("FILES_DELETED_USER_RETENTION")},
		Pprof: PprofConfig{
			Enabled: v.GetBool("PPROF_ENABLED"), Address: v.GetString("PPROF_ADDR"),
			BlockProfileRate: v.GetInt("PPROF_BLOCK_PROFILE_RATE"), MutexProfileFraction: v.GetInt("PPROF_MUTEX_PROFILE_FRACTION"),
		},
		App: AppConfig{
			Name:        v.GetString("APP_NAME"),
			Version:     v.GetString("APP_VERSION"),
			Environment: Environment(v.GetString("APP_ENV")),
			APIVersion:  v.GetString("APP_API_VERSION"),
		},
		HTTP: HTTPConfig{
			Port:              v.GetString("HTTP_PORT"),
			ReadTimeout:       v.GetDuration("HTTP_READ_TIMEOUT"),
			ReadHeaderTimeout: v.GetDuration("HTTP_READ_HEADER_TIMEOUT"), TrustedProxies: splitCSV(v.GetString("HTTP_TRUSTED_PROXIES")),
			WriteTimeout:    v.GetDuration("HTTP_WRITE_TIMEOUT"),
			IdleTimeout:     v.GetDuration("HTTP_IDLE_TIMEOUT"),
			RequestTimeout:  v.GetDuration("HTTP_REQUEST_TIMEOUT"),
			MaxBodyBytes:    v.GetInt64("HTTP_MAX_BODY_BYTES"),
			ShutdownTimeout: v.GetDuration("HTTP_SHUTDOWN_TIMEOUT"),
		},
		Postgres: PostgresConfig{
			Host:            v.GetString("POSTGRES_HOST"),
			Port:            v.GetString("POSTGRES_PORT"),
			User:            v.GetString("POSTGRES_USER"),
			Password:        v.GetString("POSTGRES_PASSWORD"),
			DBName:          v.GetString("POSTGRES_DB"),
			SSLMode:         v.GetString("POSTGRES_SSL_MODE"),
			MaxConns:        v.GetInt32("POSTGRES_MAX_CONNS"),
			MinConns:        v.GetInt32("POSTGRES_MIN_CONNS"),
			MaxConnLifetime: v.GetDuration("POSTGRES_MAX_CONN_LIFETIME"),
			MaxConnIdleTime: v.GetDuration("POSTGRES_MAX_CONN_IDLE_TIME"),
		},
		Redis: RedisConfig{
			Addr:      v.GetString("REDIS_ADDR"),
			KeyPrefix: v.GetString("REDIS_KEY_PREFIX"),
			Password:  v.GetString("REDIS_PASSWORD"),
			DB:        v.GetInt("REDIS_DB"),
		},
		JWT: JWTConfig{
			Secret:          v.GetString("JWT_SECRET"),
			AccessTokenTTL:  v.GetDuration("JWT_ACCESS_TOKEN_TTL"),
			RefreshTokenTTL: v.GetDuration("JWT_REFRESH_TOKEN_TTL"),
			Issuer:          v.GetString("JWT_ISSUER"),
			Audience:        v.GetString("JWT_AUDIENCE"),
		},
		Auth: AuthConfig{
			LoginRateLimit:      v.GetInt("AUTH_LOGIN_RATE_LIMIT"),
			RegisterRateLimit:   v.GetInt("AUTH_REGISTER_RATE_LIMIT"),
			RateLimitWindow:     v.GetDuration("AUTH_RATE_LIMIT_WINDOW"),
			MaxFailedAttempts:   v.GetInt("AUTH_MAX_FAILED_ATTEMPTS"),
			FailureWindow:       v.GetDuration("AUTH_FAILURE_WINDOW"),
			LockoutBaseDuration: v.GetDuration("AUTH_LOCKOUT_BASE_DURATION"),
			LockoutMaxDuration:  v.GetDuration("AUTH_LOCKOUT_MAX_DURATION"),
			ProfileCacheTTL:     v.GetDuration("AUTH_PROFILE_CACHE_TTL"),
		},
		RateLimit: RateLimitConfig{
			RequestsPerWindow: v.GetInt("RATE_LIMIT_REQUESTS_PER_WINDOW"),
			Window:            v.GetDuration("RATE_LIMIT_WINDOW"),
		},
		CORS: CORSConfig{
			AllowedOrigins: splitCSV(v.GetString("CORS_ALLOWED_ORIGINS")),
			AllowedMethods: splitCSV(v.GetString("CORS_ALLOWED_METHODS")),
			AllowedHeaders: splitCSV(v.GetString("CORS_ALLOWED_HEADERS")),
			ExposedHeaders: splitCSV(v.GetString("CORS_EXPOSED_HEADERS")),
		},
		Log: LogConfig{
			Level: v.GetString("LOG_LEVEL"),
		},
	}

	if cfg.Redis.KeyPrefix == "" {
		cfg.Redis.KeyPrefix = cfg.App.Name + ":" + string(cfg.App.Environment)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config: validation failed: %w", err)
	}

	return cfg, nil
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("NOTIFICATION_ENABLED", true)
	v.SetDefault("NOTIFICATION_ADMIN_ENABLED", false)
	v.SetDefault("NOTIFICATION_MAX_BULK_SIZE", 1000)
	v.SetDefault("NOTIFICATION_DEFAULT_PAGE_SIZE", 20)
	v.SetDefault("NOTIFICATION_MAX_PAGE_SIZE", 100)
	v.SetDefault("NOTIFICATION_RETENTION_DAYS", 0)
	v.SetDefault("NOTIFICATION_REDIS_CHANNEL", "notifications:events")
	v.SetDefault("NOTIFICATION_PUBLISH_TIMEOUT", 2*time.Second)
	v.SetDefault("SSE_HEARTBEAT_INTERVAL", 15*time.Second)
	v.SetDefault("SSE_SYNC_INTERVAL", 30*time.Second)
	v.SetDefault("SSE_RECONNECT_INTERVAL", 3*time.Second)
	v.SetDefault("SSE_CONNECTION_BUFFER_SIZE", 64)
	v.SetDefault("SSE_MAX_CONNECTIONS_PER_USER", 10)
	v.SetDefault("SSE_MAX_CONNECTIONS_PER_REPLICA", 2000)
	v.SetDefault("SSE_WRITE_TIMEOUT", 10*time.Second)
	v.SetDefault("SEED_USER_ENABLED", false)
	v.SetDefault("SEED_USER_NAME", "admin")
	v.SetDefault("SEED_USER_EMAIL", "admin@gmail.com")
	v.SetDefault("SEED_USER_PASSWORD", "")
	v.SetDefault("STORAGE_ENABLED", false)
	v.SetDefault("S3_ENDPOINT", "http://localhost:9000")
	v.SetDefault("S3_REGION", "us-east-1")
	v.SetDefault("S3_BUCKET", "app-files")
	v.SetDefault("S3_REQUEST_TIMEOUT", 10*time.Second)
	v.SetDefault("FILES_MAX_BYTES", 10<<20)
	v.SetDefault("FILES_QUOTA_BYTES", 100<<20)
	v.SetDefault("FILES_ALLOWED_MIMES", "image/jpeg,image/png,image/gif,image/webp,application/pdf,text/plain,application/zip")
	v.SetDefault("FILES_MAX_CONCURRENT_UPLOADS", 4)
	v.SetDefault("FILES_CLEANUP_INTERVAL", time.Minute)
	v.SetDefault("FILES_STALE_AFTER", 15*time.Minute)
	v.SetDefault("FILES_UPLOAD_TIMEOUT", 2*time.Minute)
	v.SetDefault("FILES_DOWNLOAD_TIMEOUT", 5*time.Minute)
	// Zero keeps files after account deletion until a product opts into purging.
	v.SetDefault("FILES_DELETED_USER_RETENTION", time.Duration(0))
	v.SetDefault("HTTP_READ_HEADER_TIMEOUT", 5*time.Second)
	v.SetDefault("HTTP_TRUSTED_PROXIES", "")
	v.SetDefault("REDIS_KEY_PREFIX", "")
	v.SetDefault("CORS_EXPOSED_HEADERS", "Retry-After,X-Request-Id,X-Correlation-Id,Content-Disposition,WWW-Authenticate")
	v.SetDefault("PPROF_ENABLED", false)
	v.SetDefault("PPROF_ADDR", "127.0.0.1:6060")
	v.SetDefault("PPROF_BLOCK_PROFILE_RATE", 0)
	v.SetDefault("PPROF_MUTEX_PROFILE_FRACTION", 0)
	v.SetDefault("APP_NAME", "go-api")
	v.SetDefault("APP_VERSION", "1.0.0")
	v.SetDefault("APP_ENV", string(EnvDevelopment))
	v.SetDefault("APP_API_VERSION", "v1")

	v.SetDefault("HTTP_PORT", "8000")
	v.SetDefault("HTTP_READ_TIMEOUT", 10*time.Second)
	v.SetDefault("HTTP_WRITE_TIMEOUT", 20*time.Second)
	v.SetDefault("HTTP_IDLE_TIMEOUT", 60*time.Second)
	v.SetDefault("HTTP_REQUEST_TIMEOUT", 15*time.Second)
	v.SetDefault("HTTP_MAX_BODY_BYTES", 1<<20) // 1 MiB
	v.SetDefault("HTTP_SHUTDOWN_TIMEOUT", 15*time.Second)

	v.SetDefault("POSTGRES_SSL_MODE", "disable")
	v.SetDefault("POSTGRES_MAX_CONNS", 10)
	v.SetDefault("POSTGRES_MIN_CONNS", 2)
	v.SetDefault("POSTGRES_MAX_CONN_LIFETIME", time.Hour)
	v.SetDefault("POSTGRES_MAX_CONN_IDLE_TIME", 30*time.Minute)

	v.SetDefault("REDIS_DB", 0)

	v.SetDefault("JWT_ACCESS_TOKEN_TTL", 10*time.Minute)
	v.SetDefault("JWT_REFRESH_TOKEN_TTL", 30*24*time.Hour)
	v.SetDefault("JWT_ISSUER", "go-api")
	v.SetDefault("JWT_AUDIENCE", "go-api")

	v.SetDefault("AUTH_LOGIN_RATE_LIMIT", 10)
	v.SetDefault("AUTH_REGISTER_RATE_LIMIT", 5)
	v.SetDefault("AUTH_RATE_LIMIT_WINDOW", time.Minute)
	v.SetDefault("AUTH_MAX_FAILED_ATTEMPTS", 5)
	v.SetDefault("AUTH_FAILURE_WINDOW", 15*time.Minute)
	v.SetDefault("AUTH_LOCKOUT_BASE_DURATION", 5*time.Minute)
	v.SetDefault("AUTH_LOCKOUT_MAX_DURATION", time.Hour)
	v.SetDefault("AUTH_PROFILE_CACHE_TTL", 5*time.Minute)

	v.SetDefault("RATE_LIMIT_REQUESTS_PER_WINDOW", 100)
	v.SetDefault("RATE_LIMIT_WINDOW", time.Minute)

	v.SetDefault("CORS_ALLOWED_ORIGINS", "*")
	v.SetDefault("CORS_ALLOWED_METHODS", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
	v.SetDefault("CORS_ALLOWED_HEADERS", "Origin,Content-Type,Authorization,Idempotency-Key")

	v.SetDefault("LOG_LEVEL", "info")
}

// validate enforces that required configuration values are present so the
// application fails fast at startup instead of failing later at runtime.
func (c *Config) validate() error {
	var missing []string
	n := c.Notification
	if n.Enabled && (n.MaxBulkSize < 1 || n.MaxBulkSize > 10000 || n.DefaultPageSize < 1 || n.MaxPageSize < n.DefaultPageSize || n.MaxPageSize > 1000 || n.RetentionDays < 0 || n.RetentionDays > 36500 || n.RedisChannel == "" || len(n.RedisChannel) > 128 || strings.ContainsAny(n.RedisChannel, " \r\n\x00*?") || n.HeartbeatInterval < time.Second || n.SyncInterval < time.Second || n.ReconnectInterval < time.Second || n.BufferSize < 1 || n.BufferSize > 1024 || n.MaxConnectionsPerUser < 1 || n.MaxConnections < n.MaxConnectionsPerUser || n.MaxConnections > 100000 || n.WriteTimeout < time.Millisecond || n.PublishTimeout < time.Millisecond) {
		return fmt.Errorf("invalid notification/SSE configuration")
	}

	if c.SeedUser.Enabled {
		if err := validator.Struct(c.SeedUser); err != nil {
			return fmt.Errorf("invalid SEED_USER configuration: %w", err)
		}
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9:_-]{0,127}$`).MatchString(c.Redis.KeyPrefix) {
		return fmt.Errorf("invalid REDIS_KEY_PREFIX or APP_NAME")
	}
	for _, proxy := range c.HTTP.TrustedProxies {
		if net.ParseIP(proxy) != nil {
			continue
		}
		_, network, err := net.ParseCIDR(proxy)
		if err != nil {
			return fmt.Errorf("HTTP_TRUSTED_PROXIES must contain explicit IPs or CIDRs")
		}
		ones, _ := network.Mask.Size()
		if ones == 0 {
			return fmt.Errorf("blanket trusted proxies are not allowed")
		}
	}

	if c.HTTP.ReadHeaderTimeout <= 0 {
		return fmt.Errorf("HTTP_READ_HEADER_TIMEOUT must be positive")
	}
	if c.Files.UploadTimeout <= 0 || c.Files.DownloadTimeout <= 0 || c.Files.DeletedUserRetention < 0 {
		return fmt.Errorf("invalid file transfer timeouts or retention")
	}
	if c.Files.DeletedUserRetention > 0 && c.Files.DeletedUserRetention < c.Files.StaleAfter {
		return fmt.Errorf("FILES_DELETED_USER_RETENTION must be zero (retain) or at least FILES_STALE_AFTER")
	}

	if c.Storage.Enabled {
		endpoint, err := url.Parse(c.Storage.Endpoint)
		if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || (endpoint.Path != "" && endpoint.Path != "/") {
			return fmt.Errorf("invalid S3_ENDPOINT")
		}
		if c.Storage.AccessKey == "" || c.Storage.SecretKey == "" || c.Storage.Region == "" || len(c.Storage.Bucket) < 3 || strings.ContainsAny(c.Storage.Bucket, " /\\") {
			return fmt.Errorf("S3 credentials, bucket and region are required")
		}
		if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`).MatchString(c.Storage.Bucket) || strings.Contains(c.Storage.Bucket, "..") || net.ParseIP(c.Storage.Bucket) != nil {
			return fmt.Errorf("invalid S3_BUCKET name")
		}
		for _, allowed := range c.Files.AllowedMIMEs {
			media, params, err := mime.ParseMediaType(allowed)
			if err != nil || len(params) > 0 || strings.Contains(media, "*") {
				return fmt.Errorf("FILES_ALLOWED_MIMES must contain exact MIME types")
			}
		}
		if c.Storage.RequestTimeout <= 0 {
			return fmt.Errorf("S3_REQUEST_TIMEOUT must be positive")
		}
		if c.Files.MaxFileBytes <= 0 || c.Files.MaxFileBytes > 100<<20 || c.Files.QuotaBytes < c.Files.MaxFileBytes {
			return fmt.Errorf("FILES_MAX_BYTES must be 1..100MiB and not exceed quota")
		}
		if c.Files.MaxConcurrentUploads < 1 || c.Files.MaxConcurrentUploads > 64 || len(c.Files.AllowedMIMEs) == 0 || c.Files.CleanupInterval < time.Second || c.Files.StaleAfter <= 2*(max(c.HTTP.RequestTimeout, c.Files.UploadTimeout)+c.Storage.RequestTimeout) {
			return fmt.Errorf("invalid file limits or cleanup timings")
		}
	}

	if c.Pprof.BlockProfileRate < 0 || c.Pprof.MutexProfileFraction < 0 {
		return fmt.Errorf("pprof sampling values must be non-negative")
	}
	if c.Pprof.Enabled {
		host, port, err := net.SplitHostPort(c.Pprof.Address)
		if err != nil || host == "" {
			return fmt.Errorf("PPROF_ADDR must include an explicit host and port")
		}
		if host != "localhost" && net.ParseIP(host) == nil {
			return fmt.Errorf("PPROF_ADDR host must be an IP address or localhost")
		}
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("invalid PPROF_ADDR port")
		}
		apiPort, _ := strconv.Atoi(c.HTTP.Port)
		if n == apiPort {
			return fmt.Errorf("PPROF_ADDR port must differ from HTTP_PORT")
		}
	}

	switch c.App.Environment {
	case EnvDevelopment, EnvProduction, EnvTest:
	default:
		return fmt.Errorf("invalid APP_ENV %q: must be one of development, production, test", c.App.Environment)
	}

	if c.HTTP.Port == "" {
		missing = append(missing, "HTTP_PORT")
	}
	if c.Postgres.Host == "" {
		missing = append(missing, "POSTGRES_HOST")
	}
	if c.Postgres.Port == "" {
		missing = append(missing, "POSTGRES_PORT")
	}
	if c.Postgres.User == "" {
		missing = append(missing, "POSTGRES_USER")
	}
	if c.Postgres.DBName == "" {
		missing = append(missing, "POSTGRES_DB")
	}
	if c.Redis.Addr == "" {
		missing = append(missing, "REDIS_ADDR")
	}
	if c.RateLimit.RequestsPerWindow <= 0 {
		missing = append(missing, "RATE_LIMIT_REQUESTS_PER_WINDOW")
	}
	if c.RateLimit.Window <= 0 {
		missing = append(missing, "RATE_LIMIT_WINDOW")
	}
	if len(c.CORS.AllowedOrigins) == 0 {
		missing = append(missing, "CORS_ALLOWED_ORIGINS")
	}
	if c.Log.Level == "" {
		missing = append(missing, "LOG_LEVEL")
	}

	if port, err := strconv.Atoi(c.HTTP.Port); err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid HTTP_PORT")
	}
	if c.HTTP.RequestTimeout <= 0 || c.HTTP.ReadTimeout <= 0 || c.HTTP.IdleTimeout <= 0 || c.HTTP.ShutdownTimeout <= 0 || c.HTTP.MaxBodyBytes <= 0 {
		return fmt.Errorf("HTTP timeouts and body limit must be positive")
	}
	if c.HTTP.WriteTimeout <= c.HTTP.RequestTimeout {
		return fmt.Errorf("HTTP_WRITE_TIMEOUT must exceed HTTP_REQUEST_TIMEOUT")
	}
	if c.Postgres.MaxConns <= 0 || c.Postgres.MinConns < 0 || c.Postgres.MinConns > c.Postgres.MaxConns {
		return fmt.Errorf("invalid postgres connection pool bounds")
	}
	if c.Redis.DB < 0 {
		return fmt.Errorf("REDIS_DB must be non-negative")
	}
	if c.RateLimit.Window < time.Millisecond {
		return fmt.Errorf("RATE_LIMIT_WINDOW must be at least 1ms")
	}
	if c.App.APIVersion == "" || strings.ContainsAny(c.App.APIVersion, "/:* ") {
		return fmt.Errorf("invalid APP_API_VERSION")
	}
	for _, origin := range c.CORS.AllowedOrigins {
		if origin == "*" {
			if len(c.CORS.AllowedOrigins) != 1 {
				return fmt.Errorf("wildcard CORS origin must be used alone")
			}
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("invalid CORS origin")
		}
	}
	if len(c.JWT.Secret) < 32 {
		return fmt.Errorf("JWT_SECRET must be at least 32 characters")
	}
	if c.IsProduction() && c.JWT.Secret == "development-only-change-this-secret-32-chars" {
		return fmt.Errorf("replace development JWT_SECRET in production")
	}
	if c.JWT.Issuer == "" || c.JWT.Audience == "" || c.JWT.AccessTokenTTL <= 0 || c.JWT.RefreshTokenTTL <= 0 {
		return fmt.Errorf("invalid JWT configuration")
	}
	if c.Auth.LoginRateLimit <= 0 || c.Auth.RegisterRateLimit <= 0 || c.Auth.RateLimitWindow < time.Millisecond || c.Auth.MaxFailedAttempts <= 0 || c.Auth.FailureWindow <= 0 || c.Auth.LockoutBaseDuration <= 0 || c.Auth.LockoutMaxDuration < c.Auth.LockoutBaseDuration || c.Auth.ProfileCacheTTL <= 0 {
		return fmt.Errorf("invalid AUTH configuration")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}

	return nil
}

// IsProduction reports whether the application is running in production.
func (c *Config) IsProduction() bool {
	return c.App.Environment == EnvProduction
}

// splitCSV splits a comma-separated string into a trimmed slice of
// non-empty values. It exists because environment-variable-sourced string
// values are not automatically split into slices by Viper.
func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}
