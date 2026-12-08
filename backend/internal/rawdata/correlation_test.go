package rawdata

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

func TestCaptureOmitsUnavailableCorrelationIDs(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.Configure(testConfig())
	for _, id := range []string{"", "bad\nvalue", strings.Repeat("x", 193)} {
		ctx := context.WithValue(t.Context(), ctxkey.ClientRequestID, id)
		ctx = m.Begin(ctx, 12, 9, id, "", "")
		attempt := Start(ctx, "openai", "gpt-6-astra", "websocket", "upstream")
		SetTurnResponseID(ctx, id)
		d, err := json.Marshal(session(ctx).record)
		if err != nil || bytes.Contains(d, []byte("request_id")) {
			t.Fatalf("unexpected correlation fields: %s %v", d, err)
		}
		d, err = json.Marshal(attempt)
		if err != nil || bytes.Contains(d, []byte("response_id")) {
			t.Fatalf("unexpected response id: %s %v", d, err)
		}
		Finish(ctx)
	}
}
