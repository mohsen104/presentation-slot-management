package item

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
)

// Repository defines the module's persistence boundary.
type Repository interface {
	Create(context.Context, Item) (Item, error)
	Get(context.Context, uuid.UUID) (Item, error)
	Update(context.Context, uuid.UUID, UpdateRequest) (Item, error)
	Delete(context.Context, uuid.UUID) error
	List(context.Context, ListRequest) ([]Item, int64, error)
}
type repository struct{ pool *pgxpool.Pool }

// NewRepository constructs the PostgreSQL adapter.
func NewRepository(pool *pgxpool.Pool) Repository { return &repository{pool: pool} }
func (r *repository) queries(ctx context.Context) *sqlc.Queries {
	return sqlc.New(database.Executor(ctx, r.pool))
}
func mapError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "items_name_active_key" {
		return ErrNameExists
	}
	return fmt.Errorf("item: database operation: %w", err)
}
func (r *repository) Create(ctx context.Context, i Item) (Item, error) {
	row, err := r.queries(ctx).CreateItem(ctx, sqlc.CreateItemParams{ID: i.ID, Name: i.Name, Description: i.Description, Active: i.Active})
	if err != nil {
		return Item{}, mapError(err)
	}
	return toDomain(row), nil
}
func (r *repository) Get(ctx context.Context, id uuid.UUID) (Item, error) {
	row, err := r.queries(ctx).GetItem(ctx, id)
	if err != nil {
		return Item{}, mapError(err)
	}
	return toDomain(row), nil
}
func (r *repository) Update(ctx context.Context, id uuid.UUID, p UpdateRequest) (Item, error) {
	row, err := r.queries(ctx).UpdateItem(ctx, sqlc.UpdateItemParams{ID: id, Name: p.Name, Description: p.Description, Active: p.Active})
	if err != nil {
		return Item{}, mapError(err)
	}
	return toDomain(row), nil
}
func (r *repository) Delete(ctx context.Context, id uuid.UUID) error {
	n, err := r.queries(ctx).DeleteItem(ctx, id)
	if err != nil {
		return mapError(err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func (r *repository) List(ctx context.Context, req ListRequest) ([]Item, int64, error) {
	q := r.queries(ctx)
	var search *string
	if req.Search != "" {
		search = &req.Search
	}
	total, err := q.CountItems(ctx, sqlc.CountItemsParams{Search: search, Active: req.Active})
	if err != nil {
		return nil, 0, mapError(err)
	}
	var rows []sqlc.Item
	if req.SortBy == "name" {
		rows, err = q.ListItemsByName(ctx, sqlc.ListItemsByNameParams{Search: search, Active: req.Active, SortDir: req.SortDir, LimitCount: int32(req.Limit), OffsetCount: int32(req.Offset())})
	} else {
		rows, err = q.ListItemsByCreatedAt(ctx, sqlc.ListItemsByCreatedAtParams{Search: search, Active: req.Active, SortDir: req.SortDir, LimitCount: int32(req.Limit), OffsetCount: int32(req.Offset())})
	}
	if err != nil {
		return nil, 0, mapError(err)
	}
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, toDomain(row))
	}
	return items, total, nil
}
