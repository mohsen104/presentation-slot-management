package user

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
	"github.com/yourorg/presentation-slot-management/pkg/pagination"
)

// UpdateParams carries partial fields to update on a user.
type UpdateParams struct {
	Name         *string
	Email        *string
	PasswordHash *string
}

// Repository defines persistence operations for users.
type Repository interface {
	LockByID(ctx context.Context, id uuid.UUID) (User, error)
	RevokeSessions(ctx context.Context, id uuid.UUID) error
	Create(ctx context.Context, user User) (User, error)
	GetByID(ctx context.Context, id uuid.UUID) (User, error)
	GetByName(ctx context.Context, name string) (User, error)
	GetByEmail(ctx context.Context, email string) (User, error)
	Update(ctx context.Context, id uuid.UUID, params UpdateParams) (User, error)
	SoftDelete(ctx context.Context, id uuid.UUID) error
	List(ctx context.Context, req pagination.Request) ([]User, int64, error)
}

type repository struct {
	pool *pgxpool.Pool
}

// NewRepository creates a user Repository backed by the given pool.
func NewRepository(pool *pgxpool.Pool) Repository {
	return &repository{pool: pool}
}

func (r *repository) queries(ctx context.Context) *sqlc.Queries {
	return sqlc.New(database.Executor(ctx, r.pool))
}

func (r *repository) Create(ctx context.Context, user User) (User, error) {
	row, err := r.queries(ctx).CreateUser(ctx, sqlc.CreateUserParams{
		ID:           user.ID,
		Name:         user.Name,
		Email:        user.Email,
		PasswordHash: user.PasswordHash,
	})
	if err != nil {
		if uerr := mapUniqueViolation(err); uerr != nil {
			return User{}, uerr
		}

		return User{}, fmt.Errorf("user: failed to create: %w", err)
	}

	return toDomain(row), nil
}

func (r *repository) GetByID(ctx context.Context, id uuid.UUID) (User, error) {
	row, err := r.queries(ctx).GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}

		return User{}, fmt.Errorf("user: failed to get: %w", err)
	}

	return toDomain(row), nil
}

func (r *repository) GetByName(ctx context.Context, name string) (User, error) {
	row, err := r.queries(ctx).GetUserByName(ctx, name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}

		return User{}, fmt.Errorf("user: failed to get by name: %w", err)
	}

	return toDomain(row), nil
}

func (r *repository) Update(
	ctx context.Context,
	id uuid.UUID,
	params UpdateParams,
) (User, error) {
	row, err := r.queries(ctx).UpdateUser(ctx, sqlc.UpdateUserParams{
		ID:           id,
		Name:         params.Name,
		Email:        params.Email,
		PasswordHash: params.PasswordHash,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}

		if uerr := mapUniqueViolation(err); uerr != nil {
			return User{}, uerr
		}

		return User{}, fmt.Errorf("user: failed to update: %w", err)
	}

	return toDomain(row), nil
}

// GetByEmail returns the active user with the given email address.
func (r *repository) GetByEmail(ctx context.Context, email string) (User, error) {
	row, err := r.queries(ctx).GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}

		return User{}, fmt.Errorf("user: failed to get by email: %w", err)
	}

	return toDomain(row), nil
}

// nullableString converts an empty string to nil so optional columns stay
// NULL instead of being written as empty strings.
func nullableString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *repository) SoftDelete(ctx context.Context, id uuid.UUID) error {
	rows, err := r.queries(ctx).DeleteUser(ctx, id)
	if err != nil {
		return fmt.Errorf("user: failed to delete: %w", err)
	}

	if rows == 0 {
		return ErrNotFound
	}

	return nil
}

func (r *repository) List(
	ctx context.Context,
	req pagination.Request,
) ([]User, int64, error) {
	q := r.queries(ctx)

	var search *string
	if req.Search != "" {
		search = &req.Search
	}

	total, err := q.CountUsers(ctx, search)
	if err != nil {
		return nil, 0, fmt.Errorf("user: failed to count: %w", err)
	}

	limit := int32(req.Limit)
	offset := int32(req.Offset())

	var rows []sqlc.User

	switch req.SortBy {
	case "email":
		rows, err = q.ListUsersByEmail(ctx, sqlc.ListUsersByEmailParams{Search: search, SortDir: req.SortDir, LimitCount: limit, OffsetCount: offset})
	case "name":
		rows, err = q.ListUsersByName(ctx, sqlc.ListUsersByNameParams{
			Search:      search,
			SortDir:     req.SortDir,
			LimitCount:  limit,
			OffsetCount: offset,
		})
	default:
		rows, err = q.ListUsersByCreatedAt(ctx, sqlc.ListUsersByCreatedAtParams{
			Search:      search,
			SortDir:     req.SortDir,
			LimitCount:  limit,
			OffsetCount: offset,
		})
	}

	if err != nil {
		return nil, 0, fmt.Errorf("user: failed to list: %w", err)
	}

	users := make([]User, 0, len(rows))
	for _, row := range rows {
		users = append(users, toDomain(row))
	}

	return users, total, nil
}

func (r *repository) LockByID(ctx context.Context, id uuid.UUID) (User, error) {
	row, err := r.queries(ctx).LockUserByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("user: lock: %w", err)
	}
	return toDomain(row), nil
}

func (r *repository) RevokeSessions(ctx context.Context, id uuid.UUID) error {
	_, err := r.queries(ctx).RevokeUserSessions(ctx, id)
	return err
}

// NewSeedRepository shares the normal SQLC/transaction adapter with startup seeding.
func NewSeedRepository(pool *pgxpool.Pool) SeedRepository { return &repository{pool: pool} }

// SeedIfAbsent handles concurrent API starts through the unique email index.
func (r *repository) SeedIfAbsent(ctx context.Context, u User) (bool, error) {
	rows, err := r.queries(ctx).SeedUserIfAbsent(ctx, sqlc.SeedUserIfAbsentParams{ID: u.ID, Name: u.Name, Email: u.Email, PasswordHash: u.PasswordHash})
	if err != nil {
		return false, fmt.Errorf("user: failed to seed account: %w", err)
	}
	return rows == 1, nil
}
