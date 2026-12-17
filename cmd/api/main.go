// Command api is the entrypoint for the HTTP API server.
//
//	@title			Presentation Slot Management
//	@version		1.0
//	@description	Schedule presentation slots, manage reservations and automatically promote waitlisted presenters.
//	@BasePath		/api/v1
//
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Enter Bearer followed by an access token.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/yourorg/presentation-slot-management/internal/app"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	application, err := app.New(ctx)
	if err != nil {
		slog.Error("failed to initialize application", slog.String("error", err.Error()))
		return 1
	}
	defer application.Close()

	application.Logger.Info("application initialized",
		slog.String("environment", string(application.Config.App.Environment)),
		slog.String("version", application.Config.App.Version),
	)

	httpServer := app.NewServer(application)

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- httpServer.Start()
	}()

	serverStopped := false
	select {
	case err := <-serverErr:
		serverStopped = true
		if err != nil {
			application.Logger.Error("http server error", slog.String("error", err.Error()))
			return 1
		}
	case <-ctx.Done():
		application.Logger.Info("shutdown signal received")
	}

	shutdownCtx := context.Background()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		application.Logger.Error("failed to shut down http server gracefully", slog.String("error", err.Error()))
		return 1
	}

	if !serverStopped {
		if err := <-serverErr; err != nil {
			application.Logger.Error("server stopped with error", slog.String("error", err.Error()))
			return 1
		}
	}
	application.Logger.Info("application stopped gracefully")

	return 0
}
