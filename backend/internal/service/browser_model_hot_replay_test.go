package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type browserModelReplayRepo struct {
	BrowserModelOperationRepository
	receipt BrowserModelReceipt
}

func (r *browserModelReplayRepo) Get(_ context.Context, userID int64, id string, withEvents bool) (BrowserModelReceipt, error) {
	if userID != 1 || id != r.receipt.OperationID {
		return BrowserModelReceipt{}, ErrBrowserModelNotFound
	}
	receipt := r.receipt
	if !withEvents {
		receipt.Events = ""
	}
	return receipt, nil
}

func TestBrowserModelHotReplayPreservesContinuationAfterCompletion(t *testing.T) {
	ctx := context.Background()
	private := "id: 1\ndata: {\"type\":\"response.reasoning_text.delta\",\"output_index\":0,\"delta\":\"workbench private text\"}\n\n"
	final := "id: 2\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"
	stored := BrowserModelReceipt{OperationID: "op", Status: BrowserModelSucceeded, LastEventID: 2,
		Events: redactBrowserModelReplay(private+final, true)}
	repo := &browserModelReplayRepo{receipt: stored}
	key := browserModelKey{userID: 1, id: stored.OperationID}
	stream := newBrowserModelStream(stored, func() {})
	stream.publish(private)
	stream.finish(stored, final)
	ops := &BrowserModelOperations{repo: repo, ctx: ctx,
		live: map[browserModelKey]*browserModelStream{key: stream}, hot: make(map[browserModelKey]browserModelHotReplay)}
	ops.releaseLiveStream(key, stream)

	got, events, _, err := ops.Events(ctx, key.userID, key.id, 0)
	require.NoError(t, err)
	require.Equal(t, BrowserModelSucceeded, got.Status)
	require.Equal(t, private+final, events)
	_, events, _, err = ops.Events(ctx, key.userID, key.id, 1)
	require.NoError(t, err)
	require.Equal(t, final, events)
	_, _, _, err = ops.Events(ctx, 2, key.id, 0)
	require.ErrorIs(t, err, ErrBrowserModelNotFound)

	repo.receipt.CancelRequested = true
	_, events, _, err = ops.Events(ctx, key.userID, key.id, 0)
	require.NoError(t, err)
	require.NotContains(t, events, "workbench private text")
	repo.receipt.CancelRequested = false
	repo.receipt.ReplayExpired = true
	_, events, _, err = ops.Events(ctx, key.userID, key.id, 0)
	require.NoError(t, err)
	require.Empty(t, events)

	repo.receipt.ReplayExpired = false
	ops.mu.Lock()
	ops.hot[key] = browserModelHotReplay{stream: stream, expiresAt: time.Now().Add(-time.Second)}
	ops.mu.Unlock()
	_, events, _, err = ops.Events(ctx, key.userID, key.id, 0)
	require.NoError(t, err)
	require.Contains(t, events, "response.workbench_replay_redacted")
	require.NotContains(t, events, "workbench private text")
}
