package utils

import (
	"time"

	"github.com/google/uuid"
)

// BaseModel holds the fields common to every persistent entity. Feature
// models embed it so every table consistently supports UUID v7 primary
// keys, creation/update timestamps, and soft deletes.
type BaseModel struct {
	ID        uuid.UUID  `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"-"`
}

// IsDeleted reports whether the entity has been soft-deleted.
func (b BaseModel) IsDeleted() bool {
	return b.DeletedAt != nil
}
