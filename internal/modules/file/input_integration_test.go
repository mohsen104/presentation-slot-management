package file_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInvalidTextIsClientError(t *testing.T) {
	h := setup(t)
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/api/v1/items", `{"name":"bad\u0000name","description":"ok"}`},
		{"PATCH", "/api/v1/users/" + h.owner.String(), `{"name":"bad\u0000name"}`},
		{"GET", "/api/v1/items?search=%00", ""},
		{"GET", "/api/v1/files?mime=%00", ""},
	} {
		out := h.request(tc.method, tc.path, h.token, []byte(tc.body), "application/json")
		t.Logf("%s %s: %d %s", tc.method, tc.path, out.Code, out.Body.String())
		require.Equal(t, 400, out.Code)
	}
}
