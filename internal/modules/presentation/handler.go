package presentation

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/yourorg/presentation-slot-management/internal/platform/httpx"
	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
	app "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service} }

type request struct {
	actor uuid.UUID
	id    uuid.UUID
	page  Page
	key   string
}

func serve[T any](c *gin.Context, h *Handler, status int, body any, fn func(request) (T, error)) {
	req := request{page: Page{Limit: 25}, key: c.GetHeader("Idempotency-Key")}
	var err error
	req.actor, err = uuid.Parse(c.GetString(middleware.ContextKeyUserID))
	if err != nil || req.actor == uuid.Nil {
		response.Error(c, app.NewUnauthorizedError("active account required"))
		return
	}
	if raw := c.Param("id"); raw != "" {
		req.id, err = uuid.Parse(raw)
		if err != nil || req.id == uuid.Nil {
			response.Error(c, app.NewBadRequestError("invalid UUID"))
			return
		}
	}
	if c.Request.Method == http.MethodGet {
		for _, q := range []struct {
			name     string
			dest     *int
			min, max int
		}{{"limit", &req.page.Limit, 1, 100}, {"offset", &req.page.Offset, 0, 1000000}} {
			if raw, exists := c.GetQuery(q.name); exists {
				value, err := strconv.Atoi(raw)
				if err != nil || value < q.min || value > q.max {
					response.Error(c, app.NewBadRequestError("invalid "+q.name))
					return
				}
				*q.dest = value
			}
		}
	}
	if body != nil {
		if err = httpx.BindJSON(c, body); err != nil {
			response.Error(c, err)
			return
		}
	}
	result, err := fn(req)
	if err != nil {
		err = translate(err)
		if ae, ok := err.(*app.AppError); ok && ae.Type == app.TypeConflict && h.service.metrics != nil {
			h.service.metrics.conflicts.WithLabelValues(c.Request.Method + " " + c.FullPath()).Inc()
		}
		response.Error(c, err)
		return
	}
	if status == http.StatusCreated {
		response.Created(c, "success", result)
		return
	}
	response.OK(c, "success", result)
}

type ActionResult struct {
	Status string `json:"status"`
}

// ListRounds handles the ListRounds use case.
// @Summary List visible presentation rounds
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param limit query int false "Page size, 1 to 100"
// @Param offset query int false "Page offset, default 0"
// @Success 200 {object} response.Envelope{data=[]Round}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds [get]
func (h *Handler) ListRounds(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) ([]Round, error) {
		s, ctx := h.service, c.Request.Context()
		return s.repo.rounds(ctx, r.actor, r.page)
	})
}

// GetRound handles the GetRound use case.
// @Summary Get a visible presentation round
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Success 200 {object} response.Envelope{data=Round}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds/{id} [get]
func (h *Handler) GetRound(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) (Round, error) {
		s, ctx := h.service, c.Request.Context()
		return s.visibleRound(ctx, r.actor, r.id)
	})
}

// CreateRound handles the CreateRound use case.
// @Summary Create a draft presentation round
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Accept json
// @Param body body RoundInput true "Payload"
// @Success 201 {object} response.Envelope{data=Round}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds [post]
func (h *Handler) CreateRound(c *gin.Context) {
	var in RoundInput
	serve(c, h, 201, &in, func(r request) (Round, error) {
		s, ctx := h.service, c.Request.Context()
		return s.createRound(ctx, r.actor, in)
	})
}

// EditRound handles the EditRound use case.
// @Summary Update a presentation round
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Accept json
// @Param body body RoundPatch true "Payload"
// @Success 200 {object} response.Envelope{data=Round}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds/{id} [patch]
func (h *Handler) EditRound(c *gin.Context) {
	var in RoundPatch
	serve(c, h, 200, &in, func(r request) (Round, error) {
		s, ctx := h.service, c.Request.Context()
		return s.editRound(ctx, r.actor, r.id, in)
	})
}

// PublishRound handles the PublishRound use case.
// @Summary Publish a presentation round
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Success 200 {object} response.Envelope{data=Round}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds/{id}/publish [post]
func (h *Handler) PublishRound(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) (Round, error) {
		s, ctx := h.service, c.Request.Context()
		return s.publish(ctx, r.actor, r.id)
	})
}

// ListRooms handles the ListRooms use case.
// @Summary List presentation rooms
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param limit query int false "Page size, 1 to 100"
// @Param offset query int false "Page offset, default 0"
// @Success 200 {object} response.Envelope{data=[]Room}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rooms [get]
func (h *Handler) ListRooms(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) ([]Room, error) {
		s, ctx := h.service, c.Request.Context()
		return s.repo.rooms(ctx, r.page)
	})
}

// CreateRoom handles the CreateRoom use case.
// @Summary Create a presentation room
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Accept json
// @Param body body RoomInput true "Payload"
// @Success 201 {object} response.Envelope{data=Room}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rooms [post]
func (h *Handler) CreateRoom(c *gin.Context) {
	var in RoomInput
	serve(c, h, 201, &in, func(r request) (Room, error) {
		s, ctx := h.service, c.Request.Context()
		return s.createRoom(ctx, r.actor, in)
	})
}

// ListSlots handles the ListSlots use case.
// @Summary List slots in a visible presentation round
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Param limit query int false "Page size, 1 to 100"
// @Param offset query int false "Page offset, default 0"
// @Success 200 {object} response.Envelope{data=[]Slot}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds/{id}/slots [get]
func (h *Handler) ListSlots(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) ([]Slot, error) {
		s, ctx := h.service, c.Request.Context()
		round, err := s.visibleRound(ctx, r.actor, r.id)
		if err != nil {
			return nil, err
		}
		slots, err := s.repo.slots(ctx, r.id, r.page)
		if round.Status != "published" || s.now().Before(round.BookingOpensAt) || !s.now().Before(round.BookingClosesAt) {
			for i := range slots {
				slots[i].Available = false
			}
		}
		return slots, err
	})
}

// CreateSlot handles the CreateSlot use case.
// @Summary Create a presentation slot
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Accept json
// @Param body body SlotInput true "Payload"
// @Success 201 {object} response.Envelope{data=Slot}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds/{id}/slots [post]
func (h *Handler) CreateSlot(c *gin.Context) {
	var in SlotInput
	serve(c, h, 201, &in, func(r request) (Slot, error) {
		s, ctx := h.service, c.Request.Context()
		slots, err := s.createSlots(ctx, r.actor, r.id, []SlotInput{in})
		if err != nil {
			return Slot{}, err
		}
		return slots[0], nil
	})
}

// GenerateSlots handles the GenerateSlots use case.
// @Summary Generate contiguous presentation slots
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Accept json
// @Param body body GenerateInput true "Payload"
// @Success 201 {object} response.Envelope{data=[]Slot}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds/{id}/slots/generate [post]
func (h *Handler) GenerateSlots(c *gin.Context) {
	var in GenerateInput
	serve(c, h, 201, &in, func(r request) ([]Slot, error) {
		s, ctx := h.service, c.Request.Context()
		return s.generate(ctx, r.actor, r.id, in)
	})
}

// EditSlot handles the EditSlot use case.
// @Summary Edit a future unoccupied slot
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Accept json
// @Param body body SlotPatch true "Payload"
// @Success 200 {object} response.Envelope{data=Slot}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-slots/{id} [patch]
func (h *Handler) EditSlot(c *gin.Context) {
	var in SlotPatch
	serve(c, h, 200, &in, func(r request) (Slot, error) {
		s, ctx := h.service, c.Request.Context()
		return s.editSlot(ctx, r.actor, r.id, in)
	})
}

// CancelSlot handles the CancelSlot use case.
// @Summary Cancel a slot, its reservation and its waitlist
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Accept json
// @Param body body CancelInput true "Payload"
// @Success 200 {object} response.Envelope{data=ActionResult}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-slots/{id}/cancel [post]
func (h *Handler) CancelSlot(c *gin.Context) {
	var in CancelInput
	serve(c, h, 200, &in, func(r request) (ActionResult, error) {
		s, ctx := h.service, c.Request.Context()
		in.Reason = strings.TrimSpace(in.Reason)
		return ActionResult{Status: "cancelled"}, s.cancelSlot(ctx, r.actor, r.id, in)
	})
}

// Book handles the Book use case.
// @Summary Reserve an available presentation slot
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Param Idempotency-Key header string false "Optional retry key"
// @Success 201 {object} response.Envelope{data=Booking}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-slots/{id}/bookings [post]
func (h *Handler) Book(c *gin.Context) {
	serve(c, h, 201, nil, func(r request) (Booking, error) {
		s, ctx := h.service, c.Request.Context()
		return s.reserve(ctx, r.actor, r.id, r.key)
	})
}

// MyBookings handles the MyBookings use case.
// @Summary List your reservations
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param limit query int false "Page size, 1 to 100"
// @Param offset query int false "Page offset, default 0"
// @Success 200 {object} response.Envelope{data=[]Booking}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /me/presentation-bookings [get]
func (h *Handler) MyBookings(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) ([]Booking, error) {
		s, ctx := h.service, c.Request.Context()
		return s.repo.bookings(ctx, r.actor, false, r.page)
	})
}

// CancelBooking handles the CancelBooking use case.
// @Summary Cancel your reservation and promote the next waiter
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Success 200 {object} response.Envelope{data=Booking}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-bookings/{id}/cancel [post]
func (h *Handler) CancelBooking(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) (Booking, error) {
		s, ctx := h.service, c.Request.Context()
		return s.cancelBooking(ctx, r.actor, r.id)
	})
}

// MoveBooking handles the MoveBooking use case.
// @Summary Move your reservation atomically
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Param Idempotency-Key header string false "Optional retry key"
// @Accept json
// @Param body body MoveInput true "Payload"
// @Success 200 {object} response.Envelope{data=Booking}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-bookings/{id}/reschedule [post]
func (h *Handler) MoveBooking(c *gin.Context) {
	var in MoveInput
	serve(c, h, 200, &in, func(r request) (Booking, error) {
		s, ctx := h.service, c.Request.Context()
		if in.SlotID == uuid.Nil {
			return Booking{}, app.NewBadRequestError("slot_id is required")
		}
		return s.reschedule(ctx, r.actor, r.id, in.SlotID, r.key)
	})
}

// JoinWaitlist handles the JoinWaitlist use case.
// @Summary Join a slot queue with automatic promotion consent
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Accept json
// @Param body body WaitInput true "Payload"
// @Success 201 {object} response.Envelope{data=WaitEntry}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-slots/{id}/waitlist [post]
func (h *Handler) JoinWaitlist(c *gin.Context) {
	var in WaitInput
	serve(c, h, 201, &in, func(r request) (WaitEntry, error) {
		s, ctx := h.service, c.Request.Context()
		return s.join(ctx, r.actor, r.id, in)
	})
}

// MyWaitlist handles the MyWaitlist use case.
// @Summary List your waitlist entries and positions
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param limit query int false "Page size, 1 to 100"
// @Param offset query int false "Page offset, default 0"
// @Success 200 {object} response.Envelope{data=[]WaitEntry}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /me/presentation-waitlist [get]
func (h *Handler) MyWaitlist(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) ([]WaitEntry, error) {
		s, ctx := h.service, c.Request.Context()
		return s.repo.waits(ctx, r.actor, false, r.page)
	})
}

// LeaveWaitlist handles the LeaveWaitlist use case.
// @Summary Withdraw your pending waitlist entry
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Success 200 {object} response.Envelope{data=ActionResult}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-waitlist/{id} [delete]
func (h *Handler) LeaveWaitlist(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) (ActionResult, error) {
		s, ctx := h.service, c.Request.Context()
		return ActionResult{Status: "withdrawn"}, s.leave(ctx, r.actor, r.id)
	})
}

// RoundBookings handles the RoundBookings use case.
// @Summary List reservations in an owned round
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Param limit query int false "Page size, 1 to 100"
// @Param offset query int false "Page offset, default 0"
// @Success 200 {object} response.Envelope{data=[]Booking}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds/{id}/bookings [get]
func (h *Handler) RoundBookings(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) ([]Booking, error) {
		s, ctx := h.service, c.Request.Context()
		if _, err := s.ownedRound(ctx, r.actor, r.id, false); err != nil {
			return nil, err
		}
		return s.repo.bookings(ctx, r.id, true, r.page)
	})
}

// SlotWaitlist handles the SlotWaitlist use case.
// @Summary List waitlist entries for a slot in an owned round
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Param limit query int false "Page size, 1 to 100"
// @Param offset query int false "Page offset, default 0"
// @Success 200 {object} response.Envelope{data=[]WaitEntry}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-slots/{id}/waitlist [get]
func (h *Handler) SlotWaitlist(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) ([]WaitEntry, error) {
		s, ctx := h.service, c.Request.Context()
		slot, err := s.repo.slot(ctx, r.id)
		if err != nil {
			return nil, err
		}
		if _, err = s.ownedRound(ctx, r.actor, slot.RoundID, false); err != nil {
			return nil, err
		}
		return s.repo.waits(ctx, r.id, true, r.page)
	})
}

// RoundEvents handles the RoundEvents use case.
// @Summary List reservation history in an owned round
// @Tags presentations
// @Produce json
// @Security BearerAuth
// @Param id path string true "Resource UUID"
// @Param limit query int false "Page size, 1 to 100"
// @Param offset query int false "Page offset, default 0"
// @Success 200 {object} response.Envelope{data=[]Event}
// @Failure 400,401,403,404,409,429,500 {object} response.Envelope
// @Router /presentation-rounds/{id}/events [get]
func (h *Handler) RoundEvents(c *gin.Context) {
	serve(c, h, 200, nil, func(r request) ([]Event, error) {
		s, ctx := h.service, c.Request.Context()
		if _, err := s.ownedRound(ctx, r.actor, r.id, false); err != nil {
			return nil, err
		}
		return s.repo.events(ctx, r.id, r.page)
	})
}
