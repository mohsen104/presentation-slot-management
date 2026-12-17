// Package presentation implements scheduling, reservations and waitlist promotion.
package presentation

import (
	"time"

	"github.com/google/uuid"
)

type RoundInput struct {
	Title                string    `json:"title"`
	Timezone             string    `json:"timezone" example:"Asia/Tehran"`
	BookingOpensAt       time.Time `json:"booking_opens_at"`
	BookingClosesAt      time.Time `json:"booking_closes_at"`
	CancellationDeadline time.Time `json:"cancellation_deadline"`
	RescheduleDeadline   time.Time `json:"reschedule_deadline"`
}

type RoundPatch struct {
	Title                *string    `json:"title"`
	Timezone             *string    `json:"timezone"`
	BookingOpensAt       *time.Time `json:"booking_opens_at"`
	BookingClosesAt      *time.Time `json:"booking_closes_at"`
	CancellationDeadline *time.Time `json:"cancellation_deadline"`
	RescheduleDeadline   *time.Time `json:"reschedule_deadline"`
}

type Round struct {
	RoundInput
	ID          uuid.UUID `json:"id"`
	OrganizerID uuid.UUID `json:"organizer_id"`
	Status      string    `json:"status"`
}

type RoomInput struct {
	Name     string `json:"name"`
	Location string `json:"location"`
}

type Room struct {
	RoomInput
	ID uuid.UUID `json:"id"`
}

type SlotInput struct {
	RoomID   uuid.UUID `json:"room_id"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

type SlotPatch struct {
	RoomID   *uuid.UUID `json:"room_id"`
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
}

type GenerateInput struct {
	SlotInput
	DurationMinutes int `json:"duration_minutes" example:"15"`
}

type Slot struct {
	SlotInput
	ID          uuid.UUID  `json:"id"`
	RoundID     uuid.UUID  `json:"round_id"`
	CancelledAt *time.Time `json:"cancelled_at,omitempty"`
	Available   bool       `json:"available"`
}

type Booking struct {
	ID                 uuid.UUID  `json:"id"`
	RoundID            uuid.UUID  `json:"round_id"`
	SlotID             uuid.UUID  `json:"slot_id"`
	UserID             uuid.UUID  `json:"user_id"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	CancelledAt        *time.Time `json:"cancelled_at,omitempty"`
	CancellationReason *string    `json:"cancellation_reason,omitempty"`
}

type WaitInput struct {
	AutoPromote     bool       `json:"auto_promote" example:"true"`
	SourceBookingID *uuid.UUID `json:"source_booking_id,omitempty"`
}

type WaitEntry struct {
	ID              uuid.UUID  `json:"id"`
	RoundID         uuid.UUID  `json:"round_id"`
	SlotID          uuid.UUID  `json:"slot_id"`
	UserID          uuid.UUID  `json:"user_id"`
	SourceBookingID *uuid.UUID `json:"source_booking_id,omitempty"`
	SourceSlotID    *uuid.UUID `json:"source_slot_id,omitempty"`
	Status          string     `json:"status"`
	Position        int64      `json:"position,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
}

type MoveInput struct {
	SlotID uuid.UUID `json:"slot_id"`
}

type CancelInput struct {
	Reason string `json:"reason"`
}

type Event struct {
	ID             uuid.UUID  `json:"id"`
	BookingID      *uuid.UUID `json:"booking_id,omitempty"`
	ActorID        *uuid.UUID `json:"actor_id,omitempty"`
	UserID         *uuid.UUID `json:"user_id,omitempty"`
	SlotID         uuid.UUID  `json:"slot_id"`
	PreviousSlotID *uuid.UUID `json:"previous_slot_id,omitempty"`
	Type           string     `json:"type"`
	Reason         *string    `json:"reason,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}
