package notification

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
)

// SendInput is the same public Go contract used by product modules.
type SendInput = contract.SendInput
type Target = contract.Target

func User(id uuid.UUID) Target      { return contract.User(id) }
func Users(ids ...uuid.UUID) Target { return contract.Users(ids...) }
func Roles(names ...string) Target  { return contract.Roles(names...) }
func Group(name string) Target      { return contract.Group(name) }
func All() Target                   { return contract.All() }

const (
	TypeInfo    = "info"
	TypeSuccess = "success"
	TypeWarning = "warning"
	TypeError   = "error"
	TypeSystem  = "system"
)

type Response struct {
	ID        uuid.UUID       `json:"id"`
	Title     string          `json:"title"`
	Body      string          `json:"body"`
	Type      string          `json:"type"`
	Priority  string          `json:"priority"`
	Data      json.RawMessage `json:"data" swaggertype:"object"`
	Source    string          `json:"source"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt *time.Time      `json:"expires_at"`
	ReadAt    *time.Time      `json:"read_at"`
}
type ListRequest struct {
	Cursor string `form:"cursor"`
	Limit  int    `form:"limit"`
	Unread *bool  `form:"unread"`
	Type   string `form:"type"`
	Source string `form:"source"`
}
type Page struct {
	Items      []Response `json:"items"`
	NextCursor string     `json:"next_cursor,omitempty"`
	HasMore    bool       `json:"has_more"`
}
type ReadManyRequest struct {
	IDs []uuid.UUID `json:"ids"`
}
type RecipientResponse struct {
	UserID    uuid.UUID  `json:"user_id"`
	ReadAt    *time.Time `json:"read_at"`
	DeletedAt *time.Time `json:"deleted_at"`
	CreatedAt time.Time  `json:"created_at"`
	cursorID  uuid.UUID
}
type RecipientPage struct {
	Items      []RecipientResponse `json:"items"`
	NextCursor string              `json:"next_cursor,omitempty"`
	HasMore    bool                `json:"has_more"`
}

func responseOf(n stored) Response {
	return Response{ID: n.ID, Title: n.Title, Body: n.Body, Type: n.Type, Priority: n.Priority, Data: n.Data, Source: n.Source, CreatedAt: n.CreatedAt, ExpiresAt: n.ExpiresAt, ReadAt: n.ReadAt}
}

// SendRequest is the management transport DTO; feature modules use the independent SendInput contract.
type SendRequest struct {
	Target         TargetRequest  `json:"target" binding:"required"`
	Title          string         `json:"title" binding:"required" maxLength:"255"`
	Body           string         `json:"body" binding:"required" maxLength:"8000"`
	Type           string         `json:"type" enums:"info,success,warning,error,system" default:"info"`
	Priority       string         `json:"priority" enums:"low,normal,high,urgent" default:"normal"`
	Data           map[string]any `json:"data,omitempty"`
	Source         string         `json:"source" maxLength:"100"`
	ExpiresAt      *time.Time     `json:"expires_at,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty" maxLength:"200"`
}
type TargetRequest struct {
	Type    string      `json:"type" binding:"required" enums:"user,users,all,group,role"`
	UserID  uuid.UUID   `json:"user_id,omitempty" format:"uuid"`
	UserIDs []uuid.UUID `json:"user_ids,omitempty"`
	Roles   []string    `json:"roles,omitempty"`
	Group   string      `json:"group,omitempty"`
}

func (r SendRequest) input(actor uuid.UUID) contract.SendInput {
	return contract.SendInput{Target: contract.Target{Type: r.Target.Type, UserID: r.Target.UserID, UserIDs: r.Target.UserIDs, Roles: r.Target.Roles, Group: r.Target.Group}, Title: r.Title, Body: r.Body, Type: r.Type, Priority: r.Priority, Data: r.Data, Source: r.Source, ExpiresAt: r.ExpiresAt, IdempotencyKey: r.IdempotencyKey, CreatedBy: &actor}
}
