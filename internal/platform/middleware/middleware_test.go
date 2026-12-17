package middleware_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
)

func TestTimeoutCancellationAndPanicRecovery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.Recovery(slog.New(slog.NewTextHandler(io.Discard, nil))), middleware.Timeout(time.Millisecond))
	r.GET("/deadline", func(c *gin.Context) { <-c.Request.Context().Done(); c.Status(504) })
	r.GET("/panic", func(c *gin.Context) { panic("test panic") })
	for _, tc := range []struct {
		path   string
		status int
	}{{"/deadline", 504}, {"/panic", 500}} {
		t.Run(tc.path, func(t *testing.T) {
			out := httptest.NewRecorder()
			r.ServeHTTP(out, httptest.NewRequest("GET", tc.path, nil))
			require.Equal(t, tc.status, out.Code)
		})
	}
}
func TestExplicitCrossOriginTrust(t *testing.T) {
	r := gin.New()
	r.Use(middleware.CrossOriginProtection([]string{"http://localhost:3000"}))
	r.POST("/", func(c *gin.Context) { c.Status(200) })
	for _, tc := range []struct {
		origin string
		status int
	}{{"http://localhost:3000", 200}, {"https://untrusted.invalid", 403}} {
		t.Run(tc.origin, func(t *testing.T) {
			req := httptest.NewRequest("POST", "http://api.local/", nil)
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			out := httptest.NewRecorder()
			r.ServeHTTP(out, req)
			require.Equal(t, tc.status, out.Code)
		})
	}
}
func TestRedisRateLimitAtomicExpiry(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set TEST_REDIS_ADDR to run Redis integration tests")
	}
	c, err := cache.NewCache(context.Background(), config.RedisConfig{Addr: addr})
	require.NoError(t, err)
	defer c.Close()
	id := uuid.New()
	ip := "2001:db8:" + strconv.FormatUint(uint64(id[0])<<8|uint64(id[1]), 16) + ":" + strconv.FormatUint(uint64(id[2])<<8|uint64(id[3]), 16) + "::1"
	key := "rate_limit:" + ip
	t.Cleanup(func() { _ = c.Del(context.Background(), key) })
	r := gin.New()
	require.NoError(t, r.SetTrustedProxies(nil))
	r.Use(middleware.RateLimiter(c, config.RateLimitConfig{RequestsPerWindow: 1, Window: 100 * time.Millisecond}))
	r.GET("/sample", func(c *gin.Context) { c.Status(200) })
	r.GET("/live", func(c *gin.Context) { c.Status(200) })
	request := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.RemoteAddr = "[" + ip + "]:1234"
		req.Header.Set("X-Forwarded-For", "1.2.3.4")
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		return out
	}
	require.Equal(t, 200, request("/sample").Code)
	out := request("/sample")
	require.Equal(t, http.StatusTooManyRequests, out.Code)
	seconds, err := strconv.Atoi(out.Header().Get("Retry-After"))
	require.NoError(t, err)
	require.GreaterOrEqual(t, seconds, 1)
	ttl, err := c.Client().PTTL(context.Background(), key).Result()
	require.NoError(t, err)
	require.Greater(t, ttl, time.Duration(0))
	require.Equal(t, 200, request("/live").Code)
	require.Eventually(t, func() bool { return request("/sample").Code == 200 }, time.Second, 20*time.Millisecond)
}

func TestExposedHeadersAndSensitiveResponses(t *testing.T) {
	r := gin.New()
	r.Use(middleware.SecureHeaders(), middleware.CORS(config.CORSConfig{AllowedOrigins: []string{"http://localhost:3000"}, ExposedHeaders: []string{"Retry-After", "X-Request-Id", "Content-Disposition"}}))
	r.GET("/limited", func(c *gin.Context) { c.Header("Retry-After", "5"); c.Status(429) })
	req := httptest.NewRequest("GET", "/limited", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	out := httptest.NewRecorder()
	r.ServeHTTP(out, req)
	require.Equal(t, 429, out.Code)
	require.Equal(t, "http://localhost:3000", out.Header().Get("Access-Control-Allow-Origin"))
	require.Contains(t, out.Header().Get("Access-Control-Expose-Headers"), "Retry-After")
	require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
}
