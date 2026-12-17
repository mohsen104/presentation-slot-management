// Package sse manages local connections. It never writes to HTTP from broadcaster goroutines.
package sse

import (
	"errors"
	"sync"

	"github.com/google/uuid"
)

var ErrLimit = errors.New("SSE connection limit reached")
var ErrClosed = errors.New("SSE hub stopped")

type Event struct {
	Type string
	Data []byte
}
type Connection struct {
	Messages chan Event
	Done     chan struct{}
	once     sync.Once
	reason   string
}

func (c *Connection) stop(reason string) { c.once.Do(func() { c.reason = reason; close(c.Done) }) }

// Reason is safe after Done is closed, which publishes the final immutable reason.
func (c *Connection) Reason() string { return c.reason }

type Hub struct {
	mu                               sync.RWMutex
	connections                      map[uuid.UUID]map[*Connection]struct{}
	closed                           bool
	total, perUser, maxTotal, buffer int
	dropped                          func()
}

func NewHub(perUser, maxTotal, buffer int, dropped func()) *Hub {
	return &Hub{connections: make(map[uuid.UUID]map[*Connection]struct{}), perUser: perUser, maxTotal: maxTotal, buffer: buffer, dropped: dropped}
}
func (h *Hub) Subscribe(user uuid.UUID) (*Connection, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, ErrClosed
	}
	if h.total >= h.maxTotal || len(h.connections[user]) >= h.perUser {
		return nil, nil, ErrLimit
	}
	c := &Connection{Messages: make(chan Event, h.buffer), Done: make(chan struct{})}
	if h.connections[user] == nil {
		h.connections[user] = make(map[*Connection]struct{})
	}
	h.connections[user][c] = struct{}{}
	h.total++
	var once sync.Once
	return c, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if _, exists := h.connections[user][c]; exists {
				delete(h.connections[user], c)
				h.total--
				if len(h.connections[user]) == 0 {
					delete(h.connections, user)
				}
			}
			c.stop("client")
		})
	}, nil
}
func (h *Hub) send(c *Connection, e Event) {
	select {
	case <-c.Done:
		return
	default:
	}
	select {
	case c.Messages <- e:
	default:
		c.stop("slow")
		if h.dropped != nil {
			h.dropped()
		}
	}
}
func (h *Hub) Publish(users []uuid.UUID, e Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, user := range users {
		for c := range h.connections[user] {
			h.send(c, e)
		}
	}
}
func (h *Hub) SyncAll() {
	h.mu.RLock()
	defer h.mu.RUnlock()
	e := Event{Type: "notification.sync_required", Data: []byte(`{"reason":"redis_reconnected"}`)}
	for _, cs := range h.connections {
		for c := range cs {
			h.send(c, e)
		}
	}
}
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for _, cs := range h.connections {
		for c := range cs {
			c.stop("shutdown")
		}
	}
}
