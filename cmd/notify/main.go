// notify sends an in-app notification from trusted operator stdin, without exposing a send API.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"
	"unicode/utf8"

	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/modules/notification"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
)

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !cfg.Notification.Enabled {
		return fmt.Errorf("notifications are disabled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var in contract.SendInput
	// Read the complete bounded document, so oversized/trailing input fails before any write.
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 65537))
	if err != nil {
		return err
	}
	if len(raw) > 65536 {
		return fmt.Errorf("input exceeds 64KiB")
	}
	if !json.Valid(raw) || !utf8.Valid(raw) {
		return fmt.Errorf("input must contain one valid UTF-8 JSON document")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&in); err != nil {
		return fmt.Errorf("invalid notification JSON: %w", err)
	}
	db, err := database.NewPostgres(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer db.Close()
	c, err := cache.NewCache(ctx, cfg.Redis)
	if err != nil {
		return err
	}
	defer c.Close()
	m := notification.NewModule(db.Pool, c, database.NewTxManager(db.Pool), cfg.Notification, slog.Default(), nil, nil)
	defer m.Hub.Close()
	id, err := m.Service.Send(ctx, in)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"id": id})
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "notify:", err)
		os.Exit(1)
	}
}
