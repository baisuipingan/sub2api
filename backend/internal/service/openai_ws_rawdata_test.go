package service

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

func TestRawdataWebSocketSeparatesGenerationsOnOneConnection(t *testing.T) {
	spool := filepath.Join(t.TempDir(), "spool")
	manager := rawdata.New(spool, nil)
	t.Cleanup(manager.Close)
	previous := rawdata.Default()
	rawdata.SetDefault(manager)
	t.Cleanup(func() { rawdata.SetDefault(previous) })
	manager.Configure(rawdata.Config{
		Version: 1, Enabled: true, GroupIDs: []int64{42},
		ModelAllowlist: []string{"gpt-6.2-sol"},
	})

	// Both turns share the same connection context.
	base := context.WithValue(t.Context(), ctxkey.ClientRequestID, "gateway-generated")
	scope := rawdata.SocketScope(base, 42, 1)
	socket := &rawdataTestSocket{}
	conn := &openAIWSRawdataFrameConn{
		FrameConn: socket, scope: scope, provider: "openai",
		models: func(upstream string) (string, string) { return "public-model", upstream },
	}

	const firstRequest = "{ \"type\" : \"response.create\", \"model\": \"gpt-6.2-sol\", \"input\": \"first\" }"
	const firstResponse = "{ \"type\": \"response.completed\", \"response\" : { \"id\": \"resp_1\" } }"
	const idle = "{\"type\":\"session.updated\",\"text\":\"must stay outside either turn\"}"
	const secondRequest = "{ \"type\" : \"response.create\", \"model\": \"gpt-6.2-sol\", \"input\": \"second\" }"
	const secondResponse = "{ \"type\": \"response.completed\", \"response\" : { \"id\": \"resp_2\" } }"

	require.NoError(t, conn.WriteFrame(scope, coderws.MessageText, []byte(firstRequest)))
	for _, body := range []string{firstResponse, idle} {
		socket.incoming = []byte(body)
		_, received, err := conn.ReadFrame(scope)
		require.NoError(t, err)
		require.Equal(t, body, string(received))
	}
	require.NoError(t, conn.WriteFrame(scope, coderws.MessageText, []byte(secondRequest)))
	socket.incoming = []byte(secondResponse)
	socket.incomingType = coderws.MessageBinary
	receivedType, received, err := conn.ReadFrame(scope)
	require.Equal(t, coderws.MessageBinary, receivedType)
	require.NoError(t, err)
	require.Equal(t, secondResponse, string(received))
	require.Equal(t, []string{firstRequest, secondRequest}, socket.sent)

	for _, test := range []struct {
		frame    string
		terminal string
		reason   string
	}{
		{`{"type":"response.output_text.delta","response_id":"resp_2","delta":"late"}`, `{"type":"response.completed","response":{"id":"resp_3"}}`, "websocket_response_mismatch"},
		{"\x00not-json", `{"type":"response.completed","response":{"id":"resp_4"}}`, "unscannable"},
	} {
		require.NoError(t, conn.WriteFrame(scope, coderws.MessageText, []byte(secondRequest)))
		socket.incoming = []byte(test.frame)
		_, unchanged, err := conn.ReadFrame(scope)
		require.NoError(t, err)
		require.Equal(t, test.frame, string(unchanged))
		socket.incoming = []byte(test.terminal)
		_, _, err = conn.ReadFrame(scope)
		require.NoError(t, err)
		require.Eventually(t, func() bool { return manager.Overview().Dropped[test.reason] == 1 }, 2*time.Second, 10*time.Millisecond)
	}
	require.Eventually(t, func() bool { return manager.Overview().Written == 2 }, 2*time.Second, 10*time.Millisecond)
	type socketRecord struct {
		RequestID string          `json:"request_id"`
		Request   json.RawMessage `json:"request"`
		Response  struct {
			StreamEvents []struct {
				Data json.RawMessage `json:"data"`
			} `json:"stream_events"`
		} `json:"response"`
	}
	lines := rawdataSpoolLines(t, spool)
	require.Len(t, lines, 2)
	records := make([]socketRecord, len(lines))
	for i, line := range lines {
		require.NoError(t, json.Unmarshal(line, &records[i]))
		require.Regexp(t, "^[0-9a-f]{32}$", records[i].RequestID)
		// The client request ID and frames between turns stay out of the archive.
		require.NotContains(t, string(line), "gateway-generated")
		require.NotContains(t, string(line), "must stay outside either turn")
	}
	require.NotEqual(t, records[0].RequestID, records[1].RequestID)
	for i, want := range []struct{ request, response string }{{firstRequest, firstResponse}, {secondRequest, secondResponse}} {
		require.JSONEq(t, want.request, string(records[i].Request))
		require.Len(t, records[i].Response.StreamEvents, 1)
		require.JSONEq(t, want.response, string(records[i].Response.StreamEvents[0].Data))
	}
}

// rawdataSpoolLines returns the records of every open and sealed JSONL file
// in the spool directory.
func rawdataSpoolLines(t *testing.T, spool string) [][]byte {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(spool, "*", "*.jsonl"))
	require.NoError(t, err)
	var lines [][]byte
	for _, path := range paths {
		body, err := os.ReadFile(path)
		require.NoError(t, err)
		for _, line := range bytes.Split(body, []byte("\n")) {
			if len(line) > 0 {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

type rawdataTestSocket struct {
	incoming     []byte
	incomingType coderws.MessageType
	sent         []string
}

func (s *rawdataTestSocket) ReadFrame(context.Context) (coderws.MessageType, []byte, error) {
	kind := s.incomingType
	if kind == 0 {
		kind = coderws.MessageText
	}
	return kind, s.incoming, nil
}

func (s *rawdataTestSocket) WriteFrame(_ context.Context, _ coderws.MessageType, payload []byte) error {
	s.sent = append(s.sent, string(payload))
	return nil
}

func (s *rawdataTestSocket) Close() error { return nil }
