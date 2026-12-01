package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestBrowserModelOperationAcceptsClientFunctionTranscript(t *testing.T) {
	body := []byte(`{"model":"Sol","store":false,"stream":true,"reasoning":{"effort":"medium"},"include":["reasoning.encrypted_content"],"tools":[{"type":"function","name":"read_document","parameters":{"type":"object"}}],"input":[{"role":"developer","content":"system"},{"type":"reasoning","encrypted_content":"opaque"},{"type":"function_call","call_id":"call_1","name":"read_document","arguments":"{}"},{"type":"function_call_output","call_id":"call_1","output":"document"}]}`)
	model, err := browserModelRequestModel(body)
	require.NoError(t, err)
	require.Equal(t, "Sol", model)
}

func TestBrowserModelOperationRejectsServerOwnedContinuationsAndTools(t *testing.T) {
	for _, body := range []string{
		`{"model":"Sol","stream":true,"input":"hi"}`,
		`{"model":"Sol","stream":true,"store":true,"input":"hi"}`,
		`{"model":"Sol","stream":true,"store":false,"store":true,"input":"hi"}`,
		`{"model":"Sol","stream":true,"store":false,"input":"hi","background":true}`,
		`{"model":"Sol","stream":true,"store":false,"input":"hi","tools":[{"type":"web_search"}]}`,
		`{"model":"Sol","stream":true,"store":false,"input":"hi","tools":[{"type":"function","type":"computer_use"}]}`,
		`{"model":"Sol","stream":true,"store":false,"input":"hi","tool_choice":{"type":"mcp"}}`,
		`{"model":"Sol","stream":true,"store":false,"input":"hi","previous_response_id":"resp_a"}`,
		`{"model":"Sol","stream":true,"store":false,"input":[{"type":"item_reference","id":"resp_a"}]}`,
	} {
		_, err := browserModelRequestModel([]byte(body))
		require.ErrorIs(t, err, errBrowserModelInvalid, body)
	}
}

func TestBrowserModelDispatchUsesServerCredential(t *testing.T) {
	h := NewBrowserModelOperationHandler(nil, nil, nil, &config.Config{})
	h.BindGatewayRouter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/responses", r.URL.Path)
		require.Equal(t, "Bearer managed-key", r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("X-API-Key"))
		require.Empty(t, r.Header.Get("Cookie"))
		require.Empty(t, r.Header.Get("X-Workbench-Responses-Provider"))
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/model-operations/example", nil)
	req.Header.Set("Authorization", "Bearer browser-session")
	req.Header.Set("X-API-Key", "regular-key")
	req.Header.Set("Cookie", "test=session")
	req.Header.Set("X-Workbench-Responses-Provider", "deepseek")
	res := httptest.NewRecorder()
	h.browserModelDispatch(req, "managed-key", []byte(`{"stream":true}`))(context.Background(), res)
	require.Equal(t, http.StatusOK, res.Code)
}
