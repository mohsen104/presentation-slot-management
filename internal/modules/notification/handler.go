package notification

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/modules/notification/sse"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/httpx"
	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

type Handler struct {
	service    *Service
	hub        *sse.Hub
	cfg        config.NotificationConfig
	metrics    *Metrics
	authorizer contract.AdminAuthorizer
}

func NewHandler(service *Service, hub *sse.Hub, cfg config.NotificationConfig, m *Metrics, authorizer contract.AdminAuthorizer) *Handler {
	return &Handler{service: service, hub: hub, cfg: cfg, metrics: m, authorizer: authorizer}
}
func account(c *gin.Context) uuid.UUID {
	id, _ := uuid.Parse(c.GetString(middleware.ContextKeyUserID))
	return id
}
func pathID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, apperrors.NewNotFoundError("notification not found"))
		return uuid.Nil, false
	}
	return id, true
}
func bindList(c *gin.Context) (ListRequest, bool) {
	var in ListRequest
	if c.ShouldBindQuery(&in) != nil {
		response.Error(c, apperrors.NewBadRequestError("invalid query parameters"))
		return in, false
	}
	return in, true
}

// List godoc
// @Summary List your notifications
// @Tags notifications
// @Security BearerAuth
// @Produce json
// @Param cursor query string false "Opaque pagination cursor"
// @Param limit query int false "Page size (default 20, max 100)"
// @Param unread query boolean false "Filter by unread state"
// @Param type query string false "info,success,warning,error,system"
// @Param source query string false "Originating module"
// @Success 200 {object} response.Envelope{data=Page}
// @Failure 400,401,429,500 {object} response.Envelope
// @Router /notifications [get]
func (h *Handler) List(c *gin.Context) {
	in, ok := bindList(c)
	if !ok {
		return
	}
	p, err := h.service.List(c.Request.Context(), account(c), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notifications", p)
}

// Get godoc
// @Summary Get one of your notifications
// @Tags notifications
// @Security BearerAuth
// @Produce json
// @Param id path string true "Notification UUID"
// @Success 200 {object} response.Envelope{data=Response}
// @Failure 401,404,429,500 {object} response.Envelope
// @Router /notifications/{id} [get]
func (h *Handler) Get(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	n, err := h.service.Get(c.Request.Context(), account(c), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notification", n)
}

// Count godoc
// @Summary Count your unread, unexpired notifications
// @Tags notifications
// @Security BearerAuth
// @Produce json
// @Success 200 {object} response.Envelope
// @Failure 401,429,500 {object} response.Envelope
// @Router /notifications/unread-count [get]
func (h *Handler) Count(c *gin.Context) {
	n, err := h.service.UnreadCount(c.Request.Context(), account(c))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "unread notifications", gin.H{"unread_count": n})
}

// Read godoc
// @Summary Mark one notification as read
// @Tags notifications
// @Security BearerAuth
// @Produce json
// @Param id path string true "Notification UUID"
// @Success 200 {object} response.Envelope
// @Failure 401,404,429,500 {object} response.Envelope
// @Router /notifications/{id}/read [patch]
func (h *Handler) Read(c *gin.Context) { h.setRead(c, true) }

// Unread godoc
// @Summary Mark one notification as unread
// @Tags notifications
// @Security BearerAuth
// @Produce json
// @Param id path string true "Notification UUID"
// @Success 200 {object} response.Envelope
// @Failure 401,404,429,500 {object} response.Envelope
// @Router /notifications/{id}/unread [patch]
func (h *Handler) Unread(c *gin.Context) { h.setRead(c, false) }
func (h *Handler) setRead(c *gin.Context, read bool) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.service.SetRead(c.Request.Context(), account(c), id, read); err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notification read state updated", nil)
}

// ReadMany godoc
// @Summary Mark selected notifications as read
// @Tags notifications
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param body body ReadManyRequest true "Notification IDs (bounded by bulk limit)"
// @Success 200 {object} response.Envelope
// @Failure 400,401,404,429,500 {object} response.Envelope
// @Router /notifications/read [patch]
func (h *Handler) ReadMany(c *gin.Context) {
	var in ReadManyRequest
	if err := httpx.BindJSON(c, &in); err != nil {
		response.Error(c, err)
		return
	}
	if err := h.service.ReadMany(c.Request.Context(), account(c), in.IDs, false); err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notifications marked read", nil)
}

// ReadAll godoc
// @Summary Mark your currently visible notifications as read
// @Description Affects entries visible to the database statement; does not replay a historical snapshot.
// @Tags notifications
// @Security BearerAuth
// @Produce json
// @Success 200 {object} response.Envelope
// @Failure 401,429,500 {object} response.Envelope
// @Router /notifications/read-all [patch]
func (h *Handler) ReadAll(c *gin.Context) {
	if err := h.service.ReadMany(c.Request.Context(), account(c), nil, true); err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notifications marked read", nil)
}

// Delete godoc
// @Summary Delete one notification from your inbox
// @Tags notifications
// @Security BearerAuth
// @Produce json
// @Param id path string true "Notification UUID"
// @Success 200 {object} response.Envelope
// @Failure 401,404,429,500 {object} response.Envelope
// @Router /notifications/{id} [delete]
func (h *Handler) Delete(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), account(c), id, false); err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notification deleted from inbox", nil)
}

// DeleteAll godoc
// @Summary Delete all currently visible notifications from your inbox
// @Tags notifications
// @Security BearerAuth
// @Produce json
// @Success 200 {object} response.Envelope
// @Failure 401,429,500 {object} response.Envelope
// @Router /notifications [delete]
func (h *Handler) DeleteAll(c *gin.Context) {
	if err := h.service.Delete(c.Request.Context(), account(c), uuid.Nil, true); err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "inbox cleared", nil)
}

// Stream godoc
// @Summary Stream real-time inbox invalidations over SSE
// @Description Use fetch streaming with Authorization. Refetch list/count on every event, connection and sync_required. No event replay or Last-Event-ID guarantee. Connection closes at access-token expiry; refresh through normal auth API and reconnect.
// @Tags notifications
// @Security BearerAuth
// @Produce text/event-stream
// @Success 200 {string} string "SSE stream"
// @Failure 401,429,503 {object} response.Envelope
// @Router /notifications/stream [get]
func (h *Handler) Stream(c *gin.Context) {
	user := account(c)
	expiry, ok := c.Get(middleware.ContextKeyAccessExpiresAt)
	expires, valid := expiry.(time.Time)
	if !ok || !valid || !expires.After(time.Now()) {
		response.Error(c, apperrors.NewUnauthorizedError("invalid or expired access token"))
		return
	}
	conn, unsubscribe, err := h.hub.Subscribe(user)
	if err != nil {
		if errors.Is(err, sse.ErrLimit) {
			h.metrics.Disconnections.WithLabelValues("limit").Inc()
			c.Header("Retry-After", fmt.Sprint(int(h.cfg.ReconnectInterval.Seconds())))
			c.JSON(429, response.Envelope{Message: "SSE connection limit reached"})
			return
		}
		response.Error(c, &apperrors.AppError{Type: apperrors.TypeUnavailable, Message: "notification stream unavailable"})
		return
	}
	defer unsubscribe()
	h.metrics.Connections.Inc()
	h.metrics.Active.Inc()
	reason := "client"
	defer func() { h.metrics.Active.Dec(); h.metrics.Disconnections.WithLabelValues(reason).Inc() }()
	// Unwrap Gin so FlushError can propagate socket/deadline errors.
	writer := http.ResponseWriter(c.Writer)
	for {
		u, ok := writer.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		writer = u.Unwrap()
	}
	controller := http.NewResponseController(writer)
	_ = controller.SetWriteDeadline(time.Time{})
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Accel-Buffering", "no")
	write := func(event string, data []byte) bool {
		start := time.Now()
		defer func() { h.metrics.WriteDuration.Observe(time.Since(start).Seconds()) }()
		if err := controller.SetWriteDeadline(time.Now().Add(h.cfg.WriteTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return false
		}
		var err error
		if event == "" {
			_, err = fmt.Fprint(c.Writer, ": heartbeat\n\n")
		} else {
			_, err = fmt.Fprintf(c.Writer, "retry: %d\nevent: %s\ndata: %s\n\n", h.cfg.ReconnectInterval.Milliseconds(), event, data)
		}
		if err == nil {
			err = controller.Flush()
		}
		_ = controller.SetWriteDeadline(time.Time{})
		if err != nil {
			return false
		}
		if event != "" {
			h.metrics.Sent.WithLabelValues(event).Inc()
		}
		return true
	}
	// Subscribe precedes this hint, so the subsequent snapshot cannot miss the handshake gap.
	if !write("connected", []byte(`{"sync_required":true}`)) {
		reason = "write_error"
		return
	}
	heartbeat := time.NewTicker(h.cfg.HeartbeatInterval)
	defer heartbeat.Stop()
	syncTicker := time.NewTicker(h.cfg.SyncInterval)
	defer syncTicker.Stop()
	expiryTimer := time.NewTimer(time.Until(expires))
	defer expiryTimer.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-conn.Done:
			reason = conn.Reason()
			return
		case <-expiryTimer.C:
			reason = "expired"
			return
		case event := <-conn.Messages:
			if !write(event.Type, event.Data) {
				reason = "write_error"
				return
			}
		case <-heartbeat.C:
			if !write("", nil) {
				reason = "write_error"
				return
			}
		case <-syncTicker.C:
			checkCtx, cancel := context.WithTimeout(c.Request.Context(), min(5*time.Second, h.cfg.SyncInterval))
			active, err := h.service.AccountActive(checkCtx, user)
			cancel()
			if err != nil || !active {
				reason = "inactive"
				return
			}
			if !write("notification.sync_required", []byte(`{"reason":"periodic_reconciliation"}`)) {
				reason = "write_error"
				return
			}
		}
	}
}

// RequireAdmin denies access unless the product explicitly supplies an authorizer.
func (h *Handler) RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.authorizer == nil {
			response.Error(c, apperrors.NewForbiddenError("notification management is not configured"))
			c.Abort()
			return
		}
		allowed, err := h.authorizer.CanManageNotifications(c.Request.Context(), account(c))
		if err != nil {
			response.Error(c, apperrors.NewInternalError(err))
			c.Abort()
			return
		}
		if !allowed {
			response.Error(c, apperrors.NewForbiddenError("notification management denied"))
			c.Abort()
			return
		}
		c.Next()
	}
}

// Send godoc
// @Summary Send a bounded notification audience (management adapter required)
// @Description Route is disabled by default. Enabling the flag without an authorizer still denies all requests. Roles/groups require a product resolver.
// @Tags notification-management
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param body body SendRequest true "Notification and target"
// @Success 201 {object} response.Envelope
// @Failure 400,401,403,409,429,500 {object} response.Envelope
// @Router /admin/notifications [post]
func (h *Handler) Send(c *gin.Context) {
	var request SendRequest
	if err := httpx.BindJSON(c, &request); err != nil {
		response.Error(c, err)
		return
	}
	in := request.input(account(c))
	if in.Source == "" {
		in.Source = "management"
	}
	id, err := h.service.Send(c.Request.Context(), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, "notification persisted", gin.H{"id": id})
}

// History godoc
// @Summary List shared notification send history (management adapter required)
// @Tags notification-management
// @Security BearerAuth
// @Produce json
// @Param cursor query string false "Cursor"
// @Param limit query int false "Page size"
// @Success 200 {object} response.Envelope{data=Page}
// @Failure 401,403,429,500 {object} response.Envelope
// @Router /admin/notifications [get]
func (h *Handler) History(c *gin.Context) {
	in, ok := bindList(c)
	if !ok {
		return
	}
	p, err := h.service.AdminList(c.Request.Context(), in)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notification history", p)
}

// HistoryGet godoc
// @Summary Get shared notification content (management adapter required)
// @Tags notification-management
// @Security BearerAuth
// @Produce json
// @Param id path string true "Notification UUID"
// @Success 200 {object} response.Envelope{data=Response}
// @Failure 401,403,404,429,500 {object} response.Envelope
// @Router /admin/notifications/{id} [get]
func (h *Handler) HistoryGet(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	n, err := h.service.AdminGet(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notification", n)
}

// Recipients godoc
// @Summary List notification recipients (management adapter required)
// @Tags notification-management
// @Security BearerAuth
// @Produce json
// @Param id path string true "Notification UUID"
// @Param cursor query string false "Cursor"
// @Param limit query int false "Page size"
// @Success 200 {object} response.Envelope{data=RecipientPage}
// @Failure 401,403,404,429,500 {object} response.Envelope
// @Router /admin/notifications/{id}/recipients [get]
func (h *Handler) Recipients(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	in, ok := bindList(c)
	if !ok {
		return
	}
	p, err := h.service.AdminRecipients(c.Request.Context(), id, in)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "notification recipients", p)
}
