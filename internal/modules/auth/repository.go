package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
)

// Repository defines persistence operations for refresh tokens.
type Repository interface {
	GetByHash(context.Context, string) (RefreshToken, error)
	// Create stores a new refresh token in the given (possibly ambient
	// transaction) context.
	Create(ctx context.Context, token RefreshToken) (RefreshToken, error)
	// GetByHashForUpdate fetches a token row with FOR UPDATE locking so
	// concurrent rotations of the same token serialize.
	GetByHashForUpdate(ctx context.Context, tokenHash string) (RefreshToken, error)
	// Consume marks a token as used and records which token replaced it.
	Consume(ctx context.Context, id, replacedBy uuid.UUID) error
	// RevokeFamily revokes every active token in a family, returning the
	// number of revoked rows.
	RevokeFamily(ctx context.Context, familyID uuid.UUID) (int64, error)
	// RevokeAllForUser revokes every active token of a user across all
	// families, returning the number of revoked rows.
	RevokeAllForUser(ctx context.Context, userID uuid.UUID) (int64, error)
}

type repository struct {
	pool *pgxpool.Pool
}

// NewRepository creates a refresh token Repository backed by the given
// pool.
func NewRepository(pool *pgxpool.Pool) Repository {
	return &repository{pool: pool}
}

func (r *repository) queries(ctx context.Context) *sqlc.Queries {
	return sqlc.New(database.Executor(ctx, r.pool))
}

func (r *repository) Create(ctx context.Context, token RefreshToken) (RefreshToken, error) {
	row, err := r.queries(ctx).CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		ID:        token.ID,
		UserID:    token.UserID,
		FamilyID:  token.FamilyID,
		TokenHash: token.TokenHash,
		ExpiresAt: pgTimestamptz(token.ExpiresAt),
	})
	if err != nil {
		return RefreshToken{}, fmt.Errorf("auth: failed to create refresh token: %w", err)
	}

	return toDomain(row), nil
}

func (r *repository) GetByHashForUpdate(ctx context.Context, tokenHash string) (RefreshToken, error) {
	row, err := r.queries(ctx).GetRefreshTokenByHashForUpdate(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RefreshToken{}, ErrTokenNotFound
		}

		return RefreshToken{}, fmt.Errorf("auth: failed to get refresh token: %w", err)
	}

	return toDomain(row), nil
}

func (r *repository) Consume(ctx context.Context, id, replacedBy uuid.UUID) error {
	return r.queries(ctx).ConsumeRefreshToken(ctx, sqlc.ConsumeRefreshTokenParams{
		ID:         id,
		ReplacedBy: uuidNullable(replacedBy),
	})
}

func (r *repository) RevokeFamily(ctx context.Context, familyID uuid.UUID) (int64, error) {
	rows, err := r.queries(ctx).RevokeRefreshTokenFamily(ctx, familyID)
	if err != nil {
		return 0, fmt.Errorf("auth: failed to revoke token family: %w", err)
	}

	return rows, nil
}

func (r *repository) RevokeAllForUser(ctx context.Context, userID uuid.UUID) (int64, error) {
	rows, err := r.queries(ctx).RevokeAllUserRefreshTokens(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("auth: failed to revoke user tokens: %w", err)
	}

	return rows, nil
}

func toDomain(row sqlc.RefreshToken) RefreshToken {
	token := RefreshToken{
		BaseModel: utilsBaseModel(row),
		UserID:    row.UserID,
		FamilyID:  row.FamilyID,
		TokenHash: row.TokenHash,
		Status:    row.Status,
		ExpiresAt: row.ExpiresAt.Time,
	}

	if row.ConsumedAt.Valid {
		t := row.ConsumedAt.Time
		token.ConsumedAt = &t
	}
	if row.ReplacedBy.Valid {
		id := uuid.UUID(row.ReplacedBy.Bytes)
		token.ReplacedBy = &id
	}
	if row.RevokedAt.Valid {
		t := row.RevokedAt.Time
		token.RevokedAt = &t
	}

	return token
}

func (r *repository) GetByHash(ctx context.Context, hash string) (RefreshToken, error) {
	row, err := r.queries(ctx).GetRefreshTokenByHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return RefreshToken{}, ErrTokenNotFound
	}
	if err != nil {
		return RefreshToken{}, fmt.Errorf("auth: lookup: %w", err)
	}
	return toDomain(row), nil
}
