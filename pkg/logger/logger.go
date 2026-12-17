// Package logger provides a structured, JSON-based application logger
// built on the standard library's slog package.
package logger

import (
	"log/slog"
	"os"
	"strings"
)

// New creates a new structured JSON logger for the given level.
// Accepted levels: debug, info, warn, error (case-insensitive).
// Unknown levels default to info.
func New(level string) *slog.Logger {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level:     parseLevel(level),
		AddSource: false,
	})

	return slog.New(handler)
}

func parseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
