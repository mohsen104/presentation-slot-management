// Command presentation-organizer grants and revokes presentation organizer access.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/yourorg/presentation-slot-management/internal/modules/presentation"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	email := flag.String("email", "", "Existing account email")
	revoke := flag.Bool("revoke", false, "Revoke organizer privileges")
	flag.Parse()
	target := strings.ToLower(strings.TrimSpace(*email))
	if target == "" || flag.NArg() != 0 {
		return fmt.Errorf("usage: presentation-organizer -email user@example.com [-revoke]")
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load application configuration: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := database.NewPostgres(ctx, cfg.Postgres)
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer db.Close()
	changed, err := presentation.SetOrganizer(ctx, db.Pool, target, !*revoke)
	if err != nil {
		return fmt.Errorf("update organizer: %w", err)
	}
	if *revoke {
		fmt.Println("Organizer access is revoked.")
		return nil
	}
	if !changed {
		return fmt.Errorf("no active account with that email")
	}
	fmt.Println("Organizer access is granted.")
	return nil
}
