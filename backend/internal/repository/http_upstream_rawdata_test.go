package repository

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/stretchr/testify/require"
)

func TestRawdataHTTPPreservesEntityAndSSEEarlyClose(t *testing.T) {
	manager := rawdata.New(filepath.Join(t.TempDir(), "spool"), nil)
	t.Cleanup(manager.Close)
	manager.Configure(rawdata.Config{
		Version: 1, Enabled: true, GroupIDs: []int64{42},
		ModelAllowlist: []string{"gpt-6.2-sol"}, RecordsPerFile: 2, ArchiveFormat: "json",
	})
	const requestJSON = "{ \"model\" : \"gpt-6.2-sol\", \"input\": \"测试\" }\n"
	const responseJSON = "{\n  \"id\": \"call_123\", \"value\": 2.70\n}"
	const sse = "data: { \"type\" : \"response.completed\", \"response\":{\"usage\":{\"input_tokens\":3}} }\r\n\r\n"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actualRequest, err := io.ReadAll(r.Body)
		if err != nil || string(actualRequest) != requestJSON {
			t.Errorf("upstream received unexpected body %q: %v", actualRequest, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Path == "/stream" {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			_, _ = io.WriteString(w, sse)
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, responseJSON)
	}))
	t.Cleanup(upstream.Close)

	for _, path := range []string{"/json", "/stream"} {
		// The gateway's own correlation ID must not reach the archive; only the
		// ID from the client's request headers (passed to Begin) is kept.
		base := context.WithValue(t.Context(), ctxkey.ClientRequestID, "gateway-"+path[1:])
		ctx := manager.Begin(base, 42, 1, "client-"+path[1:])
		req, err := rawdata.NewModelRequest(ctx, http.MethodPost, upstream.URL+path, []byte(requestJSON), "openai", "")
		require.NoError(t, err)
		resp, err := doUpstreamRequest(upstream.Client(), req, 0)
		require.NoError(t, err)
		if path == "/stream" {
			reader := bufio.NewReader(resp.Body)
			line, err := reader.ReadString('\n')
			require.NoError(t, err)
			separator, err := reader.ReadString('\n')
			require.NoError(t, err)
			require.Equal(t, sse, line+separator)
		} else {
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.Equal(t, responseJSON, string(body))
		}
		require.NoError(t, resp.Body.Close())
		rawdata.Finish(ctx)
	}

	require.Eventually(t, func() bool { return len(manager.Batches()) == 1 }, 2*time.Second, 10*time.Millisecond)
	file, err := manager.OpenBatch(manager.Batches()[0].ID)
	require.NoError(t, err)
	defer func() { _ = file.Close() }()
	var batch []struct {
		CaptureID       string  `json:"capture_id"`
		RequestID       string  `json:"request_id"`
		ClientRequestID *string `json:"client_request_id"`
		Attempts        []struct {
			Request    string
			Response   string
			Completion string
		}
	}
	require.NoError(t, json.NewDecoder(file).Decode(&batch))
	require.Len(t, batch, 2)
	require.NotEmpty(t, batch[0].CaptureID)
	require.Equal(t, "client-json", batch[0].RequestID)
	require.Nil(t, batch[0].ClientRequestID)
	require.Equal(t, "client-stream", batch[1].RequestID)
	require.Nil(t, batch[1].ClientRequestID)
	require.Len(t, batch[0].Attempts, 1)
	require.Len(t, batch[1].Attempts, 1)
	require.Equal(t, requestJSON, batch[0].Attempts[0].Request)
	require.Equal(t, requestJSON, batch[1].Attempts[0].Request)
	require.Equal(t, responseJSON, batch[0].Attempts[0].Response)
	require.Equal(t, sse, batch[1].Attempts[0].Response)
	require.Equal(t, "eof", batch[0].Attempts[0].Completion)
	require.Equal(t, "protocol_terminal", batch[1].Attempts[0].Completion)
}

func TestRawdataHTTPRejectsUnsentExpectBody(t *testing.T) {
	manager := rawdata.New(filepath.Join(t.TempDir(), "spool"), nil)
	t.Cleanup(manager.Close)
	manager.Configure(rawdata.Config{
		Version: 1, Enabled: true, GroupIDs: []int64{42},
		ModelAllowlist: []string{"gpt-6.2-sol"},
	})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, `{"error":"early rejection"}`)
	}))
	t.Cleanup(upstream.Close)

	ctx := manager.Begin(context.Background(), 42, 1, "client-expect")
	req, err := rawdata.NewModelRequest(ctx, http.MethodPost, upstream.URL, []byte(`{"model":"gpt-6.2-sol","input":"not sent"}`), "openai", "gpt-6.2-sol")
	require.NoError(t, err)
	req.Header.Set("Expect", "100-continue")
	resp, err := doUpstreamRequest(upstream.Client(), req, 0)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode)
	require.Equal(t, `{"error":"early rejection"}`, string(body))
	rawdata.Finish(ctx)

	require.Eventually(t, func() bool { return manager.Stats().Dropped["incomplete"] == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Empty(t, manager.Batches())
}
