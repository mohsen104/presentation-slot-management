package middleware

// Header names and context keys used for request tracing. Centralized here
// so every middleware and downstream consumer references the same values.
const (
	HeaderRequestID     = "X-Request-Id"
	HeaderCorrelationID = "X-Correlation-Id"
	HeaderAuthorization = "Authorization"

	ContextKeyRequestID       = "request_id"
	ContextKeyCorrelationID   = "correlation_id"
	ContextKeyUserID          = "user_id"
	ContextKeyAccessExpiresAt = "access_expires_at"
)
