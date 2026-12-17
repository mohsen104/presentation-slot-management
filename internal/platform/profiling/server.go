// Package profiling exposes Go runtime profiles on a dedicated HTTP server.
package profiling

import (
	"net/http"
	"net/http/pprof"
	"runtime"
	"time"

	"github.com/yourorg/presentation-slot-management/internal/platform/config"
)

// NewServer builds an isolated diagnostics server without the default HTTP mux.
// The caller starts it only when profiling is explicitly enabled.
func NewServer(cfg config.PprofConfig) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	return &http.Server{
		Addr: cfg.Address, Handler: mux, ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
		// CPU/trace collection can legitimately exceed the API write timeout.
		WriteTimeout: 0,
	}
}

// ConfigureSampling enables optional block/mutex sampling for this process.
// Rates of zero keep the corresponding sampler disabled.
func ConfigureSampling(cfg config.PprofConfig) {
	runtime.SetBlockProfileRate(cfg.BlockProfileRate)
	runtime.SetMutexProfileFraction(cfg.MutexProfileFraction)
}
