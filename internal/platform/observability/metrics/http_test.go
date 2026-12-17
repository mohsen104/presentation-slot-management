package metrics_test

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
	"github.com/yourorg/presentation-slot-management/internal/platform/observability/metrics"
)

func TestHTTPMetricsCountAbortsAndRecoveredPanics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	router := gin.New()
	router.Use(m.HTTPMiddleware(), middleware.Recovery(slog.New(slog.NewTextHandler(io.Discard, nil))))
	router.GET("/limited", func(c *gin.Context) { c.AbortWithStatus(429) }, func(c *gin.Context) { t.Error("aborted handler ran") })
	router.GET("/panic", func(c *gin.Context) { panic("test") })
	router.GET("/things/:id", func(c *gin.Context) { c.Status(200) })
	router.GET("/metrics", func(c *gin.Context) { c.Status(200) })
	for _, tc := range []struct {
		path, route, status string
		code                int
	}{{"/limited", "/limited", "429", 429}, {"/panic", "/panic", "500", 500}, {"/things/one", "/things/:id", "200", 200}, {"/things/two", "/things/:id", "200", 200}} {
		out := httptest.NewRecorder()
		router.ServeHTTP(out, httptest.NewRequest("GET", tc.path, nil))
		require.Equal(t, tc.code, out.Code)
	}
	require.Equal(t, float64(1), testutil.ToFloat64(m.HTTPRequestsTotal.WithLabelValues("GET", "/limited", "429")))
	require.Equal(t, float64(1), testutil.ToFloat64(m.HTTPRequestsTotal.WithLabelValues("GET", "/panic", "500")))
	require.Equal(t, float64(2), testutil.ToFloat64(m.HTTPRequestsTotal.WithLabelValues("GET", "/things/:id", "200")))
	require.Equal(t, float64(0), testutil.ToFloat64(m.HTTPRequestsInFlight))
	out := httptest.NewRecorder()
	router.ServeHTTP(out, httptest.NewRequest("GET", "/metrics", nil))
	require.Equal(t, 3, testutil.CollectAndCount(m.HTTPRequestsTotal))
}
