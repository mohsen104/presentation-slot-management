package item

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/pagination"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

// Service exposes the example use cases.
type Service interface {
	Create(context.Context, CreateRequest) (Response, error)
	Get(context.Context, string) (Response, error)
	Update(context.Context, string, UpdateRequest) (Response, error)
	Delete(context.Context, string) error
	List(context.Context, ListRequest) (ListResponse, error)
}

type service struct{ repo Repository }

// NewService constructs the use cases with persistence injected.
func NewService(repo Repository) Service { return &service{repo: repo} }

func (s *service) Create(ctx context.Context, req CreateRequest) (Response, error) {
	if err := normalizeCreate(&req); err != nil {
		return Response{}, err
	}
	id, err := utils.NewUUIDv7()
	if err != nil {
		return Response{}, apperrors.NewInternalError(err)
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	row, err := s.repo.Create(ctx, Item{BaseModel: utils.BaseModel{ID: id}, Name: req.Name, Description: req.Description, Active: active})
	if err != nil {
		return Response{}, translate(err)
	}
	return ToResponse(row), nil
}
func (s *service) Get(ctx context.Context, raw string) (Response, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return Response{}, translate(ErrNotFound)
	}
	row, err := s.repo.Get(ctx, id)
	if err != nil {
		return Response{}, translate(err)
	}
	return ToResponse(row), nil
}
func (s *service) Update(ctx context.Context, raw string, req UpdateRequest) (Response, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return Response{}, translate(ErrNotFound)
	}
	if err := normalizeUpdate(&req); err != nil {
		return Response{}, err
	}
	row, err := s.repo.Update(ctx, id, req)
	if err != nil {
		return Response{}, translate(err)
	}
	return ToResponse(row), nil
}
func (s *service) Delete(ctx context.Context, raw string) error {
	id, err := uuid.Parse(raw)
	if err != nil {
		return translate(ErrNotFound)
	}
	return translate(s.repo.Delete(ctx, id))
}
func (s *service) List(ctx context.Context, req ListRequest) (ListResponse, error) {
	req.Normalize()
	if err := validator.Text(req.Search); err != nil {
		return ListResponse{}, err
	}
	req.SortBy = pagination.AllowedSortColumn(req.SortBy, []string{"created_at", "name"}, "created_at")
	rows, total, err := s.repo.List(ctx, req)
	if err != nil {
		return ListResponse{}, translate(err)
	}
	items := make([]Response, 0, len(rows))
	for _, row := range rows {
		items = append(items, ToResponse(row))
	}
	return ListResponse(pagination.NewResult(items, req.Request, total)), nil
}
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return apperrors.NewNotFoundError("item not found")
	case errors.Is(err, ErrNameExists):
		return apperrors.NewConflictError("an item with this name already exists")
	default:
		return apperrors.NewInternalError(err)
	}
}
