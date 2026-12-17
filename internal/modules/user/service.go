package user

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/pagination"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

// Service exposes generic account administration without domain dependencies.
type Service interface {
	CreateUser(context.Context, CreateUserRequest) (UserResponse, error)
	GetUserByID(context.Context, string) (UserResponse, error)
	UpdateUser(context.Context, string, UpdateUserRequest) (UserResponse, error)
	DeleteUser(context.Context, string) error
	ListUsers(context.Context, ListUsersRequest) (UserListResponse, error)
}

// ProfileCacheInvalidator invalidates public profile data after updates.
type ProfileCacheInvalidator interface {
	InvalidateProfile(context.Context, uuid.UUID) error
}
type service struct {
	repo        Repository
	tx          database.TxManager
	invalidator ProfileCacheInvalidator
}

// NewService constructs account administration use cases.
func NewService(repo Repository, tx database.TxManager, invalidator ProfileCacheInvalidator) Service {
	return &service{repo: repo, tx: tx, invalidator: invalidator}
}
func (s *service) CreateUser(ctx context.Context, req CreateUserRequest) (UserResponse, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.Email = NormalizeEmail(req.Email)
	if err := ValidateCreateUserRequest(req); err != nil {
		return UserResponse{}, err
	}
	hash, err := security.HashPassword(req.Password)
	if err != nil {
		return UserResponse{}, translate(err)
	}
	id, err := utils.NewUUIDv7()
	if err != nil {
		return UserResponse{}, translate(err)
	}
	var created User
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		created, err = s.repo.Create(ctx, User{BaseModel: utils.BaseModel{ID: id}, Name: req.Name, Email: req.Email, PasswordHash: hash})
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return UserResponse{}, translate(err)
	}
	return ToUserResponse(created), nil
}
func (s *service) GetUserByID(ctx context.Context, raw string) (UserResponse, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return UserResponse{}, translate(ErrNotFound)
	}
	row, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return UserResponse{}, translate(err)
	}
	return ToUserResponse(row), nil
}
func (s *service) UpdateUser(ctx context.Context, raw string, req UpdateUserRequest) (UserResponse, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return UserResponse{}, translate(ErrNotFound)
	}
	if req.Name != nil {
		v := strings.TrimSpace(*req.Name)
		req.Name = &v
	}
	if req.Email != nil {
		v := NormalizeEmail(*req.Email)
		req.Email = &v
	}
	if err := ValidateUpdateUserRequest(req); err != nil {
		return UserResponse{}, err
	}
	var row User
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		current, err := s.repo.LockByID(ctx, id)
		if err != nil {
			return err
		}
		row, err = s.repo.Update(ctx, id, UpdateParams{Name: req.Name, Email: req.Email})
		if err != nil {
			return err
		}
		if row.Email != current.Email {
			return s.repo.RevokeSessions(ctx, id)
		}
		return nil
	})
	if err != nil {
		return UserResponse{}, translate(err)
	}
	s.invalidate(ctx, id)
	return ToUserResponse(row), nil
}
func (s *service) DeleteUser(ctx context.Context, raw string) error {
	id, err := uuid.Parse(raw)
	if err != nil {
		return translate(ErrNotFound)
	}
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.repo.LockByID(ctx, id); err != nil {
			return err
		}
		if err := s.repo.SoftDelete(ctx, id); err != nil {
			return err
		}
		return s.repo.RevokeSessions(ctx, id)
	})
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "presentation_account_has_commitments" {
			return apperrors.NewConflictError("resolve upcoming presentation commitments before deleting this account")
		}
		return translate(err)
	}
	s.invalidate(ctx, id)
	return nil
}
func (s *service) ListUsers(ctx context.Context, req ListUsersRequest) (UserListResponse, error) {
	req.Normalize()
	if err := validator.Text(req.Search); err != nil {
		return UserListResponse{}, err
	}
	req.SortBy = pagination.AllowedSortColumn(req.SortBy, []string{"created_at", "name", "email"}, "created_at")
	rows, total, err := s.repo.List(ctx, req.Request)
	if err != nil {
		return UserListResponse{}, translate(err)
	}
	return UserListResponse(pagination.NewResult(ToUserResponseList(rows), req.Request, total)), nil
}
func (s *service) invalidate(ctx context.Context, id uuid.UUID) {
	if s.invalidator != nil {
		invalidateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if err := s.invalidator.InvalidateProfile(invalidateCtx, id); err != nil {
			slog.Error("profile cache invalidation failed", "user_id", id.String(), "error", err)
		}
	}
}
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return apperrors.NewNotFoundError("user not found")
	case errors.Is(err, ErrEmailExists):
		return apperrors.NewConflictError("a user with this email already exists")
	default:
		return apperrors.NewInternalError(err)
	}
}
