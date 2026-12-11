package rawdata

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCaptureOmitsBlankResponseIDs(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.Configure(testConfig())
	for _, id := range []string{"", "   ", "\t"} {
		ctx := m.Begin(t.Context(), 12, 9)
		attempt := Start(ctx, "openai", "gpt-6-astra", "websocket", "upstream")
		SetTurnResponseID(ctx, id)
		d, err := json.Marshal(attempt)
		if err != nil || bytes.Contains(d, []byte("response_id")) {
			t.Fatalf("unexpected response id: %s %v", d, err)
		}
		Finish(ctx)
	}
}

func TestCaptureKeepsAnyUpstreamResponseID(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.Configure(testConfig())
	long := strings.Repeat("r", 4096)
	for _, tc := range []struct{ in, want string }{
		{"  resp_abc  ", "resp_abc"},
		{long, long},
		{"with\ttab", "with\ttab"},
		{"bad\nvalue", "bad\nvalue"},
	} {
		ctx := m.Begin(t.Context(), 12, 9)
		attempt := Start(ctx, "openai", "gpt-6-astra", "websocket", "upstream")
		SetTurnResponseID(ctx, tc.in)
		if attempt == nil || attempt.ResponseID != tc.want {
			t.Fatalf("response id = %v, want %q", attempt, tc.want)
		}
		Finish(ctx)
	}
}
