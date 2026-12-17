package file

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/httpx"
	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

// Handler adapts file use cases to HTTP with bounded in-memory uploads.
type Handler struct {
	service  *Service
	cfg      config.FilesConfig
	uploads  chan struct{}
	observer DownloadObserver
}

// DownloadObserver receives bounded result labels and bytes accepted by the writer.
type DownloadObserver interface {
	ObserveDownload(result string, bytes int64)
}

func (h *Handler) WithDownloadObserver(observer DownloadObserver) *Handler {
	h.observer = observer
	return h
}

// NewHandler constructs the HTTP boundary with an upload concurrency limit.
func NewHandler(service *Service, cfg config.FilesConfig) *Handler {
	return &Handler{service: service, cfg: cfg, uploads: make(chan struct{}, cfg.MaxConcurrentUploads)}
}
func owner(c *gin.Context) string { return c.GetString(middleware.ContextKeyUserID) }

// Upload handles private file upload.
// @Summary Upload owned files
// @Description Files belong to the authenticated account; foreign IDs return 404.
// @Tags files
// @Security BearerAuth
// @Produce json
// @Accept multipart/form-data
// @Param file formData file true "File bytes"
// @Param description formData string false "Description (max 2000 chars)"
// @Success 201 {object} response.Envelope{data=Response}
// @Failure 400,401,404,408,409,413,429,500,503 {object} response.Envelope
// @Router /files [post]
func (h *Handler) Upload(c *gin.Context) {
	if h.cfg.UploadTimeout > 0 {
		deadline := time.Now().Add(h.cfg.UploadTimeout)
		rc := http.NewResponseController(c.Writer)
		_ = rc.SetReadDeadline(deadline)
		_ = rc.SetWriteDeadline(deadline.Add(5 * time.Second))
	}
	select {
	case h.uploads <- struct{}{}:
		defer func() { <-h.uploads }()
	default:
		c.Header("Retry-After", "1")
		c.AbortWithStatusJSON(429, response.Envelope{Message: "too many concurrent uploads"})
		return
	}
	reader, err := c.Request.MultipartReader()
	if err != nil {
		response.Error(c, apperrors.NewBadRequestError("expected multipart/form-data"))
		return
	}
	var data []byte
	var name, description string
	found, descriptionFound := false, false
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			respondBodyError(c, err)
			return
		}
		switch part.FormName() {
		case "file":
			if found || part.FileName() == "" {
				part.Close()
				response.Error(c, apperrors.NewBadRequestError("exactly one file is required"))
				return
			}
			found = true
			name = part.FileName()
			data, err = io.ReadAll(io.LimitReader(part, h.cfg.MaxFileBytes+1))
			if err != nil {
				part.Close()
				respondBodyError(c, err)
				return
			}
			if int64(len(data)) > h.cfg.MaxFileBytes {
				part.Close()
				respondBodyError(c, &http.MaxBytesError{Limit: h.cfg.MaxFileBytes})
				return
			}
		case "description":
			if descriptionFound || part.FileName() != "" {
				part.Close()
				response.Error(c, apperrors.NewBadRequestError("invalid description field"))
				return
			}
			descriptionFound = true
			raw, readErr := io.ReadAll(io.LimitReader(part, 8001))
			if readErr != nil {
				part.Close()
				respondBodyError(c, readErr)
				return
			}
			if len(raw) > 8000 {
				part.Close()
				response.Error(c, apperrors.NewValidationError("description too long"))
				return
			}
			description = string(raw)
		default:
			part.Close()
			response.Error(c, apperrors.NewBadRequestError("unknown multipart field"))
			return
		}
		part.Close()
	}
	if !found {
		response.Error(c, apperrors.NewBadRequestError("file is required"))
		return
	}
	result, err := h.service.Upload(c.Request.Context(), owner(c), name, description, data)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, "file uploaded", result)
}

// List handles private file list.
// @Summary List owned files
// @Description Files belong to the authenticated account; foreign IDs return 404.
// @Tags files
// @Security BearerAuth
// @Produce json
// @Param page query int false "page"
// @Param limit query int false "limit"
// @Param search query string false "search"
// @Param sort_by query string false "sort_by"
// @Param sort_dir query string false "sort_dir"
// @Param mime query string false "mime"
// @Param status query string false "status"
// @Success 200 {object} response.Envelope{data=ListResponse}
// @Failure 400,401,404,409,413,429,500,503 {object} response.Envelope
// @Router /files [get]
func (h *Handler) List(c *gin.Context) {
	var req ListRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		response.Error(c, apperrors.NewBadRequestError("invalid query parameters"))
		return
	}
	result, err := h.service.List(c.Request.Context(), owner(c), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "success", result)
}

// Get handles private file get.
// @Summary Get owned files
// @Description Files belong to the authenticated account; foreign IDs return 404.
// @Tags files
// @Security BearerAuth
// @Produce json
// @Param id path string true "File UUID"
// @Success 200 {object} response.Envelope{data=Response}
// @Failure 400,401,404,409,413,429,500,503 {object} response.Envelope
// @Router /files/{id} [get]
func (h *Handler) Get(c *gin.Context) {
	result, err := h.service.Get(c.Request.Context(), owner(c), c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "success", result)
}

// Update handles private file update.
// @Summary Update owned files
// @Description Files belong to the authenticated account; foreign IDs return 404.
// @Tags files
// @Security BearerAuth
// @Produce json
// @Accept json
// @Param body body UpdateRequest true "Display metadata"
// @Param id path string true "File UUID"
// @Success 200 {object} response.Envelope{data=Response}
// @Failure 400,401,404,409,413,429,500,503 {object} response.Envelope
// @Router /files/{id} [patch]
func (h *Handler) Update(c *gin.Context) {
	var req UpdateRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		response.Error(c, err)
		return
	}
	result, err := h.service.Update(c.Request.Context(), owner(c), c.Param("id"), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "success", result)
}

// Usage handles private file usage.
// @Summary Usage owned files
// @Description Files belong to the authenticated account; foreign IDs return 404.
// @Tags files
// @Security BearerAuth
// @Produce json
// @Success 200 {object} response.Envelope{data=UsageResponse}
// @Failure 400,401,404,409,413,429,500,503 {object} response.Envelope
// @Router /files/usage [get]
func (h *Handler) Usage(c *gin.Context) {
	result, err := h.service.Usage(c.Request.Context(), owner(c))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, "success", result)
}

// Download handles private file download.
// @Summary Download owned files
// @Description Files belong to the authenticated account; foreign IDs return 404.
// @Tags files
// @Security BearerAuth
// @Produce octet-stream
// @Param id path string true "File UUID"
// @Success 200 {file} binary
// @Failure 400,401,404,409,413,429,500,503 {object} response.Envelope
// @Router /files/{id}/download [get]
func (h *Handler) Download(c *gin.Context) {
	if h.cfg.DownloadTimeout > 0 {
		_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(h.cfg.DownloadTimeout))
	}
	metadata, body, err := h.service.Download(c.Request.Context(), owner(c), c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}
	defer body.Close()
	c.Header("Content-Type", metadata.DetectedMIME)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": metadata.Name}))
	c.Header("Content-Length", strconv.FormatInt(metadata.SizeBytes, 10))
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Status(http.StatusOK)
	written, copyErr := io.CopyN(c.Writer, body, metadata.SizeBytes)
	result := "success"
	if copyErr != nil {
		result = "error"
		var timeout net.Error
		if errors.Is(copyErr, context.DeadlineExceeded) || (errors.As(copyErr, &timeout) && timeout.Timeout()) {
			result = "timeout"
		} else if errors.Is(c.Request.Context().Err(), context.Canceled) {
			result = "canceled"
		}
		_ = c.Error(copyErr)
	}
	if h.observer != nil {
		h.observer.ObserveDownload(result, written)
	}
	if copyErr != nil {
		// Once headers are sent, reset the stream instead of appending JSON or
		// allowing a short body to look like a complete successful response.
		panic(http.ErrAbortHandler)
	}
}

// Delete handles private file delete.
// @Summary Delete owned files
// @Description Files belong to the authenticated account; foreign IDs return 404.
// @Tags files
// @Security BearerAuth
// @Produce json
// @Param id path string true "File UUID"
// @Success 200 {object} response.Envelope
// @Failure 400,401,404,409,413,429,500,503 {object} response.Envelope
// @Router /files/{id} [delete]
func (h *Handler) Delete(c *gin.Context) {
	if err := h.service.Delete(c.Request.Context(), owner(c), c.Param("id")); err != nil {
		response.Error(c, err)
		return
	}
	response.NoContentSuccess(c, "file deleted")
}

func respondBodyError(c *gin.Context, err error) {
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		c.Header("Connection", "close")
		c.JSON(http.StatusRequestTimeout, response.Envelope{Success: false, Message: "upload timed out"})
		return
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		response.Error(c, &apperrors.AppError{Type: apperrors.TypePayloadTooLarge, Message: "file exceeds maximum size"})
		return
	}
	response.Error(c, apperrors.NewBadRequestError("invalid multipart body"))
}
