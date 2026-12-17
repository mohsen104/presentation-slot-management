package file

import (
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
)

func toDomain(row sqlc.StoredFile) File {
	f := File{BaseModel: utils.BaseModel{ID: row.ID, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time}, OwnerID: row.OwnerID, ObjectKey: row.ObjectKey, OriginalName: row.OriginalName, Name: row.Name, Description: row.Description, SizeBytes: row.SizeBytes, DetectedMIME: row.DetectedMime, SHA256: row.Sha256, Status: row.Status}
	if row.DeletedAt.Valid {
		f.DeletedAt = &row.DeletedAt.Time
	}
	return f
}
