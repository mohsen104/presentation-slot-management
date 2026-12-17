package profiling_test

import (
	"compress/gzip"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/profiling"
)

func TestDedicatedHandlerProfiles(t *testing.T) {
	server := profiling.NewServer(config.PprofConfig{Address: "127.0.0.1:6060"})
	require.Zero(t, server.WriteTimeout)
	for _, name := range []string{"heap", "allocs", "goroutine", "block", "mutex", "threadcreate"} {
		t.Run(name, func(t *testing.T) {
			out := httptest.NewRecorder()
			server.Handler.ServeHTTP(out, httptest.NewRequest("GET", "/debug/pprof/"+name, nil))
			require.Equal(t, 200, out.Code)
			reader, err := gzip.NewReader(out.Body)
			require.NoError(t, err)
			data, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.NotEmpty(t, data)
			require.NoError(t, reader.Close())
		})
	}
	for _, tc := range []struct {
		method, path string
		code         int
	}{{"GET", "/debug/pprof/", 200}, {"GET", "/debug/pprof/goroutine?debug=1", 200}, {"GET", "/debug/pprof/symbol", 200}, {"GET", "/api/v1/users", 404}, {"GET", "/debug/pprof/unknown", 404}, {"POST", "/debug/pprof/profile", 405}} {
		out := httptest.NewRecorder()
		server.Handler.ServeHTTP(out, httptest.NewRequest(tc.method, tc.path, nil))
		require.Equal(t, tc.code, out.Code, tc.path)
	}
}
