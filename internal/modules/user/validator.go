package user

import (
	"strings"

	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

// ValidateCreateUserRequest validates a normalized creation payload.
func ValidateCreateUserRequest(req CreateUserRequest) error { return validator.Struct(req) }

// ValidateUpdateUserRequest validates an effective partial update.
func ValidateUpdateUserRequest(req UpdateUserRequest) error {
	if req.Name == nil && req.Email == nil {
		return apperrors.NewValidationError("at least one field is required")
	}
	return validator.Struct(req)
}

// NormalizeEmail provides one canonical identity representation.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }
