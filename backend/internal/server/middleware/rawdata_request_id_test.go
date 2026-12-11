package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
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
	// Gateway-issued IDs must not be mistaken for ones the client sent; they are
	// only used later as rawdataRequestID's last fallback.
	require.NotEmpty(t, w.Header().Get("X-Request-ID"))
	require.Empty(t, w.Body.String())
}

func TestRawdataRequestIDUsesCodexThreadIdentityBeforeGatewayFallback(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "gateway-generated")

	header := http.Header{}
	header.Set("thread-id", "codex-thread")
	require.Equal(t, "codex-thread", rawdataRequestID(header, nil, ctx))

	header = http.Header{}
	body := json.RawMessage(`{"client_metadata":{"thread_id":"codex-body-thread"}}`)
	require.Equal(t, "codex-body-thread", rawdataRequestID(header, body, ctx))

	require.Equal(t, "gateway-generated", rawdataRequestID(header, nil, ctx))
}

// Mirrors the gateway routes, where ClientRequestID always runs before capture:
// without any client identity, the archived ID is the one echoed to the client.
func TestRawdataRequestIDFallsBackToEchoedClientRequestID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(RequestLogger(), ClientRequestID())
	router.POST("/", func(c *gin.Context) {
		c.String(http.StatusOK, rawdataRequestID(c.Request.Header, nil, c.Request.Context()))
	})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
	require.NotEmpty(t, w.Body.String())
	require.Equal(t, w.Header().Get("X-Client-Request-ID"), w.Body.String())
}

func TestRawdataRequestIDIsEmptyWithoutAnyIdentity(t *testing.T) {
	require.Empty(t, rawdataRequestID(http.Header{}, nil, context.Background()))
}
