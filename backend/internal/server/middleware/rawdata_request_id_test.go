package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRawdataClientRequestIDUsesOnlyClientHeaders(t *testing.T) {
	header := http.Header{}
	require.Empty(t, rawdataClientRequestID(header))
	header.Set("X-Client-Request-ID", " client-2 ")
	require.Equal(t, "client-2", rawdataClientRequestID(header))
	header.Set("X-Request-ID", "client-1")
	require.Equal(t, "client-1", rawdataClientRequestID(header))
}

func TestRawdataClientRequestIDIgnoresGatewayGeneratedIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestLogger(), ClientRequestID())
	router.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, rawdataClientRequestID(c.Request.Header))
	})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	// The gateway still issues its own IDs to the client, but they are not captured.
	require.NotEmpty(t, w.Header().Get("X-Request-ID"))
	require.Empty(t, w.Body.String())
}
