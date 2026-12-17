package notification

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/utils"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
)

// ChangePublisher is invoked only after the outer transaction commits.
type ChangePublisher interface {
	Change([]uuid.UUID, string, uuid.UUID)
}
type Service struct {
	repo      *Repository
	tx        database.TxManager
	cfg       config.NotificationConfig
	publisher ChangePublisher
	resolver  contract.RecipientResolver
	metrics   *Metrics
}

func NewService(repo *Repository, tx database.TxManager, cfg config.NotificationConfig, publisher ChangePublisher, resolver contract.RecipientResolver, metrics *Metrics) *Service {
	return &Service{repo: repo, tx: tx, cfg: cfg, publisher: publisher, resolver: resolver, metrics: metrics}
}
func appError(err error) error {
	if err == nil {
		return nil
	}
	var e *apperrors.AppError
	if errors.As(err, &e) {
		return err
	}
	if errors.Is(err, errNotFound) {
		return apperrors.NewNotFoundError("notification not found")
	}
	return apperrors.NewInternalError(err)
}
func (s *Service) changed(ctx context.Context, users []uuid.UUID, event string, id uuid.UUID) {
	ids := append([]uuid.UUID(nil), users...)
	database.AfterCommit(ctx, func() {
		if s.publisher != nil {
			s.publisher.Change(ids, event, id)
		}
	})
}
func (s *Service) audience(ctx context.Context, t contract.Target) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	var err error
	switch t.Type {
	case "user":
		ids = []uuid.UUID{t.UserID}
	case "users":
		ids = t.UserIDs
	case "all":
		ids, err = s.repo.allUsers(ctx, s.cfg.MaxBulkSize+1)
	default:
		if s.resolver == nil {
			return nil, apperrors.NewBadRequestError("this project has no group/role recipient resolver")
		}
		ids, err = s.resolver.Resolve(ctx, t)
	}
	if err != nil {
		return nil, appError(err)
	}
	ids, err = cleanIDs(ids, s.cfg.MaxBulkSize)
	if err != nil {
		return nil, err
	}
	active, err := s.repo.activeUsers(ctx, ids)
	if err != nil {
		return nil, appError(err)
	}
	if len(active) != len(ids) {
		return nil, apperrors.NewValidationError("some recipients are unavailable")
	}
	return active, nil
}

// Send atomically stores shared content and all recipients. Bulk/all are bounded,
// synchronous fan-out; there is no durable background broadcast job in this version.
func (s *Service) Send(ctx context.Context, input contract.SendInput) (uuid.UUID, error) {
	in, data, hash, err := normalize(input, s.cfg.MaxBulkSize)
	if err != nil {
		return uuid.Nil, err
	}
	var result uuid.UUID
	err = s.tx.WithinTx(ctx, func(txCtx context.Context) error {
		if in.IdempotencyKey != "" {
			old, e := s.repo.byKey(txCtx, in.IdempotencyKey)
			if e == nil {
				if old.RequestHash != hash {
					return apperrors.NewConflictError("idempotency key already used for different input")
				}
				result = old.ID
				return nil
			}
			if !errors.Is(e, errNotFound) {
				return e
			}
		}
		// Existing idempotent sends may be retried even after their content expires.
		if in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
			return apperrors.NewValidationError("expires_at must be in the future")
		}
		ids, e := s.audience(txCtx, in.Target)
		if e != nil {
			return e
		}
		id, e := utils.NewUUIDv7()
		if e != nil {
			return e
		}
		row, e := s.repo.insert(txCtx, stored{ID: id, Title: in.Title, Body: in.Body, Type: in.Type, Priority: in.Priority, Source: in.Source, Data: data, CreatedBy: in.CreatedBy, ExpiresAt: in.ExpiresAt, IdempotencyKey: optional(in.IdempotencyKey), RequestHash: hash})
		if errors.Is(e, errNotFound) && in.IdempotencyKey != "" {
			row, e = s.repo.byKey(txCtx, in.IdempotencyKey)
			if e != nil {
				return e
			}
			if row.RequestHash != hash {
				return apperrors.NewConflictError("idempotency key already used for different input")
			}
			result = row.ID
			return nil
		}
		if e != nil {
			return e
		}
		count, e := s.repo.insertRecipients(txCtx, row.ID, ids)
		if e != nil {
			return e
		}
		if count != int64(len(ids)) {
			return apperrors.NewConflictError("recipient availability changed; retry the operation")
		}
		result = row.ID
		s.changed(txCtx, ids, "notification.created", row.ID)
		database.AfterCommit(txCtx, func() { s.metrics.Created.Inc(); s.metrics.Recipients.Add(float64(count)) })
		return nil
	})
	if err != nil {
		s.metrics.Errors.WithLabelValues("send").Inc()
		return uuid.Nil, appError(err)
	}
	return result, nil
}
func (s *Service) List(ctx context.Context, user uuid.UUID, in ListRequest) (Page, error) {
	in, c, err := listInput(in, s.cfg)
	if err != nil {
		return Page{}, err
	}
	rows, err := s.repo.list(ctx, user, in, c)
	if err != nil {
		return Page{}, appError(err)
	}
	return buildPage(rows, in.Limit), nil
}
func buildPage(rows []stored, limit int) Page {
	p := Page{Items: make([]Response, 0, min(len(rows), limit)), HasMore: len(rows) > limit}
	if p.HasMore {
		rows = rows[:limit]
	}
	for _, row := range rows {
		p.Items = append(p.Items, responseOf(row))
	}
	if p.HasMore {
		last := rows[len(rows)-1]
		p.NextCursor = encodeCursor(last.ReceivedAt, last.RecipientID)
	}
	return p
}
func (s *Service) Get(ctx context.Context, user, id uuid.UUID) (Response, error) {
	row, err := s.repo.get(ctx, user, id)
	if err == nil && row.DeletedAt != nil {
		err = errNotFound
	}
	return responseOf(row), appError(err)
}
func (s *Service) UnreadCount(ctx context.Context, user uuid.UUID) (int64, error) {
	n, err := s.repo.count(ctx, user)
	return n, appError(err)
}
func (s *Service) SetRead(ctx context.Context, user, id uuid.UUID, read bool) error {
	return appError(s.tx.WithinTx(ctx, func(txCtx context.Context) error {
		row, err := s.repo.get(txCtx, user, id)
		if err != nil {
			return err
		}
		if row.DeletedAt != nil {
			return errNotFound
		}
		n, err := s.repo.read(txCtx, user, id, read)
		if err != nil {
			return err
		}
		if n > 0 {
			event := "notification.read"
			if !read {
				event = "notification.unread"
			}
			s.changed(txCtx, []uuid.UUID{user}, event, id)
		}
		return nil
	}))
}
func (s *Service) ReadMany(ctx context.Context, user uuid.UUID, ids []uuid.UUID, all bool) error {
	var err error
	if !all {
		ids, err = cleanIDs(ids, s.cfg.MaxBulkSize)
		if err != nil {
			return err
		}
	}
	return appError(s.tx.WithinTx(ctx, func(txCtx context.Context) error {
		if !all {
			n, err := s.repo.countOwned(txCtx, user, ids)
			if err != nil {
				return err
			}
			if n != int64(len(ids)) {
				return errNotFound
			}
		}
		n, err := s.repo.readMany(txCtx, user, ids, all)
		if err != nil {
			return err
		}
		if n > 0 {
			event := "notification.read"
			if all {
				event = "notification.read_all"
			}
			s.changed(txCtx, []uuid.UUID{user}, event, uuid.Nil)
		}
		return nil
	}))
}
func (s *Service) Delete(ctx context.Context, user, id uuid.UUID, all bool) error {
	return appError(s.tx.WithinTx(ctx, func(txCtx context.Context) error {
		if !all {
			if _, err := s.repo.get(txCtx, user, id); err != nil {
				return err
			}
		}
		n, err := s.repo.delete(txCtx, user, id, all)
		if err != nil {
			return err
		}
		if n > 0 {
			event := "notification.deleted"
			if all {
				event = "notification.deleted_all"
			}
			s.changed(txCtx, []uuid.UUID{user}, event, id)
		}
		return nil
	}))
}
func (s *Service) AdminList(ctx context.Context, in ListRequest) (Page, error) {
	in, c, err := listInput(in, s.cfg)
	if err != nil {
		return Page{}, err
	}
	rows, err := s.repo.adminList(ctx, in, c)
	return buildPage(rows, in.Limit), appError(err)
}
func (s *Service) AdminGet(ctx context.Context, id uuid.UUID) (Response, error) {
	row, err := s.repo.adminGet(ctx, id)
	return responseOf(row), appError(err)
}
func (s *Service) AdminRecipients(ctx context.Context, id uuid.UUID, in ListRequest) (RecipientPage, error) {
	in, c, err := listInput(in, s.cfg)
	if err != nil {
		return RecipientPage{}, err
	}
	if _, err = s.repo.adminGet(ctx, id); err != nil {
		return RecipientPage{}, appError(err)
	}
	rows, err := s.repo.recipients(ctx, id, in, c)
	if err != nil {
		return RecipientPage{}, appError(err)
	}
	p := RecipientPage{Items: rows, HasMore: len(rows) > in.Limit}
	if p.HasMore {
		p.Items = rows[:in.Limit]
		last := p.Items[len(p.Items)-1]
		p.NextCursor = encodeCursor(last.CreatedAt, last.cursorID)
	}
	return p, nil
}
func (s *Service) AccountActive(ctx context.Context, user uuid.UUID) (bool, error) {
	return s.repo.active(ctx, user)
}

// RunRetention is opt-in. Removing old shared content cascades its inbox rows.
func (s *Service) RunRetention(ctx context.Context) {
	if s.cfg.RetentionDays == 0 {
		<-ctx.Done()
		return
	}
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err := s.repo.purge(bounded, time.Now().Add(-time.Duration(s.cfg.RetentionDays)*24*time.Hour))
		cancel()
		if err != nil && ctx.Err() == nil {
			s.metrics.Errors.WithLabelValues("retention").Inc()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
