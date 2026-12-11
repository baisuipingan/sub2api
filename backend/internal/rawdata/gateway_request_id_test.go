package rawdata

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

func TestOpenAIJSONLUsesGatewayRequestID(t *testing.T) {
	for _, tc := range []struct {
		name       string
		upstreamID string
	}{
		{name: "missing"},
		{name: "same as session", upstreamID: "codex-thread"},
		{name: "unique upstream ID", upstreamID: "req_openai_unique"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := New(filepath.Join(t.TempDir(), "spool"), nil)
			t.Cleanup(manager.Close)
			cfg := testConfig()
			cfg.ArchiveFormat = "jsonl"
			cfg.SealBytes = 1
			manager.Configure(cfg)

			requestBody := []byte(`{"model":"gpt-6-astra","client_metadata":{"session_id":"codex-thread"}}`)
			ctx := manager.Begin(context.Background(), 12, 9)
			wantRequestID := session(ctx).record.RequestID
			ObserveClientSession(ctx, requestBody, "")
			req, err := NewModelRequest(ctx, http.MethodPost, "https://api.openai.com/v1/responses", requestBody, domain.PlatformOpenAI, "gpt-6-astra")
			if err != nil {
				t.Fatal(err)
			}
			attempt := StartHTTP(req, "upstream_http_entity")
			attempt.RequestEnd()
			headers := make(http.Header)
			if tc.upstreamID != "" {
				headers.Set("X-Request-ID", tc.upstreamID)
			}
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     headers,
				Body:       io.NopCloser(strings.NewReader(`{"id":"resp_body","output":[]}`)),
			}
			ObserveHTTP(req, resp, attempt, nil)
			if _, err := io.Copy(io.Discard, resp.Body); err != nil {
				t.Fatal(err)
			}
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}
			Finish(ctx)

			waitUntil(t, func() bool { return manager.Stats().Saved == 1 && len(manager.Batches()) == 1 })
			file, err := manager.OpenBatch(manager.Batches()[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = file.Close() }()
			var row deliveryRecord
			if err := json.NewDecoder(file).Decode(&row); err != nil {
				t.Fatal(err)
			}
			if row.RequestID != wantRequestID || row.SessionID != "codex-thread" || row.RequestID == row.SessionID {
				t.Fatalf("wrong request/session identifiers: request_id=%q session_id=%q", row.RequestID, row.SessionID)
			}
		})
	}
}

func TestOpenAIWebSocketJSONLUsesGatewayRequestID(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ArchiveFormat = "jsonl"
	cfg.SealBytes = 1
	manager.Configure(cfg)

	requestBody := []byte(`{"type":"response.create","model":"gpt-6-astra","session_id":"codex-thread"}`)
	responseBody := []byte(`{"type":"response.completed","response":{"id":"resp_openai_turn"}}`)
	ctx := manager.Begin(t.Context(), 12, 9)
	wantRequestID := session(ctx).record.RequestID
	ObserveClientSession(ctx, requestBody, "")
	attempt := Start(ctx, domain.PlatformOpenAI, "gpt-6-astra", "websocket", "upstream")
	attempt.Request(requestBody)
	attempt.RequestEnd()
	attempt.Response(responseBody)
	SetTurnResponseID(ctx, "resp_openai_turn")
	attempt.End(http.StatusSwitchingProtocols, "websocket_terminal")
	Finish(ctx)

	// The file being written is listed too; wait until it is sealed.
	waitUntil(t, func() bool { return manager.Stats().Saved == 1 && len(manager.Batches()) == 1 })
	file, err := manager.OpenBatch(manager.Batches()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	var row deliveryRecord
	if err := json.NewDecoder(file).Decode(&row); err != nil {
		t.Fatal(err)
	}
	if row.RequestID != wantRequestID || row.SessionID != "codex-thread" {
		t.Fatalf("wrong websocket request/session IDs: %q / %q", row.RequestID, row.SessionID)
	}
}

func TestOpenAINonJSONLFormatsKeepGatewayRequestID(t *testing.T) {
	manager := testManager(t, t.TempDir(), nil)
	cfg := testConfig()
	cfg.ArchiveFormat = "json"
	cfg.RecordsPerFile = 1
	manager.Configure(cfg)
	ctx := manager.Begin(t.Context(), 12, 9)
	wantRequestID := session(ctx).record.RequestID
	attempt := Start(ctx, "openai", "gpt-6-astra", "http", "upstream_http_entity")
	attempt.Request([]byte(`{"model":"gpt-6-astra"}`))
	attempt.RequestEnd()
	attempt.Response([]byte(`{"id":"resp_body","output":[]}`))
	attempt.End(http.StatusOK, "eof")
	Finish(ctx)
	waitUntil(t, func() bool { return manager.Stats().Saved == 1 && len(manager.Batches()) == 1 })
	if len(manager.Batches()) != 1 {
		t.Fatal("legacy archive record was not flushed")
	}
	file, err := manager.OpenBatch(manager.Batches()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	var rows []record
	if err := json.NewDecoder(file).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].RequestID != wantRequestID {
		t.Fatalf("legacy archive request_id changed: %+v", rows)
	}
}
