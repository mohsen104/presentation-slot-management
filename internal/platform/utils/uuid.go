// Package utils contains small, generic helpers shared across features
// that don't warrant their own dedicated package.
package utils

import (
	"fmt"

	"github.com/google/uuid"
)

// NewUUIDv7 generates a new UUID version 7 (time-ordered), used as the
// primary key for all entities so IDs are both globally unique and
// naturally sortable by creation time.
func NewUUIDv7() (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("utils: failed to generate uuid v7: %w", err)
	}
	return id, nil
}
