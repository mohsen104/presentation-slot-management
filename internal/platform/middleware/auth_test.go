package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
)

func TestAuthenticateSetsUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	jwt := security.NewJWTManager("test-secret-at-least-32-characters!", "my-golang", time.Minute)
	userID := uuid.MustParse("018f0000-0000-7000-8000-000000000010")
	token, err := jwt.IssueAccessToken(userID)
	require.NoError(t, err)

	router := gin.New()
	router.GET("/protected", middleware.Authenticate(jwt), func(c *gin.Context) {
		c.String(http.StatusOK, c.GetString(middleware.ContextKeyUserID))
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set(middleware.HeaderAuthorization, "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, userID.String(), rec.Body.String())
}

func TestAuthenticateRejectsMissingHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)

	jwt := security.NewJWTManager("test-secret-at-least-32-characters!", "my-golang", time.Minute)
	router := gin.New()
	router.GET("/protected", middleware.Authenticate(jwt), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestAuthenticateRejectsMalformedScheme(t *testing.T) {
	gin.SetMode(gin.TestMode)

	jwt := security.NewJWTManager("test-secret-at-least-32-characters!", "my-golang", time.Minute)
	router := gin.New()
	router.GET("/protected", middleware.Authenticate(jwt), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set(middleware.HeaderAuthorization, "Basic abc")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestAuthenticateRejectsInvalidToken(t *testing.T) {
	gin.SetMode(gin.TestMode)

	jwt := security.NewJWTManager("test-secret-at-least-32-characters!", "my-golang", time.Minute)
	router := gin.New()
	router.GET("/protected", middleware.Authenticate(jwt), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set(middleware.HeaderAuthorization, "Bearer not-a-jwt")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestBearerSchemesAndChallenge(t *testing.T) {
	jwt := security.NewJWTManager("test-secret-at-least-32-characters!", "test", time.Minute)
	token, err := jwt.IssueAccessToken(uuid.New())
	require.NoError(t, err)
	r := gin.New()
	r.GET("/private", middleware.Authenticate(jwt), func(c *gin.Context) { c.Status(200) })
	for _, scheme := range []string{"Bearer", "bearer", "BEARER"} {
		out := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/private", nil)
		req.Header.Set("Authorization", scheme+" "+token)
		r.ServeHTTP(out, req)
		require.Equal(t, 200, out.Code)
	}
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/private", nil))
	require.Equal(t, 401, out.Code)
	require.Contains(t, out.Header().Get("WWW-Authenticate"), "Bearer")
}
