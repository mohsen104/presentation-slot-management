// Package response provides reusable helpers for producing the
// application's standard success and error JSON envelopes.
package response

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
)

// Envelope is the standard API response shape returned by every endpoint.
type Envelope struct {
	Success bool        `json:"success"`
	Message string      `json:"message"`
	Data    interface{} `json:"data"`
	Errors  interface{} `json:"errors"`
}

// Success writes a successful response envelope with the given HTTP status.
func Success(c *gin.Context, status int, message string, data interface{}) {
	c.JSON(status, Envelope{
		Success: true,
		Message: message,
		Data:    data,
		Errors:  nil,
	})
}

// OK writes a 200 success response.
func OK(c *gin.Context, message string, data interface{}) {
	Success(c, http.StatusOK, message, data)
}

// Created writes a 201 success response.
func Created(c *gin.Context, message string, data interface{}) {
	Success(c, http.StatusCreated, message, data)
}

// NoContentSuccess writes a success envelope with a nil data payload,
// typically used for delete operations. Uses 200 (rather than a bodyless
// 204) so the standard envelope can still be returned.
func NoContentSuccess(c *gin.Context, message string) {
	Success(c, http.StatusOK, message, nil)
}

// Error writes an error response envelope, mapping the given error to the
// appropriate HTTP status. *apperrors.AppError instances are mapped
// precisely; any other error is treated as an internal error and its
// details are never exposed to the client.
func Error(c *gin.Context, err error) {
	if errors.Is(err, context.DeadlineExceeded) {
		writeError(c, http.StatusGatewayTimeout, "request timed out", nil)
		return
	}
	var appErrForLog *apperrors.AppError
	if !apperrors.As(err, &appErrForLog) || (appErrForLog.Type == apperrors.TypeInternal || appErrForLog.Type == apperrors.TypeUnavailable) {
		_ = c.Error(err)
	}

	var appErr *apperrors.AppError
	if apperrors.As(err, &appErr) {
		writeError(c, apperrors.HTTPStatus(appErr.Type), appErr.Message, errorList(appErr))
		return
	}

	writeError(c, http.StatusInternalServerError, "an unexpected error occurred", nil)
}

func errorList(appErr *apperrors.AppError) interface{} {
	if len(appErr.Details) == 0 {
		return nil
	}
	list := make([]string, len(appErr.Details))
	copy(list, appErr.Details)
	return list
}

func writeError(c *gin.Context, status int, message string, errs interface{}) {
	if status == http.StatusUnauthorized {
		c.Header("WWW-Authenticate", `Bearer realm="api"`)
	}
	c.JSON(status, Envelope{
		Success: false,
		Message: message,
		Data:    nil,
		Errors:  errs,
	})
}
