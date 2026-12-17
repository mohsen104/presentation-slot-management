package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/profiling"
)

func freeAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	return addr
}
func bareServer(addr string) *Server {
	return &Server{httpServer: &http.Server{Addr: addr, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })}, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), shutdownTimeout: time.Second}
}
func await(t *testing.T, url string) {
	t.Helper()
	client := &http.Client{Timeout: 100 * time.Millisecond}
	require.Eventually(t, func() bool {
		res, err := client.Get(url)
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == 200
	}, 2*time.Second, 10*time.Millisecond)
}

func TestAPIAndProfilerShutdownTogether(t *testing.T) {
	apiAddr, profileAddr := freeAddress(t), freeAddress(t)
	server := bareServer(apiAddr)
	server.pprofConfig = config.PprofConfig{Enabled: true, Address: profileAddr}
	server.pprofServer = profiling.NewServer(server.pprofConfig)
	done := make(chan error, 1)
	go func() { done <- server.Start() }()
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })
	await(t, "http://"+apiAddr)
	await(t, "http://"+profileAddr+"/debug/pprof/")
	require.NoError(t, server.Shutdown(context.Background()))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("server did not stop")
	}
	for _, addr := range []string{apiAddr, profileAddr} {
		ln, err := net.Listen("tcp", addr)
		require.NoError(t, err)
		require.NoError(t, ln.Close())
	}
}
func TestProfilingBindFailureReleasesAPIListener(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer held.Close()
	addr := freeAddress(t)
	server := bareServer(addr)
	server.pprofServer = profiling.NewServer(config.PprofConfig{Address: held.Addr().String()})
	require.Error(t, server.Start())
	ln, err := net.Listen("tcp", addr)
	require.NoError(t, err)
	require.NoError(t, ln.Close())
}
func TestDefaultServerHasNoProfiler(t *testing.T) {
	addr := freeAddress(t)
	server := bareServer(addr)
	require.Nil(t, server.pprofServer)
	done := make(chan error, 1)
	go func() { done <- server.Start() }()
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })
	await(t, "http://"+addr)
	require.NoError(t, server.Shutdown(context.Background()))
	require.NoError(t, <-done)
}
