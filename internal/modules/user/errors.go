package user

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
)

var (
	// ErrNotFound is returned when no active user matches the lookup.
	ErrNotFound = errors.New("user: not found")
	// ErrEmailExists is returned when a user email conflicts.
	ErrEmailExists = errors.New("user: email already exists")
)

const (
	// emailUniqueConstraint is the partial unique index name created by
	// migrations for active users.
	emailUniqueConstraint = "users_email_active_key"
	// emailInlineUniqueConstraint is the name PostgreSQL assigns to the
	// inline UNIQUE (email) column constraint of the users table.
	emailInlineUniqueConstraint = "users_email_key"
)

func mapUniqueViolation(err error) error {
	if !database.IsUniqueViolation(err) {
		return nil
	}

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return nil
	}

	switch pgErr.ConstraintName {
	case emailUniqueConstraint, emailInlineUniqueConstraint:
		return ErrEmailExists
	default:
		return nil
	}
}
