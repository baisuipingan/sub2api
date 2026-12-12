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
	const request = `{"model":"gpt-6-astra","input":"hello"}`
	const partial = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n"
	const terminal = "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"
	const retryResponse = `{"output":[]}`
	for _, tc := range []struct {
		name, contentType, body string
		retry                   bool
		wantResponse            string
		missingRetryID          bool
	}{
		{name: "interrupted SSE", contentType: "text/event-stream", body: partial},
		{name: "complete SSE", contentType: "text/event-stream", body: partial + terminal, wantResponse: `{"status":"completed"}`},
		{name: "trailing partial SSE", contentType: "text/event-stream", body: terminal + "data: {"},
		{name: "interrupted JSON", contentType: "application/json", body: retryResponse},
		{name: "successful retry", contentType: "text/event-stream", body: partial, retry: true, wantResponse: retryResponse},
		{name: "successful retry missing request ID", contentType: "text/event-stream", body: partial, retry: true, missingRetryID: true, wantResponse: retryResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := testManager(t, t.TempDir(), nil)
			cfg := testConfig()
			manager.Configure(cfg)
			ctx := manager.Begin(t.Context(), 12, 9)
			wantRequestID := session(ctx).record.RequestID
			req, err := NewModelRequest(ctx, http.MethodPost, "https://models.example/v1/responses", []byte(request), "openai", "")
			if err != nil {
				t.Fatal(err)
			}
			attempt := StartHTTP(req, "upstream_http_entity")
			attempt.RequestEnd()
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {tc.contentType}, "X-Request-Id": {"req_first"}},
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
				retry := StartHTTP(req, "upstream_http_entity")
				retry.RequestEnd()
				retryResp := &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"X-Request-Id": {"req_retry"}},
					Body:       io.NopCloser(strings.NewReader(retryResponse)),
				}
				if tc.missingRetryID {
					retryResp.Header.Del("X-Request-ID")
				}
				ObserveHTTP(req, retryResp, retry, nil)
				if _, err := io.Copy(io.Discard, retryResp.Body); err != nil {
					t.Fatal(err)
				}
				if err := retryResp.Body.Close(); err != nil {
					t.Fatal(err)
				}
			}
			Finish(ctx)
			if tc.wantResponse == "" {
				waitUntil(t, func() bool { return manager.Overview().Dropped["read_error"] == 1 })
				return
			}
			waitWritten(t, manager, 1)
			var entry deliveryRecord
			if err := json.Unmarshal(onlyLine(t, manager), &entry); err != nil {
				t.Fatal(err)
			}
			if string(entry.Request) != request || string(entry.Response.Data) != tc.wantResponse {
				t.Fatal("archived call does not match the successful response")
			}
			if entry.RequestID != wantRequestID {
				t.Fatalf("archived request ID = %q, want %q", entry.RequestID, wantRequestID)
			}
		})
	}
}
