package presentation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	notification "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	app "github.com/yourorg/presentation-slot-management/pkg/errors"
)

type Page struct{ Limit, Offset int }

type Service struct {
	repo          repository
	tx            database.TxManager
	notifications notification.Sender
	metrics       *Metrics
	fanout        int
	now           func() time.Time
}

func NewService(pool *pgxpool.Pool, tx database.TxManager, sender notification.Sender, metrics *Metrics, fanout int) *Service {
	return &Service{repo: repository{pool}, tx: tx, notifications: sender, metrics: metrics, fanout: max(1, fanout), now: time.Now}
}

func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return app.NewNotFoundError("presentation resource not found")
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23P01":
			return app.NewConflictError("the room already has an overlapping slot")
		case "23505":
			return app.NewConflictError("a conflicting reservation, waitlist entry or room already exists")
		case "23503":
			return app.NewBadRequestError("a referenced presentation resource does not exist")
		case "40P01", "40001":
			return app.NewConflictError("concurrent change; retry the request")
		}
	}
	return err
}

func (s *Service) write(ctx context.Context, f func(context.Context) error) error {
	return translate(s.tx.WithinTx(ctx, f))
}

func (s *Service) requireOrganizer(ctx context.Context, user uuid.UUID) error {
	ok, err := s.repo.organizer(ctx, user)
	if err != nil {
		return err
	}
	if !ok {
		return app.NewForbiddenError("presentation organizer access required")
	}
	return nil
}

func (s *Service) ownedRound(ctx context.Context, user, id uuid.UUID, lock bool) (Round, error) {
	if err := s.requireOrganizer(ctx, user); err != nil {
		return Round{}, err
	}
	round, err := s.repo.round(ctx, id, lock)
	if err != nil {
		return Round{}, err
	}
	if round.OrganizerID != user {
		return Round{}, pgx.ErrNoRows
	}
	return round, nil
}

func (s *Service) visibleRound(ctx context.Context, user, id uuid.UUID) (Round, error) {
	round, err := s.repo.round(ctx, id, false)
	if err == nil && round.Status != "published" && round.OrganizerID != user {
		return Round{}, pgx.ErrNoRows
	}
	return round, err
}

func validText(v string, max int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) <= max && !strings.ContainsRune(v, 0)
}

func validateRound(v *RoundInput) error {
	v.Title = strings.TrimSpace(v.Title)
	if v.Title == "" || !validText(v.Title, 200) || !validText(v.Timezone, 100) || v.Timezone == "" || v.Timezone == "Local" {
		return app.NewBadRequestError("title and IANA timezone are required")
	}
	if _, err := time.LoadLocation(v.Timezone); err != nil {
		return app.NewBadRequestError("invalid IANA timezone")
	}
	if v.BookingOpensAt.IsZero() || !v.BookingOpensAt.Before(v.BookingClosesAt) ||
		v.CancellationDeadline.Before(v.BookingOpensAt) || v.RescheduleDeadline.Before(v.BookingOpensAt) {
		return app.NewBadRequestError("invalid booking window or deadlines")
	}
	return nil
}

func (s *Service) createRound(ctx context.Context, user uuid.UUID, v RoundInput) (Round, error) {
	if err := s.requireOrganizer(ctx, user); err != nil {
		return Round{}, err
	}
	if err := validateRound(&v); err != nil {
		return Round{}, err
	}
	return s.repo.createRound(ctx, user, v)
}

func (s *Service) editRound(ctx context.Context, user, id uuid.UUID, v RoundPatch) (result Round, err error) {
	err = s.write(ctx, func(ctx context.Context) error {
		round, err := s.ownedRound(ctx, user, id, true)
		if err != nil {
			return err
		}
		apply(&round.Title, v.Title)
		apply(&round.Timezone, v.Timezone)
		apply(&round.BookingOpensAt, v.BookingOpensAt)
		apply(&round.BookingClosesAt, v.BookingClosesAt)
		apply(&round.CancellationDeadline, v.CancellationDeadline)
		apply(&round.RescheduleDeadline, v.RescheduleDeadline)
		if err = validateRound(&round.RoundInput); err != nil {
			return err
		}
		start, err := s.repo.earliestSlot(ctx, id)
		if err != nil {
			return err
		}
		if start != nil {
			if err = validateDeadlines(round, *start); err != nil {
				return err
			}
		}
		result, err = s.repo.updateRound(ctx, round)
		return err
	})
	return
}

func apply[T any](dest *T, value *T) {
	if value != nil {
		*dest = *value
	}
}

func validateDeadlines(round Round, start time.Time) error {
	if start.Before(round.BookingClosesAt) || start.Before(round.CancellationDeadline) || start.Before(round.RescheduleDeadline) {
		return app.NewBadRequestError("booking close and change deadlines must be at or before the first slot")
	}
	return nil
}

func (s *Service) publish(ctx context.Context, user, id uuid.UUID) (result Round, err error) {
	err = s.write(ctx, func(ctx context.Context) error {
		round, err := s.ownedRound(ctx, user, id, true)
		if err != nil {
			return err
		}
		if round.Status == "published" {
			result = round
			return nil
		}
		start, err := s.repo.earliestSlot(ctx, id)
		if err != nil {
			return err
		}
		if start == nil || !start.After(s.now()) || !round.BookingClosesAt.After(s.now()) {
			return app.NewConflictError("publication requires a future slot and a booking window that has not closed")
		}
		round.Status = "published"
		result, err = s.repo.updateRound(ctx, round)
		return err
	})
	return
}

func (s *Service) createRoom(ctx context.Context, user uuid.UUID, v RoomInput) (Room, error) {
	if err := s.requireOrganizer(ctx, user); err != nil {
		return Room{}, err
	}
	v.Name, v.Location = strings.TrimSpace(v.Name), strings.TrimSpace(v.Location)
	if v.Name == "" || !validText(v.Name, 120) || !validText(v.Location, 200) {
		return Room{}, app.NewBadRequestError("invalid room name or location")
	}
	return s.repo.createRoom(ctx, v)
}

func (s *Service) validSlot(round Round, v SlotInput) error {
	if v.RoomID == uuid.Nil || !v.StartsAt.After(s.now()) || !v.EndsAt.After(v.StartsAt) || v.EndsAt.Sub(v.StartsAt) > 24*time.Hour {
		return app.NewBadRequestError("a room and future slot of at most 24 hours are required")
	}
	return validateDeadlines(round, v.StartsAt)
}

func (s *Service) createSlots(ctx context.Context, user, id uuid.UUID, inputs []SlotInput) (result []Slot, err error) {
	err = s.write(ctx, func(ctx context.Context) error {
		round, err := s.ownedRound(ctx, user, id, true)
		if err != nil {
			return err
		}
		if err = s.activeActor(ctx, user); err != nil {
			return err
		}
		var count int
		if err = s.repo.db(ctx).QueryRow(ctx, "SELECT count(*) FROM presentation_slots WHERE round_id=$1 AND cancelled_at IS NULL", id).Scan(&count); err != nil {
			return err
		}
		if count+len(inputs) > 250 {
			return app.NewConflictError("a round may have at most 250 non-cancelled slots")
		}
		for _, in := range inputs {
			if err = s.validSlot(round, in); err != nil {
				return err
			}
			slot, err := s.repo.createSlot(ctx, id, in)
			if err != nil {
				return err
			}
			result = append(result, slot)
		}
		return nil
	})
	return
}

func (s *Service) generate(ctx context.Context, user, id uuid.UUID, v GenerateInput) ([]Slot, error) {
	if v.DurationMinutes < 1 || v.DurationMinutes > 1440 {
		return nil, app.NewBadRequestError("duration_minutes must be between 1 and 1440")
	}
	step := time.Duration(v.DurationMinutes) * time.Minute
	duration := v.EndsAt.Sub(v.StartsAt)
	if duration < step || duration%step != 0 || duration/step > 100 {
		return nil, app.NewBadRequestError("the range must divide into 1 to 100 whole slots")
	}
	slots := make([]SlotInput, 0, int(duration/step))
	for start := v.StartsAt; start.Before(v.EndsAt); start = start.Add(step) {
		slots = append(slots, SlotInput{RoomID: v.RoomID, StartsAt: start, EndsAt: start.Add(step)})
	}
	return s.createSlots(ctx, user, id, slots)
}

func (s *Service) editSlot(ctx context.Context, user, id uuid.UUID, v SlotPatch) (result Slot, err error) {
	err = s.write(ctx, func(ctx context.Context) error {
		round, slot, err := s.lockSlot(ctx, id)
		if err != nil {
			return err
		}
		if _, err = s.ownedRound(ctx, user, round.ID, false); err != nil {
			return err
		}
		if slot.CancelledAt != nil || !slot.Available || !slot.StartsAt.After(s.now()) {
			return app.NewConflictError("only future slots without reservations or waitlist entries can be edited")
		}
		apply(&slot.RoomID, v.RoomID)
		apply(&slot.StartsAt, v.StartsAt)
		apply(&slot.EndsAt, v.EndsAt)
		if err = s.validSlot(round, slot.SlotInput); err != nil {
			return err
		}
		result, err = s.repo.updateSlot(ctx, slot)
		return err
	})
	return
}

// The round row serializes all schedule, booking and queue writes for that round.
// Read mutable booking/slot state again after locking it.
func (s *Service) lockSlot(ctx context.Context, id uuid.UUID) (Round, Slot, error) {
	slot, err := s.repo.slot(ctx, id)
	if err != nil {
		return Round{}, Slot{}, err
	}
	round, err := s.repo.round(ctx, slot.RoundID, true)
	if err != nil {
		return Round{}, Slot{}, err
	}
	slot, err = s.repo.slot(ctx, id)
	return round, slot, err
}

func (s *Service) lockBooking(ctx context.Context, user, id uuid.UUID) (Round, Booking, error) {
	booking, err := s.repo.booking(ctx, id)
	if err != nil {
		return Round{}, Booking{}, err
	}
	if booking.UserID != user {
		return Round{}, Booking{}, pgx.ErrNoRows
	}
	round, err := s.repo.round(ctx, booking.RoundID, true)
	if err != nil {
		return Round{}, Booking{}, err
	}
	booking, err = s.repo.booking(ctx, id)
	return round, booking, err
}

func (s *Service) bookingWindow(round Round, slot Slot) error {
	if round.Status != "published" {
		return pgx.ErrNoRows
	}
	now := s.now()
	if now.Before(round.BookingOpensAt) || !now.Before(round.BookingClosesAt) || slot.CancelledAt != nil || !now.Before(slot.StartsAt) {
		return app.NewConflictError("slot is not open for booking")
	}
	return nil
}

func (s *Service) bookingWrite(ctx context.Context, user uuid.UUID, key, fingerprint string, f func(context.Context) (Booking, error)) (result Booking, err error) {
	if key != "" {
		if len(key) > 128 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			return Booking{}, app.NewBadRequestError("invalid Idempotency-Key")
		}
	}
	err = s.write(ctx, func(ctx context.Context) error {
		if key != "" {
			previous, body, err := s.repo.replay(ctx, user, key)
			switch {
			case err == nil:
				if previous != fingerprint {
					return app.NewConflictError("Idempotency-Key was already used for a different request")
				}
				return json.Unmarshal(body, &result)
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		var err error
		result, err = f(ctx)
		if err != nil || key == "" {
			return err
		}
		body, err := json.Marshal(result)
		if err != nil {
			return err
		}
		return s.repo.remember(ctx, user, key, fingerprint, body)
	})
	return
}

func (s *Service) activeActor(ctx context.Context, user uuid.UUID) error {
	active, err := s.repo.activeUser(ctx, user)
	if err != nil {
		return err
	}
	if !active {
		return app.NewUnauthorizedError("active account required")
	}
	return nil
}

func (s *Service) reserve(ctx context.Context, user, id uuid.UUID, key string) (Booking, error) {
	return s.bookingWrite(ctx, user, key, "reserve:"+id.String(), func(ctx context.Context) (Booking, error) {
		round, slot, err := s.lockSlot(ctx, id)
		if err != nil {
			return Booking{}, err
		}
		if err = s.activeActor(ctx, user); err != nil {
			return Booking{}, err
		}
		if err = s.bookingWindow(round, slot); err != nil {
			return Booking{}, err
		}
		if !slot.Available {
			return Booking{}, app.NewConflictError("slot is occupied or reserved for its waitlist")
		}
		booking, err := s.repo.book(ctx, slot, user)
		if err != nil {
			return Booking{}, err
		}
		if err = s.repo.withdrawOther(ctx, round.ID, user); err != nil {
			return Booking{}, err
		}
		return booking, s.recordBooking(ctx, booking, &user, nil, "booked", nil)
	})
}

func (s *Service) reschedule(ctx context.Context, user, id, dest uuid.UUID, key string) (Booking, error) {
	return s.bookingWrite(ctx, user, key, "move:"+id.String()+":"+dest.String(), func(ctx context.Context) (Booking, error) {
		round, booking, err := s.lockBooking(ctx, user, id)
		if err != nil {
			return Booking{}, err
		}
		if err = s.activeActor(ctx, user); err != nil {
			return Booking{}, err
		}
		if booking.CancelledAt != nil || !s.now().Before(round.RescheduleDeadline) {
			return Booking{}, app.NewConflictError("booking cannot be rescheduled after its deadline or cancellation")
		}
		slot, err := s.repo.slot(ctx, dest)
		if err != nil {
			return Booking{}, err
		}
		if slot.RoundID != round.ID {
			return Booking{}, pgx.ErrNoRows
		}
		if slot.CancelledAt != nil || !s.now().Before(slot.StartsAt) {
			return Booking{}, app.NewConflictError("destination slot is no longer available")
		}
		if !slot.Available {
			return Booking{}, app.NewConflictError("destination is occupied or reserved for its waitlist")
		}
		moved, err := s.repo.move(ctx, id, dest)
		if err != nil {
			return Booking{}, err
		}
		if err = s.repo.withdrawOther(ctx, round.ID, user); err != nil {
			return Booking{}, err
		}
		if err = s.recordBooking(ctx, moved, &user, &booking.SlotID, "rescheduled", nil); err != nil {
			return Booking{}, err
		}
		return moved, s.promote(ctx, round, booking.SlotID)
	})
}

func (s *Service) cancelBooking(ctx context.Context, user, id uuid.UUID) (result Booking, err error) {
	err = s.write(ctx, func(ctx context.Context) error {
		round, booking, err := s.lockBooking(ctx, user, id)
		if err != nil {
			return err
		}
		if booking.CancelledAt != nil {
			result = booking
			return nil
		}
		if !s.now().Before(round.CancellationDeadline) {
			return app.NewConflictError("cancellation deadline has passed")
		}
		result, err = s.repo.cancel(ctx, id, "cancelled by presenter")
		if err != nil {
			return err
		}
		if err = s.repo.withdrawOther(ctx, round.ID, user); err != nil {
			return err
		}
		if err = s.recordBooking(ctx, result, &user, nil, "cancelled", result.CancellationReason); err != nil {
			return err
		}
		return s.promote(ctx, round, booking.SlotID)
	})
	return
}

func (s *Service) join(ctx context.Context, user, id uuid.UUID, in WaitInput) (result WaitEntry, err error) {
	if !in.AutoPromote {
		return result, app.NewBadRequestError("explicit auto_promote consent is required")
	}
	err = s.write(ctx, func(ctx context.Context) error {
		round, slot, err := s.lockSlot(ctx, id)
		if err != nil {
			return err
		}
		if err = s.activeActor(ctx, user); err != nil {
			return err
		}
		if err = s.bookingWindow(round, slot); err != nil {
			return err
		}
		if slot.Available {
			return app.NewConflictError("slot is available for direct booking")
		}
		active, err := s.repo.activeBooking(ctx, round.ID, user)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var sourceSlot *uuid.UUID
		if err == nil {
			if in.SourceBookingID == nil || active.ID != *in.SourceBookingID || active.SlotID == slot.ID || !s.now().Before(round.RescheduleDeadline) {
				return app.NewConflictError("supply your current booking as the source for an eligible automatic move")
			}
			sourceSlot = &active.SlotID
		} else if in.SourceBookingID != nil {
			return app.NewConflictError("source booking is no longer active")
		}
		var size int
		if err = s.repo.db(ctx).QueryRow(ctx, "SELECT count(*) FROM presentation_waitlist_entries WHERE slot_id=$1 AND status='waiting'", id).Scan(&size); err != nil {
			return err
		}
		if size >= 50 {
			return app.NewConflictError("slot waitlist is full")
		}
		result, err = s.repo.enqueue(ctx, slot, user, in.SourceBookingID, sourceSlot)
		return err
	})
	return
}

func (s *Service) leave(ctx context.Context, user, id uuid.UUID) error {
	return s.write(ctx, func(ctx context.Context) error {
		entry, err := s.repo.wait(ctx, id)
		if err != nil {
			return err
		}
		if entry.UserID != user {
			return pgx.ErrNoRows
		}
		if _, err = s.repo.round(ctx, entry.RoundID, true); err != nil {
			return err
		}
		entry, err = s.repo.wait(ctx, id)
		if err != nil {
			return err
		}
		if entry.Status == "withdrawn" {
			return nil
		}
		if entry.Status != "waiting" {
			return app.NewConflictError("the waitlist entry is already resolved")
		}
		return s.repo.finishWait(ctx, id, "withdrawn")
	})
}
