package rawdata

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCaptureOmitsBlankCorrelationIDs(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.Configure(testConfig())
	for _, id := range []string{"", "   ", "\t"} {
		ctx := m.Begin(t.Context(), 12, 9, id)
		attempt := Start(ctx, "openai", "gpt-6-astra", "websocket", "upstream")
		SetTurnResponseID(ctx, id)
		d, err := json.Marshal(session(ctx).record)
		if err != nil || bytes.Contains(d, []byte("request_id")) {
			t.Fatalf("unexpected request id: %s %v", d, err)
		}
		d, err = json.Marshal(attempt)
		if err != nil || bytes.Contains(d, []byte("response_id")) {
			t.Fatalf("unexpected response id: %s %v", d, err)
		}
		Finish(ctx)
	}
}

func TestCaptureKeepsAnyClientRequestID(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.Configure(testConfig())
	long := strings.Repeat("x", 4096)
	for _, tc := range []struct{ in, want string }{
		{"  client-abc  ", "client-abc"},
		{long, long},
		{"with\ttab", "with\ttab"},
	} {
		ctx := m.Begin(t.Context(), 12, 9, tc.in)
		if got := session(ctx).record.RequestID; got != tc.want {
			t.Fatalf("request id = %q, want %q", got, tc.want)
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
		ctx := m.Begin(t.Context(), 12, 9, "test-request")
		attempt := Start(ctx, "openai", "gpt-6-astra", "websocket", "upstream")
		SetTurnResponseID(ctx, tc.in)
		if attempt == nil || attempt.ResponseID != tc.want {
			t.Fatalf("response id = %v, want %q", attempt, tc.want)
		}
		Finish(ctx)
	}
}
