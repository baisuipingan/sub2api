package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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

func TestRawdataRequestIDGeneratesCodexFormatWhenNoIdentityExists(t *testing.T) {
	requestID := rawdataRequestID(http.Header{}, nil, context.Background())
	parsed, err := uuid.Parse(requestID)
	require.NoError(t, err)
	require.Equal(t, uuid.Version(7), parsed.Version())
}
