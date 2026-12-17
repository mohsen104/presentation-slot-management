package security_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/yourorg/presentation-slot-management/internal/platform/security"
)

func TestJWTManagerIssueAndParse(t *testing.T) {
	t.Parallel()

	manager := security.NewJWTManager("test-secret-at-least-32-characters!", "my-golang", 15*time.Minute)
	userID := uuid.MustParse("018f0000-0000-7000-8000-000000000001")

	token, err := manager.IssueAccessToken(userID)
	require.NoError(t, err)
	require.NotEmpty(t, token)

	parsed, err := manager.ParseAccessToken(token)
	require.NoError(t, err)
	require.Equal(t, userID, parsed)
}

func TestJWTManagerRejectsExpiredToken(t *testing.T) {
	t.Parallel()

	manager := security.NewJWTManager("test-secret-at-least-32-characters!", "my-golang", -time.Minute)
	userID := uuid.MustParse("018f0000-0000-7000-8000-000000000002")

	token, err := manager.IssueAccessToken(userID)
	require.NoError(t, err)

	_, err = manager.ParseAccessToken(token)
	require.Error(t, err)
}

func TestJWTManagerRejectsWrongIssuer(t *testing.T) {
	t.Parallel()

	issuer := security.NewJWTManager("test-secret-at-least-32-characters!", "issuer-a", time.Minute)
	parser := security.NewJWTManager("test-secret-at-least-32-characters!", "issuer-b", time.Minute)
	userID := uuid.MustParse("018f0000-0000-7000-8000-000000000003")

	token, err := issuer.IssueAccessToken(userID)
	require.NoError(t, err)

	_, err = parser.ParseAccessToken(token)
	require.Error(t, err)
}

func TestOpaqueTokenHashIsDeterministicAndNotPlaintext(t *testing.T) {
	t.Parallel()

	token, err := security.NewOpaqueToken()
	require.NoError(t, err)
	require.NotEmpty(t, token)

	hash1 := security.HashToken(token)
	hash2 := security.HashToken(token)
	require.Equal(t, hash1, hash2)
	require.NotEqual(t, token, hash1)
	require.Len(t, hash1, 64)
}
