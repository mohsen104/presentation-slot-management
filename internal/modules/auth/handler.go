package auth

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/yourorg/presentation-slot-management/internal/platform/httpx"

	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

// Handler serves HTTP requests for authentication.
type Handler struct {
	service Service
}

// NewHandler creates a new auth Handler.
func NewHandler(service Service) *Handler {
	return &Handler{service: service}
}

// Register godoc
//
//	@Summary		Register a new account
//	@Description	Creates a new user account. The password is stored as an Argon2id hash and never returned.
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Param			request	body		RegisterRequest	true	"Registration payload"
//	@Success		201		{object}	response.Envelope{data=RegisterResponse}
//	@Failure		400		{object}	response.Envelope
//	@Failure		409		{object}	response.Envelope
//	@Failure		429		{object}	response.Envelope
//	@Router			/auth/register [post]
func (h *Handler) Register(c *gin.Context) {
	var req RegisterRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		response.Error(c, err)
		return
	}

	req.Email = normalizeEmail(req.Email)
	req.Name = strings.TrimSpace(req.Name)
	if err := ValidateRegisterRequest(req); err != nil {
		response.Error(c, err)
		return
	}

	result, err := h.service.Register(c.Request.Context(), req)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Created(c, "account created successfully", result)
}

// Login godoc
//
//	@Summary		Log in
//	@Description	Verifies credentials and returns an access token, a rotating refresh token, and the authenticated user. Failures always return the same generic error.
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Param			request	body		LoginRequest	true	"Login payload"
//	@Success		200		{object}	response.Envelope{data=LoginResponse}
//	@Failure		400		{object}	response.Envelope
//	@Failure		401		{object}	response.Envelope
//	@Failure		429		{object}	response.Envelope
//	@Router			/auth/login [post]
func (h *Handler) Login(c *gin.Context) {
	var req LoginRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		response.Error(c, err)
		return
	}

	req.Email = normalizeEmail(req.Email)
	if err := ValidateLoginRequest(req); err != nil {
		response.Error(c, err)
		return
	}

	result, err := h.service.Login(c.Request.Context(), req)
	if err != nil {
		h.respondAuthError(c, err)
		return
	}

	response.OK(c, "login successful", result)
}

// Refresh godoc
//
//	@Summary		Refresh a token pair
//	@Description	Rotates a refresh token and returns a new access token. Reusing an already-consumed token revokes the whole token family.
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Param			request	body		RefreshRequest	true	"Refresh payload"
//	@Success		200		{object}	response.Envelope{data=RefreshResponse}
//	@Failure		400		{object}	response.Envelope
//	@Failure		401		{object}	response.Envelope
//	@Router			/auth/refresh [post]
func (h *Handler) Refresh(c *gin.Context) {
	var req RefreshRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		response.Error(c, err)
		return
	}

	if err := ValidateRefreshRequest(req); err != nil {
		response.Error(c, err)
		return
	}

	result, err := h.service.Refresh(c.Request.Context(), req)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.OK(c, "token refreshed successfully", result)
}

// Logout godoc
//
//	@Summary		Log out
//	@Description	Revokes the whole refresh token family behind the given refresh token.
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Security		BearerAuth
//	@Param			request	body		LogoutRequest	true	"Logout payload"
//	@Success		200		{object}	response.Envelope
//	@Failure		400		{object}	response.Envelope
//	@Failure		401		{object}	response.Envelope
//	@Router			/auth/logout [post]
func (h *Handler) Logout(c *gin.Context) {
	var req LogoutRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		response.Error(c, err)
		return
	}

	if err := ValidateLogoutRequest(req); err != nil {
		response.Error(c, err)
		return
	}

	if err := h.service.Logout(c.Request.Context(), c.GetString(middleware.ContextKeyUserID), req); err != nil {
		response.Error(c, err)
		return
	}

	response.NoContentSuccess(c, "logged out successfully")
}

// LogoutAll godoc
//
//	@Summary		Log out everywhere
//	@Description	Revokes every active refresh token family of the authenticated user.
//	@Tags			auth
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.Envelope{data=LogoutAllResponse}
//	@Failure		401	{object}	response.Envelope
//	@Router			/auth/logout-all [post]
func (h *Handler) LogoutAll(c *gin.Context) {
	result, err := h.service.LogoutAll(c.Request.Context(), c.GetString(middleware.ContextKeyUserID))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.OK(c, "logged out from all sessions successfully", result)
}

// Profile godoc
//
//	@Summary		Get the authenticated profile
//	@Description	Returns the profile of the authenticated user, served through a Redis cache-aside layer.
//	@Tags			auth
//	@Produce		json
//	@Security		BearerAuth
//	@Success		200	{object}	response.Envelope{data=ProfileResponse}
//	@Failure		401	{object}	response.Envelope
//	@Failure		404	{object}	response.Envelope
//	@Router			/me [get]
func (h *Handler) Profile(c *gin.Context) {
	result, err := h.service.Profile(c.Request.Context(), c.GetString(middleware.ContextKeyUserID))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.OK(c, "profile retrieved successfully", result)
}

// respondAuthError maps lockout errors to 429 with Retry-After and lets
// the platform envelope handle everything else.
func (h *Handler) respondAuthError(c *gin.Context, err error) {
	var locked *LockedError
	if errors.As(err, &locked) {
		retryAfter := int(math.Ceil(locked.RetryAfter.Seconds()))
		c.Header("Retry-After", strconv.Itoa(retryAfter))
		c.JSON(http.StatusTooManyRequests, response.Envelope{
			Success: false,
			Message: "too many failed login attempts, please try again later",
			Data:    nil,
			Errors:  nil,
		})
		return
	}

	response.Error(c, err)
}
