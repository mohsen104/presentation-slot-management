// Package file manages private user-owned files and durable storage cleanup.
package file

import (
	"github.com/google/uuid"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
)

// File is metadata for one private object; object keys never reach public DTOs.
type File struct {
	utils.BaseModel
	OwnerID      uuid.UUID
	ObjectKey    string
	OriginalName string
	Name         string
	Description  string
	SizeBytes    int64
	DetectedMIME string
	SHA256       string
	Status       string
}
