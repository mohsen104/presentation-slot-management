package item

import (
	"github.com/gin-gonic/gin"
	"github.com/yourorg/presentation-slot-management/internal/platform/httpx"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

// Handler adapts the item use cases to HTTP.
type Handler struct{ service Service }

// NewHandler constructs an HTTP adapter.
func NewHandler(service Service) *Handler { return &Handler{service: service} }

// Create handles the create use case.
// @Summary Create items
// @Description Independent sample CRUD endpoint.
// @Tags items
// @Produce json
// @Accept json
// @Param body body CreateRequest true "Payload"
// @Success 201 {object} response.Envelope{data=Response}
// @Failure 400,404,409,413,429,500,504 {object} response.Envelope
// @Router /items [post]
func (h *Handler) Create(c *gin.Context) {
	var req CreateRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		response.Error(c, err)
		return
	}
	result, err := h.service.Create(c.Request.Context(), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, "success", result)
}

// Get handles the get use case.
// @Summary Get items
// @Description Independent sample CRUD endpoint.
// @Tags items
// @Produce json
// @Param id path string true "Item UUID"
// @Success 200 {object} response.Envelope{data=Response}
// @Failure 400,404,409,413,429,500,504 {object} response.Envelope
// @Router /items/{id} [get]
func (h *Handler) Get(c *gin.Context) {
	result, err := h.service.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "success", result)
}

// Update handles the update use case.
// @Summary Update items
// @Description Independent sample CRUD endpoint.
// @Tags items
// @Produce json
// @Accept json
// @Param body body UpdateRequest true "Payload"
// @Param id path string true "Item UUID"
// @Success 200 {object} response.Envelope{data=Response}
// @Failure 400,404,409,413,429,500,504 {object} response.Envelope
// @Router /items/{id} [patch]
func (h *Handler) Update(c *gin.Context) {
	var req UpdateRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		response.Error(c, err)
		return
	}
	result, err := h.service.Update(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "success", result)
}

// Delete handles the delete use case.
// @Summary Delete items
// @Description Independent sample CRUD endpoint.
// @Tags items
// @Produce json
// @Param id path string true "Item UUID"
// @Success 200 {object} response.Envelope
// @Failure 400,404,409,413,429,500,504 {object} response.Envelope
// @Router /items/{id} [delete]
func (h *Handler) Delete(c *gin.Context) {
	if err := h.service.Delete(c.Request.Context(), c.Param("id")); err != nil {
		response.Error(c, err)
		return
	}
	response.NoContentSuccess(c, "item deleted")
}

// List handles the list use case.
// @Summary List items
// @Description Independent sample CRUD endpoint.
// @Tags items
// @Produce json
// @Param page query int false "page"
// @Param limit query int false "limit"
// @Param search query string false "search"
// @Param sort_by query string false "sort_by"
// @Param sort_dir query string false "sort_dir"
// @Param active query bool false "active"
// @Success 200 {object} response.Envelope{data=ListResponse}
// @Failure 400,404,409,413,429,500,504 {object} response.Envelope
// @Router /items [get]
func (h *Handler) List(c *gin.Context) {
	var req ListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		response.Error(c, apperrors.NewBadRequestError("invalid query parameters"))
		return
	}
	result, err := h.service.List(c.Request.Context(), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "success", result)
}
