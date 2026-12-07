package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkbenchResponsesCapturesLongStreamAndReplaysAnswer(t *testing.T) {
	const piece = "模型的回复会保留。"
	const chunks = 7000
	const operation = "browser:model:0"
	const separator = "\r\n\r\n"
	want := strings.Repeat(piece, chunks)
	var sse strings.Builder
	for index := range chunks {
		fmt.Fprintf(&sse, "event: response.output_text.delta\r\ndata: {\"type\":\"response.output_text.delta\",\"sequence_number\":%d,\"item_id\":\"msg_workbench_fixture\",\"output_index\":0,\"content_index\":0,\"delta\":%q}%s", index, piece, separator)
	}
	message := fmt.Sprintf(`{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}`, want)
	fmt.Fprintf(&sse, "data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":%s}%s", message, separator)
	fmt.Fprintf(&sse, `data: {"type":"response.completed","response":{"status":"completed","output":[%s],"usage":{"output_tokens":%d}}}`, message, chunks)
	require.Greater(t, sse.Len(), officeMaxModelResponse)

	var calls int
	svc, base := officeBridgeFixture(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		wire := sse.String()
		for len(wire) > 0 {
			chunk := min(len(wire), 7519)
			_, err := io.WriteString(w, wire[:chunk])
			require.NoError(t, err)
			wire = wire[chunk:]
		}
	}))
	repo := &workbenchNativeBridgeRepo{officeBridgeTestRepo: base}
	svc.repo = repo
	base.lease.Run.BrowserDriven = true
	request := []byte(`{"model":"public-model","input":"hello","stream":true}`)
	ctx := context.Background()
	reply, err := svc.invokeOfficeGateway(ctx, base.lease, operation, "/v1/responses", request, "", workbenchProtocolResponses)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, reply.Status)
	require.NotNil(t, reply.Native)
	require.Equal(t, want, reply.Native.Text)
	require.Empty(t, reply.Body)
	require.Equal(t, OfficeOperationCompleted, base.ops[operation].State)
	require.Less(t, len(base.ops[operation].Result.Output), OfficeMaxOperationResultBytes)
	require.Contains(t, strings.Join(repo.events, "\n"), "assistant.delta:")
	replayed, err := svc.invokeOfficeGateway(ctx, base.lease, operation, "/v1/responses", request, "", workbenchProtocolResponses)
	require.NoError(t, err)
	require.Equal(t, reply, replayed)
	require.Equal(t, 1, calls)
}

func TestWorkbenchResponsesRetainsRecognizedSizeErrorWithoutStoppingGateway(t *testing.T) {
	for _, tc := range []struct {
		name  string
		frame string
	}{
		{"overlong event", "data: " + strings.Repeat(" ", officeResponsesMaxFrame+1) + "\n\n"},
		{"overlarge journal", `data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + strings.Repeat("a", OfficeMaxOperationResultBytes/2) + `"}]}}` + "\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const operation = "browser:model:0"
			const terminal = "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"output_tokens\":17}}}\n\n"
			var calls int
			svc, repo := officeBridgeFixture(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Content-Type", "text/event-stream")
				n, err := io.WriteString(w, tc.frame)
				require.NoError(t, err)
				require.Equal(t, len(tc.frame), n)
				_, err = io.WriteString(w, terminal)
				require.NoError(t, err)
				require.NoError(t, r.Context().Err())
				MarkWorkbenchGatewayUsage(r.Context(), &OpenAIForwardResult{Usage: OpenAIUsage{OutputTokens: 17}})
			}))
			repo.lease.Run.BrowserDriven = true
			request := []byte(`{"model":"public-model","input":"hello","stream":true}`)
			ctx := context.Background()
			reply, err := svc.invokeOfficeGateway(ctx, repo.lease, operation, "/v1/responses", request, "", workbenchProtocolResponses)
			require.NoError(t, err)
			require.Equal(t, "MODEL_RESPONSE_TOO_LARGE", reply.ErrorCode)
			require.False(t, reply.Retryable)
			require.Nil(t, reply.Native)
			op := repo.ops[operation]
			require.Equal(t, OfficeOperationCompleted, op.State)
			require.Equal(t, http.StatusOK, op.Result.HTTPStatus)
			var saved OfficeGatewayReply
			require.NoError(t, json.Unmarshal(op.Result.Output, &saved))
			require.Equal(t, *reply, saved)
			replayed, err := svc.invokeOfficeGateway(ctx, repo.lease, operation, "/v1/responses", request, "", workbenchProtocolResponses)
			require.NoError(t, err)
			require.Equal(t, reply, replayed)
			require.Equal(t, 1, calls)
		})
	}
}

func TestWorkbenchResponsesCapacityLeavesModelCallPrepared(t *testing.T) {
	for range cap(officeResponsesCaptureSlots) {
		officeResponsesCaptureSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(officeResponsesCaptureSlots) {
			<-officeResponsesCaptureSlots
		}
	})
	svc, repo := officeBridgeFixture(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("supplier was called without capture capacity")
	}))
	repo.lease.Run.BrowserDriven = true
	const operation = "browser:model:0"
	_, err := svc.invokeOfficeGateway(context.Background(), repo.lease, operation, "/v1/responses",
		[]byte(`{"model":"public-model","input":"hello","stream":true}`), "", workbenchProtocolResponses)
	require.ErrorIs(t, err, ErrOfficeStepBusy)
	require.Equal(t, OfficeOperationPrepared, repo.ops[operation].State)
}
