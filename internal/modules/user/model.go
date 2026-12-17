// Package user implements generic account CRUD and credential lookups.
package user

import (
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
)

// User is the domain entity for a named user. PasswordHash holds the
// Argon2id PHC string and is never serialized to any API response.
type User struct {
	utils.BaseModel
	Name         string `json:"name"`
	Email        string `json:"email"`
	PasswordHash string `json:"-"`
}
