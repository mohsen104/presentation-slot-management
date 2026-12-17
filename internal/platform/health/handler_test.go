package health_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/health"
)

type pinger struct{ err error }

func (p pinger) HealthCheck(context.Context) error { return p.err }
func TestObjectStorageAffectsReadiness(t *testing.T) {
	for _, failed := range []bool{false, true} {
		handler := health.NewHandler(pinger{}, pinger{}, "test")
		storage := pinger{}
		if failed {
			storage.err = errors.New("internal secret")
		}
		handler.AddDependency("object_storage", storage)
		router := gin.New()
		health.RegisterRoutes(router, handler)
		for _, path := range []string{"/health", "/ready", "/live"} {
			out := httptest.NewRecorder()
			router.ServeHTTP(out, httptest.NewRequest("GET", path, nil))
			want := 200
			if failed && path != "/live" {
				want = 503
			}
			require.Equal(t, want, out.Code)
			var envelope struct {
				Success bool `json:"success"`
			}
			require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope))
			require.Equal(t, want == 200, envelope.Success)
			require.NotContains(t, out.Body.String(), "internal secret")
		}
	}
}
