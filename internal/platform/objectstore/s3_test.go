package objectstore_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/objectstore"
)

func TestStreamingUsesCallerDeadlineNotHeaderTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write([]byte("hello"))
		w.(http.Flusher).Flush()
		select {
		case <-time.After(120 * time.Millisecond):
			_, _ = w.Write([]byte("world"))
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	store := objectstore.New(config.StorageConfig{Endpoint: server.URL, Region: "us-east-1", Bucket: "audit", AccessKey: "audit", SecretKey: "auditsecret", RequestTimeout: 50 * time.Millisecond})
	body, err := store.Get(context.Background(), "object")
	require.NoError(t, err)
	data, err := io.ReadAll(body)
	body.Close()
	require.NoError(t, err)
	require.Equal(t, "helloworld", string(data))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	body, err = store.Get(ctx, "object")
	require.NoError(t, err)
	_, err = io.ReadAll(body)
	body.Close()
	require.Error(t, err)
}
