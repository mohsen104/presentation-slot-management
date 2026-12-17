package auth

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
)

// pgTimestamptz converts a Go time into a valid pgtype.Timestamptz.
func pgTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

// uuidNullable converts a uuid.UUID into a valid pgtype.UUID.
func uuidNullable(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

// utilsBaseModel extracts the shared base fields from a refresh-token row.
func utilsBaseModel(row sqlc.RefreshToken) utils.BaseModel {
	return utils.BaseModel{
		ID:        row.ID,
		CreatedAt: row.CreatedAt.Time,
		UpdatedAt: row.UpdatedAt.Time,
	}
}
