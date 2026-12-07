//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeConversationArchiveRoundTrip(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	_, other := nativeRoundTestService(t)
	ctx := t.Context()
	id := uuid.NewString()
	first := mustAppendNativeRound(t, svc, owner, id, nativeRoundTestAppend(service.NativeConversationRecord{}, "first"))

	archive := service.NativeConversationArchive{Archived: new(true)}
	_, _, err := svc.Archive(ctx, other, id, archive)
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)
	archived, conflict, err := svc.Archive(ctx, owner, id, archive)
	require.NoError(t, err)
	require.False(t, conflict)
	require.True(t, archived.Conversation.Archived)
	require.EqualValues(t, 1, archived.Conversation.ArchiveRevision)
	require.Equal(t, first.Revision, archived.Revision)

	duplicate, conflict, err := svc.Archive(ctx, owner, id, archive)
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, archived, duplicate)

	// A tab already based on the earlier history can still commit.
	second := mustAppendNativeRound(t, svc, owner, id, nativeRoundTestAppend(first.Conversation, "second"))
	require.True(t, second.Conversation.Archived)
	stale, conflict, err := svc.Archive(ctx, owner, id, service.NativeConversationArchive{Archived: new(false)})
	require.NoError(t, err)
	require.True(t, conflict)
	require.Equal(t, second.Conversation, stale.Conversation)
	restored, conflict, err := svc.Archive(ctx, owner, id, service.NativeConversationArchive{Archived: new(false), ExpectedArchiveRevision: 1})
	require.NoError(t, err)
	require.False(t, conflict)
	require.False(t, restored.Conversation.Archived)
	require.EqualValues(t, 2, restored.Conversation.ArchiveRevision)
	require.Equal(t, second.Revision, restored.Revision)
	list, _, err := svc.List(ctx, owner, "", 10)
	require.NoError(t, err)
	require.Equal(t, []service.NativeConversationRecord{restored.Conversation}, list)
}

func TestNativeConversationManualForkAtCommittedTurn(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	_, other := nativeRoundTestService(t)
	ctx := t.Context()
	id := uuid.NewString()
	anchor := nativeRoundTestAppend(service.NativeConversationRecord{}, "keep this turn")
	anchor.Turn.ContextVersion = "selected-context"
	anchor.Turn.Policy = &service.NativeConversationPolicy{Model: "gpt-6.2-sol", Reasoning: "low", WebSearch: true}
	anchor.Turn.ModelOperationIDs = []string{uuid.NewString()}
	anchor.Turn.RemoteOperationIDs = []string{uuid.NewString()}
	first := mustAppendNativeRound(t, svc, owner, id, anchor)
	suffix := mustAppendNativeRound(t, svc, owner, id, nativeRoundTestAppend(first.Conversation, "omit this turn"))
	input := service.NativeConversationFork{OperationID: uuid.NewString(), TurnID: anchor.Turn.ID}
	_, _, err := svc.Fork(ctx, other, id, input)
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)

	branch, conflict, err := svc.Fork(ctx, owner, id, input)
	require.NoError(t, err)
	require.False(t, conflict)
	require.True(t, branch.Branched)
	require.NotEqual(t, id, branch.Conversation.ID)
	require.Equal(t, id, branch.Conversation.BranchFrom)
	require.Equal(t, first.TurnID, branch.Conversation.HeadTurnID)
	require.Equal(t, first.Revision, branch.Revision)
	repeated, conflict, err := svc.Fork(ctx, owner, id, input)
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, branch, repeated)

	input.TurnID = suffix.TurnID
	_, _, err = svc.Fork(ctx, owner, id, input)
	require.ErrorIs(t, err, service.ErrNativeConversationOperationConflict)
	page, err := svc.Changes(ctx, owner, branch.Conversation.ID, service.NativeConversationChangeQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Changes, 1)
	inherited := page.Changes[0].Turn
	require.Equal(t, anchor.Turn.Messages, inherited.Messages)
	require.Equal(t, anchor.Turn.Policy, inherited.Policy)
	require.Empty(t, inherited.ModelOperationIDs)
	require.Empty(t, inherited.RemoteOperationIDs)
	followUp := mustAppendNativeRound(t, svc, owner, branch.Conversation.ID, nativeRoundTestAppend(branch.Conversation, "branch follow-up"))
	require.False(t, followUp.Branched)
	source, err := svc.Summary(ctx, owner, id)
	require.NoError(t, err)
	require.Equal(t, suffix.Conversation, source)
}
