package item

import (
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
)

func toDomain(row sqlc.Item) Item {
	out := Item{BaseModel: utils.BaseModel{ID: row.ID, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time}, Name: row.Name, Description: row.Description, Active: row.Active}
	if row.DeletedAt.Valid {
		out.DeletedAt = &row.DeletedAt.Time
	}
	return out
}
