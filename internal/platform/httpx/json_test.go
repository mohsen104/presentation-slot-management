package httpx_test

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/httpx"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

func TestRejectInvalidUTF8BeforeJSONReplacement(t *testing.T) {
	r := gin.New()
	r.POST("/", func(c *gin.Context) {
		var body struct {
			Name string `json:"name"`
		}
		if err := httpx.BindJSON(c, &body); err != nil {
			response.Error(c, err)
			return
		}
		c.Status(200)
	})
	out := httptest.NewRecorder()
	payload := append([]byte(`{"name":"`), 0xff)
	payload = append(payload, []byte(`"}`)...)
	r.ServeHTTP(out, httptest.NewRequest("POST", "/", bytes.NewReader(payload)))
	require.Equal(t, 400, out.Code)
}
