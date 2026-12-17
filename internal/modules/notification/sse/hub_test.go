package sse

import (
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestIsolationLimitsAndSlowConsumer(t *testing.T) {
	h := NewHub(2, 3, 1, nil)
	a, b := uuid.New(), uuid.New()
	x, ux, err := h.Subscribe(a)
	require.NoError(t, err)
	defer ux()
	y, uy, err := h.Subscribe(a)
	require.NoError(t, err)
	defer uy()
	z, uz, err := h.Subscribe(b)
	require.NoError(t, err)
	defer uz()
	_, _, err = h.Subscribe(a)
	require.ErrorIs(t, err, ErrLimit)
	_, _, err = h.Subscribe(uuid.New())
	require.ErrorIs(t, err, ErrLimit)
	h.Publish([]uuid.UUID{a}, Event{Type: "notification.read"})
	require.Equal(t, "notification.read", (<-x.Messages).Type)
	require.Equal(t, "notification.read", (<-y.Messages).Type)
	select {
	case <-z.Messages:
		t.Fatal("cross-user event leaked")
	default:
	}
	h.Publish([]uuid.UUID{a}, Event{})
	h.Publish([]uuid.UUID{a}, Event{})
	<-x.Done
	require.Equal(t, "slow", x.Reason())
	ux()
	ux()
	h.Close()
	<-z.Done
	require.Equal(t, "shutdown", z.Reason())
	_, _, err = h.Subscribe(b)
	require.ErrorIs(t, err, ErrClosed)
}
func TestConcurrentPublishUnsubscribeAndShutdown(t *testing.T) {
	h := NewHub(1000, 1000, 64, nil)
	a := uuid.New()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, unsub, err := h.Subscribe(a)
			if err == nil {
				h.Publish([]uuid.UUID{a}, Event{})
				unsub()
				unsub()
			}
		}()
	}
	wg.Add(1)
	go func() { defer wg.Done(); h.Close() }()
	wg.Wait()
}
