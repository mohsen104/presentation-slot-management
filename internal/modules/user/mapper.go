package user

import (
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
)

func toDomain(r sqlc.User) User {
	user := User{
		BaseModel: utils.BaseModel{
			ID:        r.ID,
			CreatedAt: r.CreatedAt.Time,
			UpdatedAt: r.UpdatedAt.Time,
		},
		Name:  r.Name,
		Email: r.Email,
	}

	user.PasswordHash = r.PasswordHash

	return user
}
