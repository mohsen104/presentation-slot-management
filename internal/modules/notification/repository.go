package notification

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
)

var errNotFound = errors.New("notification not found")

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }
func (r *Repository) q(ctx context.Context) *sqlc.Queries {
	return sqlc.New(database.Executor(ctx, r.pool))
}
func dbErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	return err
}
func pgTime(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}
func nullableTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}
func pgID(v *uuid.UUID) pgtype.UUID {
	if v == nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: *v, Valid: true}
}
func optional(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
func content(n sqlc.Notification) stored {
	var creator *uuid.UUID
	if n.CreatedBy.Valid {
		v := uuid.UUID(n.CreatedBy.Bytes)
		creator = &v
	}
	return stored{ID: n.ID, Title: n.Title, Body: n.Body, Type: n.Type, Priority: n.Priority, Data: n.Data, Source: n.Source, CreatedBy: creator, CreatedAt: n.CreatedAt.Time, ExpiresAt: nullableTime(n.ExpiresAt), IdempotencyKey: n.IdempotencyKey, RequestHash: n.RequestHash}
}
func (r *Repository) insert(ctx context.Context, n stored) (stored, error) {
	row, err := r.q(ctx).InsertNotification(ctx, sqlc.InsertNotificationParams{ID: n.ID, Title: n.Title, Body: n.Body, Type: n.Type, Priority: n.Priority, Data: n.Data, Source: n.Source, CreatedBy: pgID(n.CreatedBy), ExpiresAt: pgTime(n.ExpiresAt), IdempotencyKey: n.IdempotencyKey, RequestHash: n.RequestHash})
	return content(row), dbErr(err)
}
func (r *Repository) byKey(ctx context.Context, key string) (stored, error) {
	row, err := r.q(ctx).NotificationByKey(ctx, &key)
	return content(row), dbErr(err)
}
func (r *Repository) insertRecipients(ctx context.Context, id uuid.UUID, ids []uuid.UUID) (int64, error) {
	return r.q(ctx).InsertNotificationRecipients(ctx, sqlc.InsertNotificationRecipientsParams{NotificationID: id, UserIds: ids})
}
func (r *Repository) activeUsers(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	return r.q(ctx).ActiveNotificationUsers(ctx, ids)
}
func (r *Repository) allUsers(ctx context.Context, limit int) ([]uuid.UUID, error) {
	return r.q(ctx).AllActiveNotificationUsers(ctx, int32(limit))
}
func (r *Repository) active(ctx context.Context, id uuid.UUID) (bool, error) {
	return r.q(ctx).NotificationAccountActive(ctx, id)
}
func (r *Repository) get(ctx context.Context, uid, id uuid.UUID) (stored, error) {
	row, err := r.q(ctx).GetInboxNotification(ctx, sqlc.GetInboxNotificationParams{ID: id, UserID: uid})
	return inboxGet(row), dbErr(err)
}
func (r *Repository) count(ctx context.Context, uid uuid.UUID) (int64, error) {
	return r.q(ctx).CountUnreadNotifications(ctx, uid)
}
func (r *Repository) list(ctx context.Context, uid uuid.UUID, in ListRequest, c cursor) ([]stored, error) {
	rows, err := r.q(ctx).ListInbox(ctx, sqlc.ListInboxParams{UserID: uid, Unread: in.Unread, Type: optional(in.Type), Source: optional(in.Source), BeforeTime: pgTime(c.Time), BeforeID: pgID(c.ID), PageLimit: int32(in.Limit + 1)})
	out := make([]stored, 0, len(rows))
	for _, row := range rows {
		out = append(out, inboxList(row))
	}
	return out, err
}
func (r *Repository) read(ctx context.Context, uid, id uuid.UUID, read bool) (int64, error) {
	return r.q(ctx).SetNotificationRead(ctx, sqlc.SetNotificationReadParams{Read: read, UserID: uid, NotificationID: id})
}
func (r *Repository) readMany(ctx context.Context, uid uuid.UUID, ids []uuid.UUID, all bool) (int64, error) {
	return r.q(ctx).MarkNotificationsRead(ctx, sqlc.MarkNotificationsReadParams{UserID: uid, All: all, NotificationIds: ids})
}
func (r *Repository) countOwned(ctx context.Context, uid uuid.UUID, ids []uuid.UUID) (int64, error) {
	return r.q(ctx).CountOwnedNotifications(ctx, sqlc.CountOwnedNotificationsParams{UserID: uid, Column2: ids})
}
func (r *Repository) delete(ctx context.Context, uid, id uuid.UUID, all bool) (int64, error) {
	return r.q(ctx).DeleteInboxNotifications(ctx, sqlc.DeleteInboxNotificationsParams{UserID: uid, NotificationID: id, All: all})
}
func (r *Repository) adminGet(ctx context.Context, id uuid.UUID) (stored, error) {
	row, err := r.q(ctx).NotificationByID(ctx, id)
	return content(row), dbErr(err)
}
func (r *Repository) adminList(ctx context.Context, in ListRequest, c cursor) ([]stored, error) {
	rows, err := r.q(ctx).ListSentNotifications(ctx, sqlc.ListSentNotificationsParams{BeforeTime: pgTime(c.Time), BeforeID: pgID(c.ID), PageLimit: int32(in.Limit + 1)})
	out := make([]stored, 0, len(rows))
	for _, row := range rows {
		n := content(row)
		n.ReceivedAt = n.CreatedAt
		n.RecipientID = n.ID
		out = append(out, n)
	}
	return out, err
}
func (r *Repository) recipients(ctx context.Context, id uuid.UUID, in ListRequest, c cursor) ([]RecipientResponse, error) {
	rows, err := r.q(ctx).ListNotificationRecipients(ctx, sqlc.ListNotificationRecipientsParams{NotificationID: id, BeforeTime: pgTime(c.Time), BeforeID: pgID(c.ID), PageLimit: int32(in.Limit + 1)})
	out := make([]RecipientResponse, 0, len(rows))
	for _, v := range rows {
		out = append(out, RecipientResponse{UserID: v.UserID, ReadAt: nullableTime(v.ReadAt), DeletedAt: nullableTime(v.DeletedAt), CreatedAt: v.CreatedAt.Time, cursorID: v.ID})
	}
	return out, err
}
func (r *Repository) purge(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.q(ctx).PurgeOldNotifications(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
}
func inboxList(row sqlc.ListInboxRow) stored {
	n := content(sqlc.Notification{ID: row.ID, Title: row.Title, Body: row.Body, Type: row.Type, Priority: row.Priority, Data: row.Data, Source: row.Source, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, IdempotencyKey: row.IdempotencyKey, RequestHash: row.RequestHash})
	n.RecipientID = row.RecipientID
	n.ReceivedAt = row.ReceivedAt.Time
	n.ReadAt = nullableTime(row.ReadAt)
	n.DeletedAt = nullableTime(row.DeletedAt)
	return n
}
func inboxGet(row sqlc.GetInboxNotificationRow) stored {
	n := content(sqlc.Notification{ID: row.ID, Title: row.Title, Body: row.Body, Type: row.Type, Priority: row.Priority, Data: row.Data, Source: row.Source, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, IdempotencyKey: row.IdempotencyKey, RequestHash: row.RequestHash})
	n.RecipientID = row.RecipientID
	n.ReceivedAt = row.ReceivedAt.Time
	n.ReadAt = nullableTime(row.ReadAt)
	n.DeletedAt = nullableTime(row.DeletedAt)
	return n
}
