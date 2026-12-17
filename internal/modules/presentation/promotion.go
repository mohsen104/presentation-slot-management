package presentation

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	notification "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
	app "github.com/yourorg/presentation-slot-management/pkg/errors"
)

// A successful move can free another slot. Each step resolves a pending entry,
// so the chain terminates while preserving FIFO under the same round lock.
func (s *Service) promote(ctx context.Context, round Round, free uuid.UUID) error {
	for free != uuid.Nil {
		slot, err := s.repo.slot(ctx, free)
		if err != nil {
			return err
		}
		if slot.CancelledAt != nil || !s.now().Before(slot.StartsAt) {
			return nil
		}
		entry, err := s.repo.next(ctx, free)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		active, err := s.repo.activeUser(ctx, entry.UserID)
		if err != nil {
			return err
		}
		current, err := s.repo.activeBooking(ctx, round.ID, entry.UserID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		hasBooking := err == nil
		eligible := entry.SourceBookingID == nil && !hasBooking
		if entry.SourceBookingID != nil && hasBooking {
			eligible = current.ID == *entry.SourceBookingID && current.SlotID == *entry.SourceSlotID && s.now().Before(round.RescheduleDeadline)
		}
		if !active || !eligible {
			if err = s.repo.finishWait(ctx, entry.ID, "ineligible"); err != nil {
				return err
			}
			continue
		}
		var booking Booking
		var previous *uuid.UUID
		if hasBooking {
			previous = &current.SlotID
			booking, err = s.repo.move(ctx, current.ID, slot.ID)
		} else {
			booking, err = s.repo.book(ctx, slot, entry.UserID)
		}
		if err != nil {
			return err
		}
		if err = s.repo.finishWait(ctx, entry.ID, "promoted"); err != nil {
			return err
		}
		if err = s.recordBooking(ctx, booking, nil, previous, "promoted", nil); err != nil {
			return err
		}
		if s.metrics != nil {
			wait := s.now().Sub(entry.CreatedAt).Seconds()
			database.AfterCommit(ctx, func() { s.metrics.wait.Observe(max(0, wait)) })
		}
		free = uuid.Nil
		if previous != nil {
			free = *previous
		}
	}
	return nil
}

func (s *Service) cancelSlot(ctx context.Context, user, id uuid.UUID, in CancelInput) error {
	reason := in.Reason
	if reason == "" || !validText(reason, 500) {
		return app.NewBadRequestError("a cancellation reason of up to 500 characters is required")
	}
	return s.write(ctx, func(ctx context.Context) error {
		round, slot, err := s.lockSlot(ctx, id)
		if err != nil {
			return err
		}
		if _, err = s.ownedRound(ctx, user, round.ID, false); err != nil {
			return err
		}
		if slot.CancelledAt != nil {
			return nil
		}
		if !slot.StartsAt.After(s.now()) {
			return app.NewConflictError("a started slot cannot be cancelled")
		}
		if err = s.repo.cancelSlot(ctx, id, reason); err != nil {
			return err
		}
		booking, err := s.repo.occupant(ctx, id)
		if err == nil {
			booking, err = s.repo.cancel(ctx, booking.ID, reason)
			if err != nil {
				return err
			}
			if err = s.repo.withdrawOther(ctx, round.ID, booking.UserID); err != nil {
				return err
			}
			if err = s.recordBooking(ctx, booking, &user, nil, "cancelled", &reason); err != nil {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		recipients, err := s.repo.cancelWaitlist(ctx, id)
		if err != nil {
			return err
		}
		event := Event{ID: uuid.New(), ActorID: &user, SlotID: id, Type: "slot_cancelled", Reason: &reason}
		if _, err = s.repo.audit(ctx, round.ID, event); err != nil {
			return err
		}
		s.recordMetric(ctx, event.Type)
		if s.notifications == nil || len(recipients) == 0 {
			return nil
		}
		// Deleted accounts cannot receive notifications and must not block cancellation.
		active := make([]uuid.UUID, 0, len(recipients))
		for _, id := range recipients {
			eligible, err := s.repo.activeUser(ctx, id)
			if err != nil {
				return err
			}
			if eligible {
				active = append(active, id)
			}
		}
		if len(active) == 0 {
			return nil
		}
		for i := 0; i < len(active); i += s.fanout {
			ids := active[i:min(i+s.fanout, len(active))]
			_, err = s.notifications.Send(ctx, notification.SendInput{
				Target: notification.Users(ids...), Title: "Presentation slot cancelled", Body: reason,
				Type: "warning", Priority: "normal", Source: "presentation", CreatedBy: &user,
				Data:           map[string]any{"round_id": round.ID, "slot_id": slot.ID, "event": event.Type},
				IdempotencyKey: fmt.Sprintf("presentation:%s:%d", event.ID, i),
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) recordBooking(ctx context.Context, b Booking, actor, previous *uuid.UUID, kind string, reason *string) error {
	event := Event{ID: uuid.New(), BookingID: &b.ID, ActorID: actor, UserID: &b.UserID, SlotID: b.SlotID, PreviousSlotID: previous, Type: kind, Reason: reason}
	if _, err := s.repo.audit(ctx, b.RoundID, event); err != nil {
		return err
	}
	s.recordMetric(ctx, kind)
	if s.notifications == nil {
		return nil
	}
	active, err := s.repo.activeUser(ctx, b.UserID)
	if err != nil || !active {
		return err
	}
	title, body := bookingMessage(kind)
	if reason != nil {
		body = *reason
	}
	_, err = s.notifications.Send(ctx, notification.SendInput{
		Target: notification.User(b.UserID), Title: title, Body: body, Type: "info", Priority: "normal",
		Source: "presentation", CreatedBy: actor,
		Data:           map[string]any{"event": kind, "booking_id": b.ID, "round_id": b.RoundID, "slot_id": b.SlotID, "previous_slot_id": previous},
		IdempotencyKey: "presentation:" + event.ID.String(),
	})
	return err
}

func bookingMessage(kind string) (string, string) {
	switch kind {
	case "booked":
		return "Presentation booked", "Your presentation slot is confirmed."
	case "rescheduled":
		return "Presentation rescheduled", "Your presentation was moved to the selected slot."
	case "promoted":
		return "Waitlist promotion", "Your requested presentation slot is now confirmed."
	default:
		return "Presentation cancelled", "Your presentation reservation was cancelled."
	}
}

func (s *Service) recordMetric(ctx context.Context, kind string) {
	if s.metrics != nil {
		database.AfterCommit(ctx, func() { s.metrics.events.WithLabelValues(kind).Inc() })
	}
}
