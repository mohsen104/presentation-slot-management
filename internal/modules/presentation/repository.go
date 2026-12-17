package presentation

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	"github.com/yourorg/presentation-slot-management/internal/platform/database/sqlc"
)

type repository struct{ pool *pgxpool.Pool }

func (r repository) db(ctx context.Context) database.DBTX { return database.Executor(ctx, r.pool) }

func (r repository) organizer(ctx context.Context, user uuid.UUID) (bool, error) {
	return sqlc.New(r.db(ctx)).IsPresentationOrganizer(ctx, user)
}

// SetOrganizer is used by the operator CLI. Only active accounts can be granted access.
func SetOrganizer(ctx context.Context, pool *pgxpool.Pool, email string, grant bool) (bool, error) {
	q := sqlc.New(pool)
	if grant {
		n, err := q.GrantPresentationOrganizer(ctx, email)
		return n > 0, err
	}
	n, err := q.RevokePresentationOrganizer(ctx, email)
	return n > 0, err
}

const roundFields = "id, organizer_id, title, timezone, booking_opens_at, booking_closes_at, cancellation_deadline, reschedule_deadline, status"

func scanRound(row pgx.Row) (v Round, err error) {
	err = row.Scan(&v.ID, &v.OrganizerID, &v.Title, &v.Timezone, &v.BookingOpensAt, &v.BookingClosesAt, &v.CancellationDeadline, &v.RescheduleDeadline, &v.Status)
	return
}

func (r repository) round(ctx context.Context, id uuid.UUID, lock bool) (Round, error) {
	query := "SELECT " + roundFields + " FROM presentation_rounds WHERE id=$1"
	if lock {
		query += " FOR UPDATE"
	}
	return scanRound(r.db(ctx).QueryRow(ctx, query, id))
}

func (r repository) rounds(ctx context.Context, user uuid.UUID, p Page) ([]Round, error) {
	return list(ctx, r.db(ctx), scanRound, "SELECT "+roundFields+" FROM presentation_rounds WHERE status='published' OR organizer_id=$1 ORDER BY created_at DESC,id LIMIT $2 OFFSET $3", user, p.Limit, p.Offset)
}

func (r repository) createRound(ctx context.Context, user uuid.UUID, v RoundInput) (Round, error) {
	return scanRound(r.db(ctx).QueryRow(ctx, `INSERT INTO presentation_rounds(id,organizer_id,title,timezone,booking_opens_at,booking_closes_at,cancellation_deadline,reschedule_deadline)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+roundFields, uuid.New(), user, v.Title, v.Timezone, v.BookingOpensAt, v.BookingClosesAt, v.CancellationDeadline, v.RescheduleDeadline))
}

func (r repository) updateRound(ctx context.Context, v Round) (Round, error) {
	return scanRound(r.db(ctx).QueryRow(ctx, `UPDATE presentation_rounds SET title=$2,timezone=$3,booking_opens_at=$4,booking_closes_at=$5,
        cancellation_deadline=$6,reschedule_deadline=$7,status=$8 WHERE id=$1 RETURNING `+roundFields, v.ID, v.Title, v.Timezone, v.BookingOpensAt, v.BookingClosesAt, v.CancellationDeadline, v.RescheduleDeadline, v.Status))
}

func scanRoom(row pgx.Row) (v Room, err error) {
	err = row.Scan(&v.ID, &v.Name, &v.Location)
	return
}

func (r repository) createRoom(ctx context.Context, v RoomInput) (Room, error) {
	return scanRoom(r.db(ctx).QueryRow(ctx, "INSERT INTO presentation_rooms(id,name,location) VALUES($1,$2,$3) RETURNING id,name,location", uuid.New(), v.Name, v.Location))
}

func (r repository) rooms(ctx context.Context, p Page) ([]Room, error) {
	return list(ctx, r.db(ctx), scanRoom, "SELECT id,name,location FROM presentation_rooms ORDER BY lower(name),id LIMIT $1 OFFSET $2", p.Limit, p.Offset)
}

const slotFields = "id, round_id, room_id, starts_at, ends_at, cancelled_at"
const slotUnoccupied = `NOT EXISTS (SELECT 1 FROM presentation_bookings b WHERE b.slot_id=presentation_slots.id AND b.cancelled_at IS NULL)
 AND NOT EXISTS (SELECT 1 FROM presentation_waitlist_entries w WHERE w.slot_id=presentation_slots.id AND w.status='waiting')`

func scanSlot(row pgx.Row) (v Slot, err error) {
	err = row.Scan(&v.ID, &v.RoundID, &v.RoomID, &v.StartsAt, &v.EndsAt, &v.CancelledAt, &v.Available)
	return
}

func (r repository) slot(ctx context.Context, id uuid.UUID) (Slot, error) {
	return scanSlot(r.db(ctx).QueryRow(ctx, "SELECT "+slotFields+", ("+slotUnoccupied+") FROM presentation_slots WHERE id=$1", id))
}

func (r repository) slots(ctx context.Context, round uuid.UUID, p Page) ([]Slot, error) {
	return list(ctx, r.db(ctx), scanSlot, "SELECT "+slotFields+",(cancelled_at IS NULL AND starts_at>now() AND "+slotUnoccupied+") FROM presentation_slots WHERE round_id=$1 ORDER BY starts_at,id LIMIT $2 OFFSET $3", round, p.Limit, p.Offset)
}

func (r repository) createSlot(ctx context.Context, round uuid.UUID, v SlotInput) (Slot, error) {
	return scanSlot(r.db(ctx).QueryRow(ctx, "INSERT INTO presentation_slots(id,round_id,room_id,starts_at,ends_at) VALUES($1,$2,$3,$4,$5) RETURNING "+slotFields+",true", uuid.New(), round, v.RoomID, v.StartsAt, v.EndsAt))
}

func (r repository) updateSlot(ctx context.Context, v Slot) (Slot, error) {
	return scanSlot(r.db(ctx).QueryRow(ctx, "UPDATE presentation_slots SET room_id=$2,starts_at=$3,ends_at=$4 WHERE id=$1 RETURNING "+slotFields+",true", v.ID, v.RoomID, v.StartsAt, v.EndsAt))
}

func (r repository) cancelSlot(ctx context.Context, id uuid.UUID, reason string) error {
	_, err := r.db(ctx).Exec(ctx, "UPDATE presentation_slots SET cancelled_at=now(), cancellation_reason=$2 WHERE id=$1", id, reason)
	return err
}

func (r repository) earliestSlot(ctx context.Context, round uuid.UUID) (*time.Time, error) {
	var start *time.Time
	err := r.db(ctx).QueryRow(ctx, "SELECT min(starts_at) FROM presentation_slots WHERE round_id=$1 AND cancelled_at IS NULL", round).Scan(&start)
	return start, err
}

const bookingFields = "id,round_id,slot_id,user_id,created_at,updated_at,cancelled_at,cancellation_reason"

func scanBooking(row pgx.Row) (v Booking, err error) {
	err = row.Scan(&v.ID, &v.RoundID, &v.SlotID, &v.UserID, &v.CreatedAt, &v.UpdatedAt, &v.CancelledAt, &v.CancellationReason)
	return
}

func (r repository) booking(ctx context.Context, id uuid.UUID) (Booking, error) {
	return scanBooking(r.db(ctx).QueryRow(ctx, "SELECT "+bookingFields+" FROM presentation_bookings WHERE id=$1", id))
}

func (r repository) activeBooking(ctx context.Context, round, user uuid.UUID) (Booking, error) {
	return scanBooking(r.db(ctx).QueryRow(ctx, "SELECT "+bookingFields+" FROM presentation_bookings WHERE round_id=$1 AND user_id=$2 AND cancelled_at IS NULL", round, user))
}

func (r repository) occupant(ctx context.Context, slot uuid.UUID) (Booking, error) {
	return scanBooking(r.db(ctx).QueryRow(ctx, "SELECT "+bookingFields+" FROM presentation_bookings WHERE slot_id=$1 AND cancelled_at IS NULL", slot))
}

func (r repository) bookings(ctx context.Context, id uuid.UUID, byRound bool, p Page) ([]Booking, error) {
	field := "user_id"
	if byRound {
		field = "round_id"
	}
	return list(ctx, r.db(ctx), scanBooking, "SELECT "+bookingFields+" FROM presentation_bookings WHERE "+field+"=$1 ORDER BY created_at DESC,id LIMIT $2 OFFSET $3", id, p.Limit, p.Offset)
}

func (r repository) book(ctx context.Context, slot Slot, user uuid.UUID) (Booking, error) {
	return scanBooking(r.db(ctx).QueryRow(ctx, "INSERT INTO presentation_bookings(id,round_id,slot_id,user_id) VALUES($1,$2,$3,$4) RETURNING "+bookingFields, uuid.New(), slot.RoundID, slot.ID, user))
}

func (r repository) move(ctx context.Context, booking, slot uuid.UUID) (Booking, error) {
	return scanBooking(r.db(ctx).QueryRow(ctx, "UPDATE presentation_bookings SET slot_id=$2,updated_at=now() WHERE id=$1 RETURNING "+bookingFields, booking, slot))
}

func (r repository) cancel(ctx context.Context, id uuid.UUID, reason string) (Booking, error) {
	return scanBooking(r.db(ctx).QueryRow(ctx, "UPDATE presentation_bookings SET cancelled_at=now(),updated_at=now(),cancellation_reason=$2 WHERE id=$1 RETURNING "+bookingFields, id, reason))
}

const waitFields = "id,round_id,slot_id,user_id,source_booking_id,source_slot_id,status,created_at,resolved_at"
const waitPosition = `CASE WHEN status='waiting' THEN (SELECT count(*) FROM presentation_waitlist_entries q
 WHERE q.slot_id=presentation_waitlist_entries.slot_id AND q.status='waiting' AND q.queue_order<=presentation_waitlist_entries.queue_order) ELSE 0 END`

func scanWait(row pgx.Row) (v WaitEntry, err error) {
	err = row.Scan(&v.ID, &v.RoundID, &v.SlotID, &v.UserID, &v.SourceBookingID, &v.SourceSlotID, &v.Status, &v.CreatedAt, &v.ResolvedAt, &v.Position)
	return
}

func (r repository) enqueue(ctx context.Context, slot Slot, user uuid.UUID, source, sourceSlot *uuid.UUID) (WaitEntry, error) {
	var id uuid.UUID
	err := r.db(ctx).QueryRow(ctx, `INSERT INTO presentation_waitlist_entries(id,round_id,slot_id,user_id,source_booking_id,source_slot_id)
        VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, uuid.New(), slot.RoundID, slot.ID, user, source, sourceSlot).Scan(&id)
	if err != nil {
		return WaitEntry{}, err
	}
	return r.wait(ctx, id)
}

func (r repository) wait(ctx context.Context, id uuid.UUID) (WaitEntry, error) {
	return scanWait(r.db(ctx).QueryRow(ctx, "SELECT "+waitFields+","+waitPosition+" FROM presentation_waitlist_entries WHERE id=$1", id))
}

func (r repository) next(ctx context.Context, slot uuid.UUID) (WaitEntry, error) {
	return scanWait(r.db(ctx).QueryRow(ctx, "SELECT "+waitFields+",1::bigint FROM presentation_waitlist_entries WHERE slot_id=$1 AND status='waiting' ORDER BY queue_order LIMIT 1", slot))
}

func (r repository) finishWait(ctx context.Context, id uuid.UUID, status string) error {
	_, err := r.db(ctx).Exec(ctx, "UPDATE presentation_waitlist_entries SET status=$2,resolved_at=now() WHERE id=$1", id, status)
	return err
}

func (r repository) withdrawOther(ctx context.Context, round, user uuid.UUID) error {
	_, err := r.db(ctx).Exec(ctx, "UPDATE presentation_waitlist_entries SET status='withdrawn',resolved_at=now() WHERE round_id=$1 AND user_id=$2 AND status='waiting'", round, user)
	return err
}

func (r repository) cancelWaitlist(ctx context.Context, slot uuid.UUID) ([]uuid.UUID, error) {
	return list(ctx, r.db(ctx), func(row pgx.Row) (id uuid.UUID, err error) { err = row.Scan(&id); return },
		"UPDATE presentation_waitlist_entries SET status='cancelled',resolved_at=now() WHERE slot_id=$1 AND status='waiting' RETURNING user_id", slot)
}

func (r repository) waits(ctx context.Context, id uuid.UUID, bySlot bool, p Page) ([]WaitEntry, error) {
	field, order := "user_id", "queue_order DESC"
	if bySlot {
		field, order = "slot_id", "queue_order"
	}
	return list(ctx, r.db(ctx), scanWait, "SELECT "+waitFields+","+waitPosition+" FROM presentation_waitlist_entries WHERE "+field+"=$1 ORDER BY "+order+" LIMIT $2 OFFSET $3", id, p.Limit, p.Offset)
}

func (r repository) activeUser(ctx context.Context, id uuid.UUID) (bool, error) {
	var active uuid.UUID
	err := r.db(ctx).QueryRow(ctx, "SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL FOR SHARE", id).Scan(&active)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

func (r repository) audit(ctx context.Context, round uuid.UUID, e Event) (time.Time, error) {
	var created time.Time
	err := r.db(ctx).QueryRow(ctx, `INSERT INTO presentation_booking_events(id,round_id,booking_id,actor_id,user_id,slot_id,previous_slot_id,event_type,reason)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING created_at`, e.ID, round, e.BookingID, e.ActorID, e.UserID, e.SlotID, e.PreviousSlotID, e.Type, e.Reason).Scan(&created)
	return created, err
}

func (r repository) events(ctx context.Context, round uuid.UUID, p Page) ([]Event, error) {
	return list(ctx, r.db(ctx), func(row pgx.Row) (v Event, err error) {
		err = row.Scan(&v.ID, &v.BookingID, &v.ActorID, &v.UserID, &v.SlotID, &v.PreviousSlotID, &v.Type, &v.Reason, &v.CreatedAt)
		return
	}, `SELECT id,booking_id,actor_id,user_id,slot_id,previous_slot_id,event_type,reason,created_at
    FROM presentation_booking_events WHERE round_id=$1 ORDER BY created_at DESC,id LIMIT $2 OFFSET $3`, round, p.Limit, p.Offset)
}

func (r repository) replay(ctx context.Context, user uuid.UUID, key string) (fingerprint string, body json.RawMessage, err error) {
	// All idempotent operations take this lock before acquiring their round lock.
	if _, err = r.db(ctx).Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 684329))", user.String()+":"+key); err != nil {
		return
	}
	err = r.db(ctx).QueryRow(ctx, "SELECT fingerprint,response FROM presentation_idempotency WHERE user_id=$1 AND key=$2", user, key).Scan(&fingerprint, &body)
	return
}

func (r repository) remember(ctx context.Context, user uuid.UUID, key, fingerprint string, body json.RawMessage) error {
	_, err := r.db(ctx).Exec(ctx, "INSERT INTO presentation_idempotency(user_id,key,fingerprint,response) VALUES($1,$2,$3,$4)", user, key, fingerprint, body)
	return err
}

func list[T any](ctx context.Context, db database.DBTX, scan func(pgx.Row) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make([]T, 0)
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}
