package validator_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/pkg/validator"
)

func TestDatabaseTextValidation(t *testing.T) {
	require.NoError(t, validator.Text("Développeur café\n東京"))
	for _, s := range []string{"bad\x00name", string([]byte{0xff})} {
		require.Error(t, validator.Text(s))
		require.Error(t, validator.Struct(struct{ Name *string }{&s}))
	}
}
