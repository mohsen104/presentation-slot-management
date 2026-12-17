// Package notification implements persistent in-app notifications and ephemeral synchronization.
package notification

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type stored struct {
	ID                                               uuid.UUID
	Title, Body, Type, Priority, Source, RequestHash string
	Data                                             json.RawMessage
	CreatedBy                                        *uuid.UUID
	CreatedAt                                        time.Time
	ExpiresAt                                        *time.Time
	IdempotencyKey                                   *string
	ReadAt, DeletedAt                                *time.Time
	RecipientID                                      uuid.UUID
	ReceivedAt                                       time.Time
}
