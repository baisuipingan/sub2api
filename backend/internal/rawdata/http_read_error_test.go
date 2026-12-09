package rawdata

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
)

func TestCaptureHTTPReadErrorKeepsOnlyCompleteAttempts(t *testing.T) {
	const model = "gpt-6-astra"
	const request = `{"model":"gpt-6-astra","input":"hello"}`
	const partial = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n"
	const terminal = "data: {\"type\":\"response.completed\"}\n\n"
	const retryResponse = `{"output":[]}`
	for _, tc := range []struct {
		name, contentType, body string
		retry                   bool
		wantResponse            string
		wantOmitted             int
	}{
		{name: "interrupted SSE", contentType: "text/event-stream", body: partial},
		{name: "complete SSE", contentType: "text/event-stream", body: partial + terminal, wantResponse: partial + terminal},
		{name: "trailing partial SSE", contentType: "text/event-stream", body: terminal + "data: {"},
		{name: "interrupted JSON", contentType: "application/json", body: retryResponse},
		{name: "successful retry", contentType: "text/event-stream", body: partial, retry: true, wantResponse: retryResponse, wantOmitted: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := testManager(t, t.TempDir(), nil)
			cfg := testConfig()
			cfg.ArchiveFormat = "jsonl"
			manager.Configure(cfg)
			ctx := manager.Begin(t.Context(), 12, 9, "gateway-request")
			req, err := NewModelRequest(ctx, http.MethodPost, "https://models.example/v1/responses", []byte(request), "openai", "")
			if err != nil {
				t.Fatal(err)
			}
			attempt := StartHTTP(req, "upstream_http_entity")
			attempt.RequestEnd()
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {tc.contentType}},
				Body:       io.NopCloser(io.MultiReader(strings.NewReader(tc.body), iotest.ErrReader(io.ErrUnexpectedEOF))),
			}
			ObserveHTTP(req, resp, attempt, nil)
			if _, err := io.ReadAll(resp.Body); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("response reader changed the error: %v", err)
			}
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}
			if tc.retry {
				sendAttempt(ctx, "openai", model, request, retryResponse)
			}
			Finish(ctx)
			if tc.wantResponse == "" {
				waitUntil(t, func() bool { return manager.Stats().Dropped["read_error"] == 1 })
				return
			}
			waitUntil(t, func() bool { return manager.Stats().OpenRecords == 1 })
			if !manager.Flush(t.Context()) || len(manager.Batches()) != 1 {
				t.Fatal("expected one archived record")
			}
			file, err := manager.OpenBatch(manager.Batches()[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = file.Close() }()
			var entry struct {
				Model    string `json:"requested_model"`
				Omitted  int    `json:"omitted_attempts"`
				Attempts []struct {
					Request  string
					Response string
				}
			}
			if err := json.NewDecoder(file).Decode(&entry); err != nil {
				t.Fatal(err)
			}
			if entry.Model != model || entry.Omitted != tc.wantOmitted || len(entry.Attempts) != 1 ||
				entry.Attempts[0].Request != request || entry.Attempts[0].Response != tc.wantResponse {
				t.Fatalf("unexpected archived record: %+v", entry)
			}
		})
	}
}
