package handler

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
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

func TestBrowserModelOperationKeyOwnershipPurposeAndWorkbenchGroup(t *testing.T) {
	group := int64(10)
	key := &service.APIKey{UserID: 1, GroupID: &group, Group: &service.Group{Platform: service.PlatformComposite}}
	require.True(t, browserModelKeyAllowed(key, 1, 10), "the selected key is in the configured workbench group")
	require.False(t, browserModelKeyAllowed(key, 1, 11), "same owner in a different group must be rejected")
	require.False(t, browserModelKeyAllowed(key, 2, 10), "another owner's key must be rejected")
	key.Purpose = service.APIKeyPurposeWorkbench
	require.False(t, browserModelKeyAllowed(key, 1, 10), "the managed workbench key is not a user-selected BrowserModel key")
}
