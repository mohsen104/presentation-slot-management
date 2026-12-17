package pagination_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/pkg/pagination"
)

func TestOffsetDoesNotOverflowSQLInteger(t *testing.T) {
	r := pagination.Request{Page: int(^uint(0) >> 1), Limit: 100}
	r.Normalize()
	require.LessOrEqual(t, r.Offset(), pagination.MaxOffset)
	require.GreaterOrEqual(t, r.Offset(), 0)
}
