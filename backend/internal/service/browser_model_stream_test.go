package service

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func testBrowserModelWriter() (*browserModelStream, *browserModelWriter) {
	stream := newBrowserModelStream(BrowserModelReceipt{Status: BrowserModelRunning, OperationID: "id", RequestID: "request"}, func() {})
	writer := newBrowserModelWriter(stream)
	writer.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	return stream, writer
}

func TestBrowserModelDeepSeekReplayRedactsPlaintextButPreservesCursors(t *testing.T) {
	replay := `id: 1
data: {"type":"response.reasoning_text.delta","delta":"private delta"}

id: 2
event: response.content_part.done
data: {"part":{"type":"reasoning_text","text":"private part"}}

id: 3
data: {"type":"response.output_item.done","item":{"type":"reasoning","id":"reasoning-1","content":[{"type":"reasoning_text","text":"private item"}]}}

id: 4
data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","id":"reasoning-1","content":[{"type":"reasoning_text","text":"private terminal"}]},{"type":"message","content":[{"type":"output_text","text":"visible output"}]}]}}

`
	redacted := redactDeepSeekReplay(replay)
	require.NotContains(t, redacted, "private")
	require.Contains(t, redacted, "response.workbench_replay_redacted")
	require.Contains(t, redacted, "visible output")
	require.Contains(t, redacted, "response.completed")
	require.Contains(t, redacted, "reasoning-1")
	for _, cursor := range []string{"id: 1\n", "id: 2\n", "id: 3\n", "id: 4\n"} {
		require.Contains(t, redacted, cursor)
	}
}

func TestBrowserModelStreamWithholdsTerminalUntilCommitted(t *testing.T) {
	stream, writer := testBrowserModelWriter()
	first := `data: {"type":"response.output_text.delta","delta":"hello"}`
	terminal := `data: {"type":"response.done","response":{"id":"resp_1","status":"completed","output":[{"type":"reasoning","encrypted_content":"opaque"}]}}`
	_, _ = writer.Write([]byte(": keepalive\r\n\r\n" + first + "\r"))
	_, _ = writer.Write([]byte("\n\r\n" + `data: {"type":"error","message":"temporary"}` + "\n\n" + terminal))
	receipt, events, _ := stream.eventsAfter(0)
	require.Equal(t, BrowserModelRunning, receipt.Status)
	require.Equal(t, "id: 1\n"+first+"\n\n", events)
	result := writer.result(context.Background(), workbenchGatewayOutcome{})
	require.Equal(t, BrowserModelSucceeded, result.Status)
	require.Equal(t, 2, result.LastEventID)
	require.Equal(t, events+"id: 2\n"+terminal+"\n\n", result.Events)
	_, events, _ = stream.eventsAfter(1)
	require.Empty(t, events)
	stream.finish(result, writer.committedTerminal)
	receipt, events, _ = stream.eventsAfter(1)
	require.Equal(t, BrowserModelSucceeded, receipt.Status)
	require.Equal(t, "id: 2\n"+terminal+"\n\n", events)
}

func TestBrowserModelStreamDoesNotRetryUnfinishedOrUnsettledCall(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		outcome workbenchGatewayOutcome
		code    string
	}{
		{"truncated", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\ndata: {", workbenchGatewayOutcome{}, "MODEL_STREAM_FINISH_MISSING"},
		{"done without response", "data: [DONE]\n\n", workbenchGatewayOutcome{}, "MODEL_STREAM_FINISH_MISSING"},
		{"truncated gateway terminal", `data: {"type":"response.failed","response":{"status":"failed"}}` + "\n\n", workbenchGatewayOutcome{code: "UPSTREAM_STREAM_TRUNCATED", status: http.StatusBadGateway}, "UPSTREAM_STREAM_TRUNCATED"},
		{"settlement", `data: {"type":"response.completed","response":{"id":"resp_1","status":"completed"}}` + "\n\n", workbenchGatewayOutcome{settlementFailed: true}, "MODEL_OPERATION_SETTLEMENT_UNCONFIRMED"},
		{"oversized", strings.Repeat("a", browserModelMaxReplayBytes+1), workbenchGatewayOutcome{}, "MODEL_RESPONSE_TOO_LARGE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, writer := testBrowserModelWriter()
			n, err := writer.Write([]byte(tc.body))
			require.NoError(t, err)
			require.Equal(t, len(tc.body), n)
			result := writer.result(context.Background(), tc.outcome)
			require.Equal(t, BrowserModelUnknown, result.Status)
			require.Equal(t, tc.code, result.ErrorCode)
			require.False(t, result.Retryable)
			require.Empty(t, writer.committedTerminal)
		})
	}
}

func TestBrowserModelStreamRetryRequiresExplicitUnchargedFailure(t *testing.T) {
	for _, tc := range []struct {
		name      string
		upstream  workbenchGatewayOutcome
		partial   bool
		retryable bool
	}{
		{"queue full", workbenchGatewayOutcome{code: "GATEWAY_QUEUE_FULL", status: http.StatusTooManyRequests}, false, true},
		{"partial usage", workbenchGatewayOutcome{code: "GATEWAY_QUEUE_FULL", status: http.StatusTooManyRequests, hasUsage: true}, false, false},
		{"partial output", workbenchGatewayOutcome{code: "GATEWAY_QUEUE_FULL", status: http.StatusTooManyRequests}, true, false},
		{"uncertain provider failure", workbenchGatewayOutcome{code: "MODEL_UPSTREAM_UNAVAILABLE", status: http.StatusServiceUnavailable, upstreamAttempted: true}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, writer := testBrowserModelWriter()
			if tc.partial {
				_, _ = writer.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"started\"}\n\n"))
			}
			_, _ = writer.Write([]byte("data: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\"}}\n\n"))
			result := writer.result(context.Background(), tc.upstream)
			require.Equal(t, BrowserModelFailed, result.Status)
			require.Equal(t, tc.retryable, result.Retryable)
			require.Equal(t, tc.upstream.code, result.ErrorCode)
		})
	}
}

func TestBrowserModelDisallowsUncertainUpstreamFailover(t *testing.T) {
	outcome := workbenchGatewayOutcome{browserModel: true}
	ctx := context.WithValue(context.Background(), ctxkey.WorkbenchGatewayOutcome, &outcome)
	require.True(t, BrowserModelMayFailover(context.Background(), &UpstreamFailoverError{StatusCode: http.StatusBadGateway}))
	require.True(t, BrowserModelMayFailover(ctx, &UpstreamFailoverError{StatusCode: http.StatusTooManyRequests}))
	require.False(t, outcome.upstreamUncertain)
	require.False(t, BrowserModelMayFailover(ctx, &UpstreamFailoverError{StatusCode: http.StatusBadGateway}))
	require.True(t, outcome.upstreamUncertain)
}
