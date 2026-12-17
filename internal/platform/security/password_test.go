package security_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
)

func TestPasswordHashAndMalformedParameters(t *testing.T) {
	hash, err := security.HashPassword("test-password-12345")
	require.NoError(t, err)
	require.NoError(t, security.ComparePassword(hash, "test-password-12345"))
	require.Error(t, security.ComparePassword(hash, "wrong"))
	require.False(t, security.NeedsRehash(hash))
	for _, hash := range []string{"invalid", "$argon2id$v=19$m=1,t=1,p=1$YWJjZA$YWJjZA", "$argon2id$v=1$m=19456,t=2,p=1$YWJjZA$YWJjZA", "$argon2id$v=19$m=4294967295,t=1,p=1$YWJjZA$YWJjZA"} {
		require.NotPanics(t, func() { require.Error(t, security.ComparePassword(hash, "value")) })
	}
}
