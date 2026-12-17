package notification

import (
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
)

func TestNormalizationAndRejectedInput(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	base := contract.SendInput{Target: contract.Users(a, b, a), Title: " Hi ", Body: "Hello", Data: map[string]any{"action_url": "/inbox"}}
	normalized, _, hash, err := normalize(base, 100)
	require.NoError(t, err)
	require.Equal(t, "Hi", normalized.Title)
	require.Len(t, normalized.Target.UserIDs, 2)
	base.Target = contract.Users(b, a)
	_, _, other, err := normalize(base, 100)
	require.NoError(t, err)
	require.Equal(t, hash, other)
	for _, path := range []string{"https://example.com", "//example.com", "/\\example.com", "/%2fexample.com", "/%5cexample.com", "/%00"} {
		bad := base
		bad.Data = map[string]any{"action_url": path}
		_, _, _, err = normalize(bad, 100)
		require.Error(t, err, path)
	}
	for _, data := range []map[string]any{{"text": "bad\x00"}, {"text": string([]byte{0xff})}, {"number": math.Inf(1)}, {"nested": []any{map[string]any{"x": "bad\x00"}}}} {
		bad := base
		bad.Data = data
		_, _, _, err = normalize(bad, 100)
		require.Error(t, err)
	}

	for _, raw := range []string{"bad", "e30", "eyJ0IjpudWxsLCJpIjpudWxsfQ"} {
		_, err := parseCursor(raw)
		require.Error(t, err)
	}
}
