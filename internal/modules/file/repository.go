package file

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
)

// Repository defines metadata persistence; transactions belong to the service.
type Repository interface {
	Reserve(context.Context, uuid.UUID, int64, int64) error
	Release(context.Context, uuid.UUID, int64) error
	Usage(context.Context, uuid.UUID) (int64, error)
	Create(context.Context, File) (File, error)
	Get(context.Context, uuid.UUID, uuid.UUID) (File, error)
	Lock(context.Context, uuid.UUID, uuid.UUID) (File, error)
	Ready(context.Context, uuid.UUID) (File, error)
	MarkDeleting(context.Context, uuid.UUID) error
	FinalizeDelete(context.Context, uuid.UUID) (bool, error)
	Update(context.Context, uuid.UUID, uuid.UUID, UpdateRequest) (File, error)
	List(context.Context, uuid.UUID, ListRequest) ([]File, int64, error)
	CleanupCandidates(context.Context, time.Time) ([]File, error)
	ClaimCleanup(context.Context, uuid.UUID, time.Time) (File, error)
	MarkDeletedAccountFiles(context.Context, time.Time) error
}
type repository struct{ pool *pgxpool.Pool }

// NewRepository constructs a SQLC-backed adapter.
func NewRepository(pool *pgxpool.Pool) Repository { return &repository{pool: pool} }
func (r *repository) q(ctx context.Context) *sqlc.Queries {
	return sqlc.New(database.Executor(ctx, r.pool))
}
func dbError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("file: metadata: %w", err)
}
func (r *repository) Reserve(ctx context.Context, owner uuid.UUID, size, quota int64) error {
	q := r.q(ctx)
	if err := q.EnsureFileUsage(ctx, owner); err != nil {
		return dbError(err)
	}
	n, err := q.ReserveFileBytes(ctx, sqlc.ReserveFileBytesParams{OwnerID: owner, SizeBytes: size, Quota: quota})
	if err != nil {
		return dbError(err)
	}
	if n == 0 {
		return ErrQuota
	}
	return nil
}
func (r *repository) Release(ctx context.Context, owner uuid.UUID, size int64) error {
	return r.q(ctx).ReleaseFileBytes(ctx, sqlc.ReleaseFileBytesParams{OwnerID: owner, UsedBytes: size})
}
func (r *repository) Usage(ctx context.Context, owner uuid.UUID) (int64, error) {
	return r.q(ctx).GetFileUsage(ctx, owner)
}
func (r *repository) Create(ctx context.Context, f File) (File, error) {
	row, err := r.q(ctx).CreateStoredFile(ctx, sqlc.CreateStoredFileParams{ID: f.ID, OwnerID: f.OwnerID, ObjectKey: f.ObjectKey, OriginalName: f.OriginalName, Name: f.Name, Description: f.Description, SizeBytes: f.SizeBytes, DetectedMime: f.DetectedMIME, Sha256: f.SHA256})
	if err != nil {
		return File{}, dbError(err)
	}
	return toDomain(row), nil
}
func (r *repository) Get(ctx context.Context, owner, id uuid.UUID) (File, error) {
	row, err := r.q(ctx).GetStoredFile(ctx, sqlc.GetStoredFileParams{ID: id, OwnerID: owner})
	if err != nil {
		return File{}, dbError(err)
	}
	return toDomain(row), nil
}
func (r *repository) Lock(ctx context.Context, owner, id uuid.UUID) (File, error) {
	row, err := r.q(ctx).LockStoredFile(ctx, sqlc.LockStoredFileParams{ID: id, OwnerID: owner})
	if err != nil {
		return File{}, dbError(err)
	}
	return toDomain(row), nil
}
func (r *repository) Ready(ctx context.Context, id uuid.UUID) (File, error) {
	row, err := r.q(ctx).ReadyStoredFile(ctx, id)
	if err != nil {
		return File{}, dbError(err)
	}
	return toDomain(row), nil
}
func (r *repository) MarkDeleting(ctx context.Context, id uuid.UUID) error {
	return r.q(ctx).MarkStoredFileDeleting(ctx, id)
}
func (r *repository) FinalizeDelete(ctx context.Context, id uuid.UUID) (bool, error) {
	n, err := r.q(ctx).FinalizeStoredFileDeletion(ctx, id)
	return n == 1, err
}
func (r *repository) Update(ctx context.Context, owner, id uuid.UUID, p UpdateRequest) (File, error) {
	row, err := r.q(ctx).UpdateStoredFile(ctx, sqlc.UpdateStoredFileParams{ID: id, OwnerID: owner, Name: p.Name, Description: p.Description})
	if err != nil {
		return File{}, dbError(err)
	}
	return toDomain(row), nil
}
func (r *repository) List(ctx context.Context, owner uuid.UUID, p ListRequest) ([]File, int64, error) {
	var search, mime, status *string
	if p.Search != "" {
		search = &p.Search
	}
	if p.MIME != "" {
		mime = &p.MIME
	}
	if p.Status != "" {
		status = &p.Status
	}
	q := r.q(ctx)
	total, err := q.CountStoredFiles(ctx, sqlc.CountStoredFilesParams{OwnerID: owner, Search: search, Mime: mime, Status: status})
	if err != nil {
		return nil, 0, dbError(err)
	}
	var rows []sqlc.StoredFile
	switch p.SortBy {
	case "name":
		rows, err = q.ListStoredFilesByName(ctx, sqlc.ListStoredFilesByNameParams{OwnerID: owner, Search: search, Mime: mime, Status: status, SortDir: p.SortDir, LimitCount: int32(p.Limit), OffsetCount: int32(p.Offset())})
	case "size_bytes":
		rows, err = q.ListStoredFilesBySize(ctx, sqlc.ListStoredFilesBySizeParams{OwnerID: owner, Search: search, Mime: mime, Status: status, SortDir: p.SortDir, LimitCount: int32(p.Limit), OffsetCount: int32(p.Offset())})
	default:
		rows, err = q.ListStoredFilesByCreatedAt(ctx, sqlc.ListStoredFilesByCreatedAtParams{OwnerID: owner, Search: search, Mime: mime, Status: status, SortDir: p.SortDir, LimitCount: int32(p.Limit), OffsetCount: int32(p.Offset())})
	}
	if err != nil {
		return nil, 0, dbError(err)
	}
	out := make([]File, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDomain(row))
	}
	return out, total, nil
}
func (r *repository) CleanupCandidates(ctx context.Context, cutoff time.Time) ([]File, error) {
	rows, err := r.q(ctx).ListFileCleanup(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
	if err != nil {
		return nil, dbError(err)
	}
	out := make([]File, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDomain(row))
	}
	return out, nil
}
func (r *repository) ClaimCleanup(ctx context.Context, id uuid.UUID, cutoff time.Time) (File, error) {
	row, err := r.q(ctx).ClaimFileCleanup(ctx, sqlc.ClaimFileCleanupParams{ID: id, CreatedAt: pgtype.Timestamptz{Time: cutoff, Valid: true}})
	if err != nil {
		return File{}, dbError(err)
	}
	return toDomain(row), nil
}

func (r *repository) MarkDeletedAccountFiles(ctx context.Context, cutoff time.Time) error {
	_, err := r.q(ctx).MarkDeletedAccountFiles(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
	return err
}
