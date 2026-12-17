package user

import (
	"context"
	"strings"

	"github.com/yourorg/presentation-slot-management/internal/platform/security"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
)

// SeedRepository supports an atomic insert that never modifies an existing identity.
type SeedRepository interface {
	SeedIfAbsent(context.Context, User) (bool, error)
}

// SeedInitialUser creates an ordinary account once. A conflict, including a
// soft-deleted account, leaves every existing field and session unchanged.
// It returns true only for the process that inserted the account.
func SeedInitialUser(ctx context.Context, repo SeedRepository, req CreateUserRequest) (bool, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.Email = NormalizeEmail(req.Email)
	if err := ValidateCreateUserRequest(req); err != nil {
		return false, err
	}
	hash, err := security.HashPassword(req.Password)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	id, err := utils.NewUUIDv7()
	if err != nil {
		return false, err
	}
	return repo.SeedIfAbsent(ctx, User{BaseModel: utils.BaseModel{ID: id}, Name: req.Name, Email: req.Email, PasswordHash: hash})
}
