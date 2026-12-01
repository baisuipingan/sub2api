//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func nativeRoundTestService(t *testing.T) (*service.NativeConversationSyncService, int64) {
	t.Helper()
	user := mustCreateUser(t, testEntClient(t), &service.User{Email: uuid.NewString() + "@example.com"})
	return service.NewNativeConversationSyncService(NewNativeConversationSyncRepository(integrationDB)), user.ID
}

func nativeRoundTestAppend(base service.NativeConversationRecord, text string) service.NativeConversationAppend {
	turnID := uuid.NewString()
	return service.NativeConversationAppend{
		OperationID: uuid.NewString(), BaseRevision: base.Revision, BaseHead: base.HeadTurnID,
		BaseContextVersion: base.ContextVersion, Title: "new title", Turn: service.NativeConversationTurn{
			ID: turnID, ParentTurnID: base.HeadTurnID, Status: "completed",
			Messages: []service.NativeConversationMessage{{
				ID: turnID + ":user", TurnID: turnID, Role: "user", Text: text, CreatedAt: time.Now().UTC(),
			}},
		},
	}
}

func mustAppendNativeRound(t *testing.T, svc *service.NativeConversationSyncService, userID int64, session string, input service.NativeConversationAppend) service.NativeConversationMutation {
	t.Helper()
	result, conflict, err := svc.Append(t.Context(), userID, session, input)
	require.NoError(t, err)
	require.False(t, conflict)
	return result
}

func TestNativeConversationRoundSyncOptionalToolPresentationIsRollbackCompatible(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	id := uuid.NewString()
	input := nativeRoundTestAppend(service.NativeConversationRecord{}, "shared first")
	input.Turn.Tools = []service.NativeConversationTool{{Name: "Search", ToolName: "search_text", State: "done", ParametersSummary: "query"}}
	ack := mustAppendNativeRound(t, svc, owner, id, input)

	page, err := svc.Changes(t.Context(), owner, id, service.NativeConversationChangeQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Changes, 1)
	require.Equal(t, input.Turn.Tools, page.Changes[0].Turn.Tools)

	// The previous server hashes the payload as decoded without these fields.
	input.Turn.Tools[0].ToolName = ""
	input.Turn.Tools[0].ParametersSummary = ""
	previousDigest, err := nativeMutationDigest("turn", input)
	require.NoError(t, err)
	var storedDigest []byte
	require.NoError(t, integrationDB.QueryRowContext(t.Context(), `SELECT request_hash FROM hahacode_browser_conversation_operations
		WHERE user_id=$1 AND conversation_id=$2 AND operation_id=$3`, owner, id, input.OperationID).Scan(&storedDigest))
	require.Equal(t, previousDigest[:], storedDigest)
	require.Equal(t, ack, mustAppendNativeRound(t, svc, owner, id, input))

	input.Turn.Messages[0].Text = "a different message"
	_, _, err = svc.Append(t.Context(), owner, id, input)
	require.ErrorIs(t, err, service.ErrNativeConversationOperationConflict)
}

func TestNativeConversationRoundSyncBranchAndIdempotency(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	id := uuid.NewString()
	first := nativeRoundTestAppend(service.NativeConversationRecord{}, "shared first")
	first.Turn.ContextVersion = "context-1"
	shared := mustAppendNativeRound(t, svc, owner, id, first).Conversation
	require.Equal(t, id, shared.ID)
	require.Equal(t, first.Turn.ID, shared.HeadTurnID)
	require.EqualValues(t, 1, shared.Revision)
	require.Equal(t, 2, shared.SyncVersion)

	left := nativeRoundTestAppend(shared, "left reply")
	right := nativeRoundTestAppend(shared, "right reply")
	var leftAck, rightAck service.NativeConversationMutation
	var leftConflict, rightConflict bool
	var leftErr, rightErr error
	var concurrent sync.WaitGroup
	concurrent.Go(func() { leftAck, leftConflict, leftErr = svc.Append(t.Context(), owner, id, left) })
	concurrent.Go(func() { rightAck, rightConflict, rightErr = svc.Append(t.Context(), owner, id, right) })
	concurrent.Wait()
	require.NoError(t, leftErr)
	require.NoError(t, rightErr)
	require.False(t, leftConflict)
	require.False(t, rightConflict)
	require.NotEqual(t, leftAck.Branched, rightAck.Branched)

	fork, forkInput, winner := leftAck, left, rightAck
	if rightAck.Branched {
		fork, forkInput, winner = rightAck, right, leftAck
	}
	require.NotEqual(t, id, fork.Conversation.ID)
	require.Equal(t, id, fork.Conversation.BranchFrom)
	require.Equal(t, id, winner.Conversation.ID)
	require.Equal(t, forkInput.Turn.ID, fork.Conversation.HeadTurnID)
	retry := mustAppendNativeRound(t, svc, owner, id, forkInput)
	require.Equal(t, fork, retry)

	forkInput.Turn.Messages[0].Text += " mutated"
	_, _, err := svc.Append(t.Context(), owner, id, forkInput)
	require.ErrorIs(t, err, service.ErrNativeConversationOperationConflict)

	forkPage, err := svc.Changes(t.Context(), owner, fork.Conversation.ID, service.NativeConversationChangeQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, forkPage.Changes, 2)
	require.Equal(t, first.Turn.ID, forkPage.Changes[0].Turn.ID)
	require.Equal(t, fork.TurnID, forkPage.Changes[1].Turn.ID)
	require.Equal(t, shared.HeadTurnID, forkPage.Changes[1].Turn.ParentTurnID)
	newOwner, err := svc.Summary(t.Context(), owner+123456, fork.Conversation.ID)
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)
	require.Empty(t, newOwner.ID)

	deleted, conflict, err := svc.Delete(t.Context(), owner, id, winner.Revision)
	require.NoError(t, err)
	require.False(t, conflict)
	require.True(t, deleted.Deleted)
	require.Empty(t, deleted.HeadTurnID)
	forkPage, err = svc.Changes(t.Context(), owner, fork.Conversation.ID, service.NativeConversationChangeQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, forkPage.Changes, 2)

	stale, conflict, err := svc.Append(t.Context(), owner, id, nativeRoundTestAppend(winner.Conversation, "old browser"))
	require.NoError(t, err)
	require.True(t, conflict)
	require.True(t, stale.Conversation.Deleted)
	purged, err := svc.Changes(t.Context(), owner, id, service.NativeConversationChangeQuery{Limit: 10})
	require.NoError(t, err)
	require.True(t, purged.Conversation.Deleted)
	require.Empty(t, purged.Changes)

	notCreated := uuid.NewString()
	deleted, conflict, err = svc.Delete(t.Context(), owner, notCreated, 0)
	require.NoError(t, err)
	require.False(t, conflict)
	require.True(t, deleted.Deleted)
	stale, conflict, err = svc.Append(t.Context(), owner, notCreated, nativeRoundTestAppend(service.NativeConversationRecord{}, "lost race"))
	require.NoError(t, err)
	require.True(t, conflict)
	require.True(t, stale.Conversation.Deleted)
}

func TestNativeConversationRoundSyncMigratePageAndRegenerate(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	id := uuid.NewString()
	legacy := service.NativeConversationSnapshot{Version: 1, Title: "旧对话", Messages: []service.NativeConversationMessage{{
		ID: "message-old", TurnID: "turn-old", Role: "user", Text: "旧记录", CreatedAt: time.Now().UTC(),
	}}}
	old, conflict, err := svc.Put(t.Context(), owner, id, 0, "", legacy)
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, 1, old.SyncVersion)
	first := nativeRoundTestAppend(old, "new")
	first.Turn.Context = &service.NativeConversationReplay{
		Version: 1,
		Context: service.NativeConversationReplayContext{Version: 1},
		Messages: []service.NativeConversationReplayMessage{
			{Role: "user", Timestamp: 1, Content: json.RawMessage(`"full private replay"`)},
			{Role: "assistant", Timestamp: 2, API: "openai-responses", Provider: "openai", Model: "GPT", StopReason: "toolUse",
				Content: json.RawMessage(`[{"type":"toolCall","id":"call_1","name":"search","arguments":"{\"z\":1,\"a\":2}"}]`)},
			{Role: "toolResult", Timestamp: 3, ToolCallID: "call_1", ToolName: "search", IsError: new(bool),
				Content: json.RawMessage(`[{"type":"text","text":"Result"}]`)},
		},
	}
	firstAck := mustAppendNativeRound(t, svc, owner, id, first)
	require.Equal(t, legacy.Title, firstAck.Conversation.Title)
	require.EqualValues(t, 2, firstAck.Revision)

	_, conflict, err = svc.Put(t.Context(), owner, id, 2, "", legacy)
	require.NoError(t, err)
	require.True(t, conflict)
	rename := service.NativeConversationRename{OperationID: uuid.NewString(), BaseRevision: firstAck.Revision, Title: "renamed"}
	renamed, conflict, err := svc.Rename(t.Context(), owner, id, rename)
	require.NoError(t, err)
	require.False(t, conflict)
	require.EqualValues(t, 3, renamed.Revision)
	require.Equal(t, "renamed", renamed.Conversation.Title)

	second := nativeRoundTestAppend(firstAck.Conversation, "using base before rename")
	secondAck := mustAppendNativeRound(t, svc, owner, id, second)
	require.False(t, secondAck.Branched)
	require.EqualValues(t, 4, secondAck.Revision)
	regenerate := nativeRoundTestAppend(secondAck.Conversation, "redo")
	regenerate.Turn.ParentTurnID = firstAck.TurnID
	regenerate.Turn.ReplaceTurnID = secondAck.TurnID
	regenerated := mustAppendNativeRound(t, svc, owner, id, regenerate)
	require.False(t, regenerated.Branched)
	require.EqualValues(t, 5, regenerated.Revision)

	tail, err := svc.Changes(t.Context(), owner, id, service.NativeConversationChangeQuery{Tail: true, Limit: 2})
	require.NoError(t, err)
	require.Len(t, tail.Changes, 2)
	require.EqualValues(t, 4, tail.PreviousBefore)
	require.Equal(t, regenerated.TurnID, tail.Changes[1].Turn.ID)
	require.Nil(t, tail.LegacySnapshot)

	previous, err := svc.Changes(t.Context(), owner, id, service.NativeConversationChangeQuery{Before: tail.PreviousBefore, Limit: 2})
	require.NoError(t, err)
	require.Len(t, previous.Changes, 2)
	require.Equal(t, "renamed", previous.Changes[1].Title)
	require.Equal(t, "旧对话", previous.LegacySnapshot.Title)
	decoded := previous.Changes[0].Turn.Context
	require.Equal(t, first.Turn.Context.Context, decoded.Context)
	require.JSONEq(t, string(first.Turn.Context.Messages[1].Content), string(decoded.Messages[1].Content))

	forward, err := svc.Changes(t.Context(), owner, id, service.NativeConversationChangeQuery{After: 2, Through: 4, Limit: 1})
	require.NoError(t, err)
	require.Len(t, forward.Changes, 1)
	require.EqualValues(t, 3, forward.NextAfter)
	require.Nil(t, forward.LegacySnapshot)
	forward, err = svc.Changes(t.Context(), owner, id, service.NativeConversationChangeQuery{After: forward.NextAfter, Through: 4, Limit: 1})
	require.NoError(t, err)
	require.EqualValues(t, 0, forward.NextAfter)
	require.Equal(t, secondAck.TurnID, forward.Changes[0].Turn.ID)

	items, cursor, err := svc.List(context.Background(), owner, "", 1)
	require.NoError(t, err)
	require.Empty(t, cursor)
	require.Len(t, items, 1)
	require.Equal(t, regenerated.Conversation, items[0])
}

func TestNativeConversationRoundSyncFencesPreUpgradeWriters(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	id := uuid.NewString()
	revision := mustAppendNativeRound(t, svc, owner, id, nativeRoundTestAppend(service.NativeConversationRecord{}, "durable")).Revision
	// Reproduce SQL already shipped by the old binary, including a snapshot
	// that predates the new HEAD and its legacy delete implementation.
	calls := []string{
		`UPDATE hahacode_browser_conversations SET title='stale title',revision=revision+1,
			snapshot='{"version":1}'::jsonb,updated_at=NOW() WHERE user_id=$1 AND id=$2 AND revision=$3`,
		`UPDATE hahacode_browser_conversations SET title='same snapshot',revision=revision+1,
			snapshot='{}'::jsonb,updated_at=NOW() WHERE user_id=$1 AND id=$2 AND revision=$3`,
		`UPDATE hahacode_browser_conversations SET title='Deleted',revision=revision+1,
			snapshot='{}'::jsonb,deleted_at=NOW(),updated_at=NOW() WHERE user_id=$1 AND id=$2 AND revision=$3`,
	}
	for _, mutation := range calls {
		result, err := integrationDB.ExecContext(t.Context(), mutation, owner, id, revision)
		require.NoError(t, err)
		affected, err := result.RowsAffected()
		require.NoError(t, err)
		require.Zero(t, affected)
	}
	record, err := svc.Summary(t.Context(), owner, id)
	require.NoError(t, err)
	require.Equal(t, revision, record.Revision)
	require.False(t, record.Deleted)
	deleted, conflict, err := svc.Delete(t.Context(), owner, id, revision)
	require.NoError(t, err)
	require.False(t, conflict)
	require.True(t, deleted.Deleted)
}
