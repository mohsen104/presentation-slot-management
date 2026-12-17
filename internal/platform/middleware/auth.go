package middleware

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/gin-gonic/gin"

	"github.com/yourorg/presentation-slot-management/internal/platform/security"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

// Authenticate returns middleware that validates a Bearer access token and
// stores the authenticated user id in the Gin context. Validation is
// stateless and does not query the database.
func Authenticate(jwt *security.JWTManager) gin.HandlerFunc { return authenticate(jwt, nil) }

// AuthenticateAccount validates a token and checks that its account is active.
func AuthenticateAccount(jwt *security.JWTManager, checker AccountChecker) gin.HandlerFunc {
	return authenticate(jwt, checker)
}
func authenticate(jwt *security.JWTManager, checker AccountChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader(HeaderAuthorization)
		if header == "" {
			response.Error(c, apperrors.NewUnauthorizedError("missing authorization header"))
			c.Abort()
			return
		}

		scheme, raw, found := strings.Cut(header, " ")
		if !found || !strings.EqualFold(scheme, "Bearer") {
			response.Error(c, apperrors.NewUnauthorizedError("invalid authorization scheme"))
			c.Abort()
			return
		}

		token := strings.TrimSpace(raw)
		if token == "" {
			response.Error(c, apperrors.NewUnauthorizedError("missing access token"))
			c.Abort()
			return
		}

		claims, err := jwt.ParseAccessClaims(token)
		if err != nil {
			response.Error(c, apperrors.NewUnauthorizedError("invalid or expired access token"))
			c.Abort()
			return
		}

		userID, _ := uuid.Parse(claims.Subject)
		c.Set(ContextKeyAccessExpiresAt, claims.ExpiresAt.Time)
		if checker != nil {
			active, err := checker.Active(c.Request.Context(), userID)
			if err != nil {
				response.Error(c, err)
				c.Abort()
				return
			}
			if !active {
				response.Error(c, apperrors.NewUnauthorizedError("invalid or expired access token"))
				c.Abort()
				return
			}
		}
		c.Set(ContextKeyUserID, userID.String())
		c.Next()
	}
}

// AccountChecker resolves account activity without a feature dependency.
type AccountChecker interface {
	Active(context.Context, uuid.UUID) (bool, error)
}
