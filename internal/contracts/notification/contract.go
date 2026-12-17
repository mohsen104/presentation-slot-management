// Package notification is the transport-independent contract shared by feature modules.
package notification

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Target describes a bounded audience. Groups/roles require a product-supplied resolver.
type Target struct {
	Type    string      `json:"type"`
	UserID  uuid.UUID   `json:"user_id,omitempty"`
	UserIDs []uuid.UUID `json:"user_ids,omitempty"`
	Roles   []string    `json:"roles,omitempty"`
	Group   string      `json:"group,omitempty"`
}

func User(id uuid.UUID) Target      { return Target{Type: "user", UserID: id} }
func Users(ids ...uuid.UUID) Target { return Target{Type: "users", UserIDs: ids} }
func Roles(names ...string) Target  { return Target{Type: "role", Roles: names} }
func Group(name string) Target      { return Target{Type: "group", Group: name} }
func All() Target                   { return Target{Type: "all"} }

// SendInput persists immutable shared content and an independent inbox entry per recipient.
// IdempotencyKey is project-wide. Reusing it for different input is a conflict.
type SendInput struct {
	Target         Target         `json:"target"`
	Title          string         `json:"title"`
	Body           string         `json:"body"`
	Type           string         `json:"type"`
	Priority       string         `json:"priority"`
	Data           map[string]any `json:"data,omitempty"`
	Source         string         `json:"source"`
	CreatedBy      *uuid.UUID     `json:"-"`
	ExpiresAt      *time.Time     `json:"expires_at,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
}
type Sender interface {
	Send(context.Context, SendInput) (uuid.UUID, error)
}
type RecipientResolver interface {
	Resolve(context.Context, Target) ([]uuid.UUID, error)
}
type AdminAuthorizer interface {
	CanManageNotifications(context.Context, uuid.UUID) (bool, error)
}
