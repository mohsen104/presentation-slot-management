package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/profiling"
)

// Server wraps the HTTP server lifecycle: engine construction happens in
// NewRouter, while Start/Shutdown handle graceful runtime behavior.
type Server struct {
	backgroundTasks []func(context.Context)
	httpServer      *http.Server
	pprofServer     *http.Server
	pprofConfig     config.PprofConfig
	logger          *slog.Logger
	shutdownTimeout time.Duration
	closeStreams    func()
}

// NewServer constructs a Server from the application dependencies.
func NewServer(a *App) *Server {
	engine := NewRouter(a)

	httpServer := &http.Server{
		Addr:              fmt.Sprintf(":%s", a.Config.HTTP.Port),
		Handler:           engine,
		ReadTimeout:       a.Config.HTTP.ReadTimeout,
		ReadHeaderTimeout: a.Config.HTTP.ReadHeaderTimeout,
		WriteTimeout:      a.Config.HTTP.WriteTimeout,
		IdleTimeout:       a.Config.HTTP.IdleTimeout,
	}

	var pprofServer *http.Server
	if a.Config.Pprof.Enabled {
		pprofServer = profiling.NewServer(a.Config.Pprof)
	}
	closeStreams := func() {}
	if a.Notifications != nil {
		closeStreams = a.Notifications.Hub.Close
	}
	return &Server{
		closeStreams:    closeStreams,
		backgroundTasks: a.BackgroundTasks,
		pprofServer:     pprofServer, pprofConfig: a.Config.Pprof,
		httpServer:      httpServer,
		logger:          a.Logger,
		shutdownTimeout: a.Config.HTTP.ShutdownTimeout,
	}
}

// Start begins serving HTTP requests. It blocks until the server stops,
// returning nil on a clean shutdown (triggered via Shutdown).
func (s *Server) Start() error {
	servers := []*http.Server{s.httpServer}
	if s.pprofServer != nil {
		servers = append(servers, s.pprofServer)
	}
	listeners := make([]net.Listener, 0, len(servers))
	// Bind every port before serving; a profiling bind failure cannot leave
	// a partially started API or an unobserved background goroutine.
	for _, server := range servers {
		listener, err := net.Listen("tcp", server.Addr)
		if err != nil {
			for _, open := range listeners {
				_ = open.Close()
			}
			return fmt.Errorf("server: listen %s: %w", server.Addr, err)
		}
		listeners = append(listeners, listener)
	}
	if s.pprofServer != nil {
		profiling.ConfigureSampling(s.pprofConfig)
	}
	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	for _, run := range s.backgroundTasks {
		workers.Add(1)
		go func(run func(context.Context)) { defer workers.Done(); run(workerCtx) }(run)
	}
	defer func() { cancelWorkers(); workers.Wait() }()
	results := make(chan error, len(servers))
	for i, server := range servers {
		listener := listeners[i]
		s.logger.Info("starting http listener", slog.String("addr", listener.Addr().String()), slog.Bool("profiling", server == s.pprofServer))
		go func(server *http.Server, listener net.Listener) { results <- server.Serve(listener) }(server, listener)
	}
	err := <-results
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	for _, server := range servers {
		_ = server.Close()
	}
	return fmt.Errorf("server: serving failed: %w", err)
}

// Shutdown gracefully stops the HTTP server, allowing in-flight requests to
// complete within the configured shutdown timeout.
func (s *Server) Shutdown(ctx context.Context) error {
	shutdownCtx, cancel := context.WithTimeout(ctx, s.shutdownTimeout)
	defer cancel()

	s.logger.Info("shutting down http server")
	if s.closeStreams != nil {
		s.closeStreams()
	}

	servers := []*http.Server{s.httpServer}
	if s.pprofServer != nil {
		servers = append(servers, s.pprofServer)
	}
	var wg sync.WaitGroup
	failures := make(chan error, len(servers))
	for _, server := range servers {
		wg.Add(1)
		go func(server *http.Server) {
			defer wg.Done()
			if err := server.Shutdown(shutdownCtx); err != nil {
				_ = server.Close()
				failures <- fmt.Errorf("shutdown %s: %w", server.Addr, err)
			}
		}(server)
	}
	wg.Wait()
	close(failures)
	var combined error
	for err := range failures {
		combined = errors.Join(combined, err)
	}
	return combined
}
