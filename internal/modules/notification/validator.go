package notification

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

type cursor struct {
	Time *time.Time `json:"t"`
	ID   *uuid.UUID `json:"i"`
}

func encodeCursor(t time.Time, id uuid.UUID) string {
	b, _ := json.Marshal(cursor{Time: &t, ID: &id})
	return base64.RawURLEncoding.EncodeToString(b)
}
func parseCursor(raw string) (cursor, error) {
	if raw == "" {
		return cursor{}, nil
	}
	if len(raw) > 256 {
		return cursor{}, apperrors.NewBadRequestError("invalid cursor")
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	var c cursor
	if err != nil || json.Unmarshal(b, &c) != nil || c.Time == nil || c.ID == nil || c.ID != nil && *c.ID == uuid.Nil || c.Time != nil && c.Time.IsZero() {
		return cursor{}, apperrors.NewBadRequestError("invalid cursor")
	}
	return c, nil
}
func listInput(in ListRequest, cfg config.NotificationConfig) (ListRequest, cursor, error) {
	if in.Limit == 0 {
		in.Limit = cfg.DefaultPageSize
	}
	if in.Limit < 1 || in.Limit > cfg.MaxPageSize {
		return in, cursor{}, apperrors.NewBadRequestError("invalid page size")
	}
	in.Type = strings.TrimSpace(in.Type)
	in.Source = strings.TrimSpace(in.Source)
	if err := validator.Text(in.Type, in.Source); err != nil {
		return in, cursor{}, err
	}
	if len(in.Type) > 50 || len(in.Source) > 100 {
		return in, cursor{}, apperrors.NewBadRequestError("invalid filter")
	}
	c, err := parseCursor(in.Cursor)
	return in, c, err
}
func cleanIDs(ids []uuid.UUID, max int) ([]uuid.UUID, error) {
	if len(ids) < 1 || len(ids) > max {
		return nil, apperrors.NewValidationError("recipient count exceeds configured limit or is empty")
	}
	unique := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			return nil, apperrors.NewValidationError("invalid recipient")
		}
		unique[id] = struct{}{}
	}
	out := make([]uuid.UUID, 0, len(unique))
	for id := range unique {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}
func normalize(in contract.SendInput, max int) (contract.SendInput, []byte, string, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Source = strings.TrimSpace(in.Source)
	in.Type = strings.TrimSpace(in.Type)
	in.Priority = strings.TrimSpace(in.Priority)
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	if in.Type == "" {
		in.Type = "info"
	}
	if in.Priority == "" {
		in.Priority = "normal"
	}
	if in.Source == "" {
		in.Source = "system"
	}
	if err := validator.Text(in.Title, in.Body, in.Source, in.IdempotencyKey); err != nil {
		return in, nil, "", err
	}
	if utf8.RuneCountInString(in.Title) < 1 || utf8.RuneCountInString(in.Title) > 255 || strings.TrimSpace(in.Body) == "" || utf8.RuneCountInString(in.Body) > 8000 || utf8.RuneCountInString(in.Source) > 100 || utf8.RuneCountInString(in.IdempotencyKey) > 200 {
		return in, nil, "", apperrors.NewValidationError("invalid notification text length")
	}
	if !oneOf(in.Type, "info", "success", "warning", "error", "system") || !oneOf(in.Priority, "low", "normal", "high", "urgent") {
		return in, nil, "", apperrors.NewValidationError("invalid notification type or priority")
	}

	if in.CreatedBy != nil && *in.CreatedBy == uuid.Nil {
		return in, nil, "", apperrors.NewValidationError("invalid creator")
	}
	if in.Data == nil {
		in.Data = map[string]any{}
	}
	data, err := json.Marshal(in.Data)
	if err != nil || len(data) > 16384 {
		return in, nil, "", apperrors.NewValidationError("data must be valid JSON of at most 16KiB")
	}
	// Round-trip validates all nested keys/text and makes subsequent hashing immutable.
	var value any
	if !validJSONText(in.Data) || json.Unmarshal(data, &value) != nil || !validJSONText(value) {
		return in, nil, "", apperrors.NewValidationError("invalid notification data")
	}
	in.Data = value.(map[string]any)
	if action, ok := in.Data["action_url"]; ok {
		path, ok := action.(string)
		u, err := url.Parse(path)
		if !ok || err != nil || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n\x00") || u != nil && (u.IsAbs() || u.Host != "" || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\\\r\n\x00")) {
			return in, nil, "", apperrors.NewValidationError("action_url must be an internal path")
		}
	}
	t := in.Target
	switch t.Type {
	case "user":
		if t.UserID == uuid.Nil || len(t.UserIDs) > 0 || len(t.Roles) > 0 || t.Group != "" {
			return in, nil, "", apperrors.NewValidationError("invalid user target")
		}
	case "users":
		ids, err := cleanIDs(t.UserIDs, max)
		if err != nil {
			return in, nil, "", err
		}
		if t.UserID != uuid.Nil || len(t.Roles) > 0 || t.Group != "" {
			return in, nil, "", apperrors.NewValidationError("ambiguous target")
		}
		t.UserIDs = ids
	case "all":
		if t.UserID != uuid.Nil || len(t.UserIDs) > 0 || len(t.Roles) > 0 || t.Group != "" {
			return in, nil, "", apperrors.NewValidationError("ambiguous target")
		}
	case "role":
		if len(t.Roles) == 0 || len(t.Roles) > 100 || t.Group != "" || t.UserID != uuid.Nil || len(t.UserIDs) > 0 {
			return in, nil, "", apperrors.NewValidationError("invalid role target")
		}
		t.Roles = append([]string(nil), t.Roles...)
		sort.Strings(t.Roles)
		for _, v := range t.Roles {
			if v == "" || len(v) > 100 || validator.Text(v) != nil {
				return in, nil, "", apperrors.NewValidationError("invalid role target")
			}
		}
	case "group":
		if t.Group == "" || len(t.Group) > 100 || t.UserID != uuid.Nil || len(t.UserIDs) > 0 || len(t.Roles) > 0 || validator.Text(t.Group) != nil {
			return in, nil, "", apperrors.NewValidationError("invalid group target")
		}
	default:
		return in, nil, "", apperrors.NewValidationError("invalid target type")
	}
	in.Target = t
	// CreatedBy is excluded from wire JSON but participates in idempotency ownership.
	raw, _ := json.Marshal(struct {
		Input   contract.SendInput
		Creator *uuid.UUID
	}{in, in.CreatedBy})
	sum := sha256.Sum256(raw)
	return in, data, hex.EncodeToString(sum[:]), nil
}
func oneOf(s string, items ...string) bool {
	for _, v := range items {
		if s == v {
			return true
		}
	}
	return false
}
func validJSONText(v any) bool {
	switch x := v.(type) {
	case string:
		return validator.Text(x) == nil
	case []any:
		for _, e := range x {
			if !validJSONText(e) {
				return false
			}
		}
	case map[string]any:
		for k, e := range x {
			if validator.Text(k) != nil || !validJSONText(e) {
				return false
			}
		}
	}
	return true
}
