package rawdata

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestCompleteBodiesWithCredentialFieldsAreArchived(t *testing.T) {
	for _, test := range []struct {
		name       string
		protocol   string
		request    []string
		response   []string
		completion string
	}{
		{"response credential field", "http", []string{"{}"}, []string{`{"client_secret":"fixture-response-value"}`}, "eof"},
		{"explicit key", "http", []string{"{\"api_key\":\"any-opaque-value\"}"}, []string{"{}"}, "eof"},
		{"escaped key", "http", []string{"{\"api\\u005fkey\":\"opaque-value\"}"}, []string{"{}"}, "eof"},
		{"stream deltas", "sse", []string{"{}"}, []string{
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"fixture-response-\"}\n\n",
			"data: {\"type\":\"response.output_text.delta\",\"delta\":\"value\"}\n\n",
			"data: {\"type\":\"response.completed\",\"response\":{\"api_key\":\"fixture-api-value\"}}\n\n",
		}, "closed"},
		{"ws deltas", "websocket", []string{"{}"}, []string{
			"{\"type\":\"response.output_text.delta\",\"delta\":\"fixture-response-\"}",
			"{\"type\":\"response.output_text.delta\",\"delta\":\"value\"}",
			"{\"type\":\"response.completed\",\"response\":{\"api_key\":\"fixture-api-value\"}}",
		}, "websocket_terminal"},
		{"clean schema", "http", []string{"{\"tools\":[{\"parameters\":{\"properties\":{\"api_key\":{\"type\":\"string\"}}}}],\"input\":\"data:image/png;base64,AAAA\"}"},
			[]string{"{\"text\":\"raw body unchanged\",\"api_key\":\"\"}"}, "eof"},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := testManager(t, t.TempDir(), nil)
			cfg := testConfig()
			cfg.ArchiveFormat = "jsonl"
			manager.Configure(cfg)
			ctx := manager.Begin(t.Context(), 12, 9, "")
			attempt := Start(ctx, "openai", "gpt-6-astra", test.protocol, "upstream")
			if attempt == nil {
				t.Fatal("capture not admitted")
			}
			for _, part := range test.request {
				attempt.Request([]byte(part))
			}
			attempt.RequestEnd()
			for _, part := range test.response {
				attempt.Response([]byte(part))
			}
			attempt.End(200, test.completion)
			Finish(ctx)
			waitUntil(t, func() bool { return manager.Stats().OpenRecords == 1 })
			if !manager.Flush(t.Context()) || manager.Stats().Saved != 1 || len(manager.Batches()) != 1 {
				t.Fatal("expected one archived record")
			}
			file, err := manager.OpenBatch(manager.Batches()[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = file.Close() }()
			var record struct {
				Attempts []struct {
					Request, Response json.RawMessage
				}
			}
			if err := json.NewDecoder(file).Decode(&record); err != nil {
				t.Fatal(err)
			}
			if len(record.Attempts) != 1 {
				t.Fatal("expected one archived attempt")
			}
			checkArchiveBody := func(body json.RawMessage, want []string) {
				t.Helper()
				if test.protocol == "websocket" {
					var frames []string
					if err := json.Unmarshal(body, &frames); err != nil || !slices.Equal(frames, want) {
						t.Fatalf("archived WebSocket frames changed: %v", err)
					}
					return
				}
				var text string
				if err := json.Unmarshal(body, &text); err != nil || text != strings.Join(want, "") {
					t.Fatalf("archived HTTP body changed: %v", err)
				}
			}
			checkArchiveBody(record.Attempts[0].Request, test.request)
			checkArchiveBody(record.Attempts[0].Response, test.response)
		})
	}
}
