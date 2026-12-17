// Package errors provides application-level error types that are safe to
// map to HTTP responses without leaking internal implementation details.
package errors

import (
	"errors"
	"net/http"
)

// ErrorType categorizes an AppError for HTTP status mapping.
type ErrorType string

// ErrorType values represent the categories of application errors.
const (
	TypeUnavailable     ErrorType = "SERVICE_UNAVAILABLE"
	TypePayloadTooLarge ErrorType = "PAYLOAD_TOO_LARGE"
	TypeValidation      ErrorType = "VALIDATION_ERROR"
	TypeNotFound        ErrorType = "NOT_FOUND"
	TypeConflict        ErrorType = "CONFLICT"
	TypeUnauthorized    ErrorType = "UNAUTHORIZED"
	TypeForbidden       ErrorType = "FORBIDDEN"
	TypeInternal        ErrorType = "INTERNAL_ERROR"
	TypeBadRequest      ErrorType = "BAD_REQUEST"
)

// AppError is the canonical application error. Handlers translate AppError
// instances into the standard API error response; every other error is
// treated as an unexpected internal error and never exposed to clients.
type AppError struct {
	Type    ErrorType
	Message string
	Details []string
	// cause holds the wrapped underlying error for logging purposes only.
	// It is intentionally never serialized to the client.
	cause error
}

// Error implements the error interface.
func (e *AppError) Error() string {
	if e.cause != nil {
		return e.Message + ": " + e.cause.Error()
	}
	return e.Message
}

// Unwrap allows errors.Is / errors.As to reach the wrapped cause.
func (e *AppError) Unwrap() error {
	return e.cause
}

// WithCause attaches an underlying error for internal logging without
// exposing it to API clients.
func (e *AppError) WithCause(cause error) *AppError {
	e.cause = cause
	return e
}

// NewValidationError creates a validation error with field-level details.
func NewValidationError(message string, details ...string) *AppError {
	return &AppError{Type: TypeValidation, Message: message, Details: details}
}

// NewNotFoundError creates a not-found error.
func NewNotFoundError(message string) *AppError {
	return &AppError{Type: TypeNotFound, Message: message}
}

// NewConflictError creates a conflict error (e.g. duplicate resource).
func NewConflictError(message string) *AppError {
	return &AppError{Type: TypeConflict, Message: message}
}

// NewUnauthorizedError creates an unauthorized (authentication) error.
func NewUnauthorizedError(message string) *AppError {
	return &AppError{Type: TypeUnauthorized, Message: message}
}

// NewForbiddenError creates a forbidden (authorization) error.
func NewForbiddenError(message string) *AppError {
	return &AppError{Type: TypeForbidden, Message: message}
}

// NewInternalError creates an internal server error. The cause is retained
// for logging but the client only ever sees a generic message.
func NewInternalError(cause error) *AppError {
	return &AppError{
		Type:    TypeInternal,
		Message: "an unexpected error occurred",
		cause:   cause,
	}
}

// NewBadRequestError creates a generic bad request error.
func NewBadRequestError(message string) *AppError {
	return &AppError{Type: TypeBadRequest, Message: message}
}

// HTTPStatus maps an ErrorType to its corresponding HTTP status code.
func HTTPStatus(t ErrorType) int {
	switch t {
	case TypeUnavailable:
		return http.StatusServiceUnavailable
	case TypePayloadTooLarge:
		return http.StatusRequestEntityTooLarge
	case TypeValidation, TypeBadRequest:
		return http.StatusBadRequest
	case TypeUnauthorized:
		return http.StatusUnauthorized
	case TypeForbidden:
		return http.StatusForbidden
	case TypeNotFound:
		return http.StatusNotFound
	case TypeConflict:
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

// As is a convenience wrapper around errors.As for *AppError.
func As(err error, target **AppError) bool {
	return errors.As(err, target)
}

// Cause returns the underlying wrapped error, if any, for logging purposes.
func (e *AppError) Cause() error {
	return e.cause
}
