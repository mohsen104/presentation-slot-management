package auth

import (
	"errors"
	"fmt"
	"time"
)

// ErrTokenNotFound is returned when no refresh token matches the lookup.
var ErrTokenNotFound = errors.New("auth: refresh token not found")

// LockedError signals a temporary login lockout. It is not an AppError
// because the platform error mapping has no 429 type; the handler writes
// the 429 response and Retry-After header from this type directly.
type LockedError struct {
	// RetryAfter is how long the client should wait before retrying.
	RetryAfter time.Duration
}

// Error implements the error interface.
func (e *LockedError) Error() string {
	return fmt.Sprintf("auth: account temporarily locked, retry after %s", e.RetryAfter)
}
