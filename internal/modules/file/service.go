package file

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/pagination"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

// ObjectStore is the file module's content persistence boundary.
type ObjectStore interface {
	Put(context.Context, string, []byte, string) error
	Get(context.Context, string) (io.ReadCloser, error)
	Delete(context.Context, string) error
}

// Service coordinates private metadata, quota and object-store operations.
type Service struct {
	repo  Repository
	store ObjectStore
	tx    database.TxManager
	cfg   config.FilesConfig
	log   *slog.Logger
}

// NewService constructs file use cases without depending on a particular S3 vendor.
func NewService(repo Repository, store ObjectStore, tx database.TxManager, cfg config.FilesConfig, log *slog.Logger) *Service {
	return &Service{repo: repo, store: store, tx: tx, cfg: cfg, log: log}
}
func parseIDs(owner, raw string) (uuid.UUID, uuid.UUID, error) {
	uid, err := uuid.Parse(owner)
	if err != nil {
		return uuid.Nil, uuid.Nil, apperrors.NewUnauthorizedError("invalid account")
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, uuid.Nil, translate(ErrNotFound)
	}
	return uid, id, nil
}

// Upload validates bytes before reserving quota and creating an immutable object.
func (s *Service) Upload(ctx context.Context, owner, name, description string, data []byte) (Response, error) {
	uid, err := uuid.Parse(owner)
	if err != nil {
		return Response{}, apperrors.NewUnauthorizedError("invalid account")
	}
	name, detected, err := validateUpload(name, description, data, s.cfg.MaxFileBytes, s.cfg.AllowedMIMEs)
	if err != nil {
		return Response{}, err
	}
	id, err := utils.NewUUIDv7()
	if err != nil {
		return Response{}, translate(err)
	}
	sum := sha256.Sum256(data)
	f := File{BaseModel: utils.BaseModel{ID: id}, OwnerID: uid, ObjectKey: uid.String() + "/" + id.String(), OriginalName: name, Name: name, Description: description, SizeBytes: int64(len(data)), DetectedMIME: detected, SHA256: hex.EncodeToString(sum[:]), Status: "pending"}
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.repo.Reserve(ctx, uid, f.SizeBytes, s.cfg.QuotaBytes); err != nil {
			return err
		}
		var err error
		f, err = s.repo.Create(ctx, f)
		return err
	})
	if err != nil {
		return Response{}, translate(err)
	}
	if err = s.store.Put(ctx, f.ObjectKey, data, f.DetectedMIME); err != nil {
		s.compensate(f.ID)
		return Response{}, unavailable("file upload failed", err)
	}
	ready, err := s.repo.Ready(ctx, f.ID)
	if err != nil {
		s.compensate(f.ID)
		return Response{}, translate(err)
	}
	return ToResponse(ready), nil
}
func (s *Service) compensate(id uuid.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// A failed PUT may still have reached storage. The metadata record stays
	// durable until an idempotent delete succeeds, preserving quota accounting.
	f, err := s.repo.ClaimCleanup(ctx, id, time.Now().UTC().Add(time.Second))
	if err == nil {
		err = s.removeObject(ctx, f)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		s.log.Warn("file compensation deferred", slog.String("file_id", id.String()), slog.String("error", err.Error()))
	}
}

// Get returns metadata only to its owning account.
func (s *Service) Get(ctx context.Context, owner, raw string) (Response, error) {
	uid, id, err := parseIDs(owner, raw)
	if err != nil {
		return Response{}, err
	}
	f, err := s.repo.Get(ctx, uid, id)
	if err != nil {
		return Response{}, translate(err)
	}
	return ToResponse(f), nil
}

// List lists only files belonging to the authenticated account.
func (s *Service) List(ctx context.Context, owner string, req ListRequest) (ListResponse, error) {
	uid, err := uuid.Parse(owner)
	if err != nil {
		return ListResponse{}, apperrors.NewUnauthorizedError("invalid account")
	}
	req.Normalize()
	if err := validator.Text(req.Search, req.MIME, req.Status); err != nil {
		return ListResponse{}, err
	}
	req.SortBy = pagination.AllowedSortColumn(req.SortBy, []string{"created_at", "name", "size_bytes"}, "created_at")
	if req.Status != "" && req.Status != "pending" && req.Status != "ready" && req.Status != "deleting" {
		return ListResponse{}, apperrors.NewBadRequestError("invalid file status")
	}
	req.MIME = strings.TrimSpace(req.MIME)
	rows, total, err := s.repo.List(ctx, uid, req)
	if err != nil {
		return ListResponse{}, translate(err)
	}
	out := make([]Response, 0, len(rows))
	for _, f := range rows {
		out = append(out, ToResponse(f))
	}
	return ListResponse(pagination.NewResult(out, req.Request, total)), nil
}

// Update changes display metadata of a ready owned file.
func (s *Service) Update(ctx context.Context, owner, raw string, req UpdateRequest) (Response, error) {
	uid, id, err := parseIDs(owner, raw)
	if err != nil {
		return Response{}, err
	}
	if err = validateUpdate(&req); err != nil {
		return Response{}, err
	}
	var f File
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		row, err := s.repo.Lock(ctx, uid, id)
		if err != nil {
			return err
		}
		if row.Status == "deleted" {
			return ErrNotFound
		}
		if row.Status != "ready" {
			return apperrors.NewConflictError("file is not ready")
		}
		f, err = s.repo.Update(ctx, uid, id, req)
		return err
	})
	if err != nil {
		var appErr *apperrors.AppError
		if apperrors.As(err, &appErr) {
			return Response{}, err
		}
		return Response{}, translate(err)
	}
	return ToResponse(f), nil
}

// Download streams only a ready owned object. The caller closes the body.
func (s *Service) Download(ctx context.Context, owner, raw string) (Response, io.ReadCloser, error) {
	uid, id, err := parseIDs(owner, raw)
	if err != nil {
		return Response{}, nil, err
	}
	f, err := s.repo.Get(ctx, uid, id)
	if err != nil {
		return Response{}, nil, translate(err)
	}
	if f.Status != "ready" {
		return Response{}, nil, apperrors.NewConflictError("file is not ready")
	}
	body, err := s.store.Get(ctx, f.ObjectKey)
	if err != nil {
		return Response{}, nil, unavailable("file content is unavailable", err)
	}
	return ToResponse(f), body, nil
}

// Delete durably marks deletion before removing contents and releasing quota.
// Retrying a deletion owned by the same account is idempotent.
func (s *Service) Delete(ctx context.Context, owner, raw string) error {
	uid, id, err := parseIDs(owner, raw)
	if err != nil {
		return err
	}
	var f File
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		f, err = s.repo.Lock(ctx, uid, id)
		if err != nil {
			return err
		}
		if f.Status == "deleted" {
			return nil
		}
		if f.Status == "pending" {
			return apperrors.NewConflictError("upload is still in progress")
		}
		return s.repo.MarkDeleting(ctx, id)
	})
	if err != nil {
		var appErr *apperrors.AppError
		if apperrors.As(err, &appErr) {
			return err
		}
		return translate(err)
	}
	if f.Status == "deleted" {
		return nil
	}
	if err = s.removeObject(ctx, f); err != nil {
		return unavailable("deletion is pending; retry later", err)
	}
	return nil
}
func (s *Service) removeObject(ctx context.Context, f File) error {
	if err := s.store.Delete(ctx, f.ObjectKey); err != nil {
		return err
	}
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		changed, err := s.repo.FinalizeDelete(ctx, f.ID)
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}
		return s.repo.Release(ctx, f.OwnerID, f.SizeBytes)
	})
}

// Usage reports bytes charged to this account, including pending cleanup.
func (s *Service) Usage(ctx context.Context, owner string) (UsageResponse, error) {
	uid, err := uuid.Parse(owner)
	if err != nil {
		return UsageResponse{}, apperrors.NewUnauthorizedError("invalid account")
	}
	used, err := s.repo.Usage(ctx, uid)
	if err != nil {
		return UsageResponse{}, translate(err)
	}
	available := max(int64(0), s.cfg.QuotaBytes-used)
	return UsageResponse{UsedBytes: used, QuotaBytes: s.cfg.QuotaBytes, AvailableBytes: available, MaxFileBytes: s.cfg.MaxFileBytes}, nil
}

// Reconcile repairs stale uploads and retryable deletions in bounded batches.
func (s *Service) Reconcile(ctx context.Context) error {
	if s.cfg.DeletedUserRetention > 0 {
		if err := s.repo.MarkDeletedAccountFiles(ctx, time.Now().UTC().Add(-s.cfg.DeletedUserRetention)); err != nil {
			return err
		}
	}
	cutoff := time.Now().UTC().Add(-s.cfg.StaleAfter)
	rows, err := s.repo.CleanupCandidates(ctx, cutoff)
	if err != nil {
		return err
	}
	var combined error
	for _, f := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		claimed, err := s.repo.ClaimCleanup(ctx, f.ID, cutoff)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err == nil {
			err = s.removeObject(ctx, claimed)
		}
		if err != nil {
			combined = errors.Join(combined, fmt.Errorf("cleanup file %s: %w", f.ID, err))
		}
	}
	return combined
}

// RunCleanup runs the reconciliation worker until the server stops.
func (s *Service) RunCleanup(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.CleanupInterval)
	defer ticker.Stop()
	for {
		if err := s.Reconcile(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("file cleanup incomplete", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func unavailable(message string, cause error) error {
	return (&apperrors.AppError{Type: apperrors.TypeUnavailable, Message: message}).WithCause(cause)
}
