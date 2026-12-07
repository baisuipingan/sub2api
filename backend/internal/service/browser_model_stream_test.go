package service

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func testBrowserModelWriter() (*browserModelStream, *browserModelWriter) {
	stream := newBrowserModelStream(BrowserModelReceipt{Status: BrowserModelRunning, OperationID: "id", RequestID: "request"}, func() {})
	writer := newBrowserModelWriter(stream)
	writer.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	return stream, writer
}

func TestBrowserModelReplayRedactsPlaintextButPreservesCursors(t *testing.T) {
	replay := `id: 1
data: {"type":"response.reasoning_text.delta","output_index":0,"delta":"private delta"}

id: 2
event: response.content_part.done
data: {"part":{"type":"reasoning_text","text":"private part"}}

id: 3
data: {"type":"response.output_item.done","item":{"type":"reasoning","id":"reasoning-1","content":[{"type":"reasoning_text","text":"private item"}]}}

id: 4
data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","id":"reasoning-1","content":[{"type":"reasoning_text","text":"private terminal"}]},{"type":"message","content":[{"type":"output_text","text":"visible output"}]}]}}

`
	for _, privateReasoning := range []bool{false, true} {
		redacted := redactBrowserModelReplay(replay, privateReasoning)
		require.NotContains(t, redacted, "private")
		require.Contains(t, redacted, "response.workbench_replay_redacted")
		require.Contains(t, redacted, `"source_type":"response.reasoning_text.delta","output_index":0`)
		require.Contains(t, redacted, "visible output")
		require.Contains(t, redacted, "response.completed")
		require.Contains(t, redacted, "reasoning-1")
		require.Equal(t, 2, strings.Count(redacted, `"workbench_replay_redacted":true`))
		for _, cursor := range []string{"id: 1\n", "id: 2\n", "id: 3\n", "id: 4\n"} {
			require.Contains(t, redacted, cursor)
		}
	}
}

func TestBrowserModelReplayPreservesOpaqueContinuationWhenAllowed(t *testing.T) {
	payload := `{"type":"response.output_item.done","item":{"type":"reasoning","content":[],"summary":[{"text":"summary"}],"encrypted_content":"opaque"}}`
	standard := redactBrowserModelReplayPayload(payload, "", false)
	require.Contains(t, standard, "opaque")
	require.Contains(t, standard, "summary")
	require.NotContains(t, standard, "workbench_replay_redacted")
	private := redactBrowserModelReplayPayload(payload, "", true)
	require.NotContains(t, private, "opaque")
	require.NotContains(t, private, "summary")
	require.NotContains(t, private, "workbench_replay_redacted")
}

func TestBrowserModelStreamNormalizesSSEEventHeadersForCommonResponses(t *testing.T) {
	_, writer := testBrowserModelWriter()
	for _, frame := range []string{
		"event: response.output_text.delta\ndata: {\"delta\":\"hello\"}\n\n",
		"event: response.completed\ndata: {\"response\":{\"status\":\"completed\"}}\n\n",
	} {
		_, err := writer.Write([]byte(frame))
		require.NoError(t, err)
	}
	receipt := writer.result(context.Background(), workbenchGatewayOutcome{})
	require.Equal(t, BrowserModelSucceeded, receipt.Status)
	var eventTypes []string
	for line := range strings.SplitSeq(receipt.Events, "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			eventTypes = append(eventTypes, gjson.Get(data, "type").String())
		}
	}
	require.Equal(t, []string{"response.output_text.delta", "response.completed"}, eventTypes)
}

func TestBrowserModelOperationAcceptsBothFingerprintVersions(t *testing.T) {
	body := []byte(`{"model":"flash","input":"hello","stream":true,"store":false}`)
	digest := sha256.Sum256(body)
	current := BrowserModelReceipt{APIKeyID: 1, Digest: digest[:]}
	legacy := BrowserModelReceipt{APIKeyID: 1, Digest: legacyBrowserModelDigest(body)}
	require.NoError(t, checkBrowserModelDigest(legacy, current, body))
	require.NoError(t, checkBrowserModelDigest(current, legacy, body))

	otherBody := []byte(`{"model":"flash","input":"changed","stream":true,"store":false}`)
	otherDigest := sha256.Sum256(otherBody)
	require.ErrorIs(t, checkBrowserModelDigest(legacy, BrowserModelReceipt{APIKeyID: 1, Digest: otherDigest[:]}, otherBody), ErrBrowserModelConflict)
	require.ErrorIs(t, checkBrowserModelDigest(legacy, BrowserModelReceipt{APIKeyID: 2, Digest: digest[:]}, body), ErrBrowserModelConflict)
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

func TestBrowserModelStreamClassifiesUpstreamSSEErrors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		frame string
		want  string
	}{
		{
			name:  "service busy message",
			frame: `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"The service is busy. Please retry later."}}}` + "\n\n",
			want:  "MODEL_UPSTREAM_UNAVAILABLE",
		},
		{
			name:  "busy message without code",
			frame: `data: {"type":"response.failed","response":{"status":"failed","error":{"message":"The service is busy. Please retry later."}}}` + "\n\n",
			want:  "MODEL_UPSTREAM_UNAVAILABLE",
		},
		{
			name:  "rate limit error",
			frame: `data: {"type":"error","error":{"code":"rate_limit_exceeded","message":"Too many requests"}}` + "\n\n",
			want:  "MODEL_UPSTREAM_RATE_LIMITED",
		},
		{
			name:  "context length exceeded",
			frame: `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"maximum context length"}}}` + "\n\n",
			want:  "MODEL_CONTEXT_TOO_LARGE",
		},
		{
			name:  "quota exhausted",
			frame: `data: {"type":"error","error":{"type":"insufficient_quota","message":"quota exceeded"}}` + "\n\n",
			want:  "MODEL_QUOTA_EXHAUSTED",
		},
		{
			name:  "unknown failure fallback",
			frame: `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"weird_unknown","message":"something else"}}}` + "\n\n",
			want:  "MODEL_RESPONSE_FAILED",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, writer := testBrowserModelWriter()
			_, err := writer.Write([]byte(tc.frame))
			require.NoError(t, err)
			result := writer.result(context.Background(), workbenchGatewayOutcome{upstreamAttempted: true})
			require.Equal(t, BrowserModelFailed, result.Status)
			require.Equal(t, tc.want, result.ErrorCode)
			wantRetryable := tc.want == "MODEL_UPSTREAM_UNAVAILABLE" || tc.want == "MODEL_UPSTREAM_RATE_LIMITED"
			require.Equal(t, wantRetryable, result.Retryable)
		})
	}
}

func TestBrowserModelStreamExplicitBusyDoesNotRetryAfterOutputOrUsage(t *testing.T) {
	frame := `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"The service is busy. Please retry later."}}}` + "\n\n"

	// 有用量时绝不自动重试，防止重复扣费
	_, writerUsage := testBrowserModelWriter()
	_, _ = writerUsage.Write([]byte(frame))
	resUsage := writerUsage.result(context.Background(), workbenchGatewayOutcome{upstreamAttempted: true, hasUsage: true})
	require.Equal(t, "MODEL_UPSTREAM_UNAVAILABLE", resUsage.ErrorCode)
	require.False(t, resUsage.Retryable)

	// 已有部分语义输出时绝不自动重试
	_, writerOutput := testBrowserModelWriter()
	_, _ = writerOutput.Write([]byte("data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n"))
	_, _ = writerOutput.Write([]byte(frame))
	resOutput := writerOutput.result(context.Background(), workbenchGatewayOutcome{upstreamAttempted: true})
	require.Equal(t, "MODEL_UPSTREAM_UNAVAILABLE", resOutput.ErrorCode)
	require.False(t, resOutput.Retryable)
}
