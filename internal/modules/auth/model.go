// Package auth implements authentication and session management:
// registration, login, JWT access tokens, opaque refresh-token rotation
// with reuse detection, logout, and profile caching.
package auth

import (
	"time"

	"github.com/google/uuid"

	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
)

// Refresh token lifecycle statuses persisted in refresh_tokens.status.
// Expired tokens are active rows whose expires_at is in the past.
const (
	TokenStatusActive   = "active"
	TokenStatusConsumed = "consumed"
	TokenStatusRevoked  = "revoked"
)

// RefreshToken is the domain representation of a stored refresh token.
// Raw tokens are never persisted; only TokenHash (SHA-256) is.
type RefreshToken struct {
	utils.BaseModel
	UserID     uuid.UUID
	FamilyID   uuid.UUID
	TokenHash  string
	Status     string
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	ReplacedBy *uuid.UUID
	RevokedAt  *time.Time
}
