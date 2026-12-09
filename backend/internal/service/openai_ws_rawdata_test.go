package service

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

func TestRawdataWebSocketSeparatesGenerationsOnOneConnection(t *testing.T) {
	manager := rawdata.New(filepath.Join(t.TempDir(), "spool"), nil)
	t.Cleanup(manager.Close)
	previous := rawdata.Default()
	rawdata.SetDefault(manager)
	t.Cleanup(func() { rawdata.SetDefault(previous) })
	manager.Configure(rawdata.Config{
		Version: 1, Enabled: true, GroupIDs: []int64{42},
		ModelAllowlist: []string{"gpt-6.2-sol"}, RecordsPerFile: 2, ArchiveFormat: "json",
	})

	// A gateway-generated correlation ID in the context must never reach the archive.
	base := context.WithValue(t.Context(), ctxkey.ClientRequestID, "gateway-generated")
	scope := rawdata.SocketScope(base, 42, 1, "client-header-id")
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
		require.Eventually(t, func() bool { return manager.Stats().Dropped[test.reason] == 1 }, 2*time.Second, 10*time.Millisecond)
	}
	require.Eventually(t, func() bool { return len(manager.Batches()) == 1 }, 2*time.Second, 10*time.Millisecond)
	file, err := manager.OpenBatch(manager.Batches()[0].ID)
	require.NoError(t, err)
	defer func() { _ = file.Close() }()
	var batch []struct {
		RequestID       string  `json:"request_id"`
		ClientRequestID *string `json:"client_request_id"`
		Attempts        []struct {
			Request    []string
			Response   []string
			ResponseID string `json:"response_id"`
		}
	}
	require.NoError(t, json.NewDecoder(file).Decode(&batch))
	require.Len(t, batch, 2)
	require.Len(t, batch[0].Attempts, 1)
	require.Len(t, batch[1].Attempts, 1)
	for _, entry := range batch {
		// Turns on one socket share the client's handshake request ID.
		require.Equal(t, "client-header-id", entry.RequestID)
		require.Nil(t, entry.ClientRequestID)
	}
	require.Equal(t, "resp_1", batch[0].Attempts[0].ResponseID)
	require.Equal(t, "resp_2", batch[1].Attempts[0].ResponseID)
	require.Equal(t, []string{firstRequest}, batch[0].Attempts[0].Request)
	require.Equal(t, []string{firstResponse}, batch[0].Attempts[0].Response)
	require.Equal(t, []string{secondRequest}, batch[1].Attempts[0].Request)
	require.Equal(t, []string{secondResponse}, batch[1].Attempts[0].Response)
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
