//go:build integration

package repository

import (
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeProjectCatalogCASAndOwnership(t *testing.T) {
	conversations, owner := nativeRoundTestService(t)
	_, anotherOwner := nativeRoundTestService(t)
	projects := service.NewNativeProjectsService(NewNativeProjectsRepository(integrationDB))
	ctx := t.Context()
	id := uuid.NewString()
	conversationID := uuid.NewString()
	first := mustAppendNativeRound(t, conversations, owner, conversationID, nativeRoundTestAppend(service.NativeConversationRecord{}, "existing"))
	project, conflict, err := projects.Put(ctx, owner, id, service.NativeProjectPut{Name: "  Workbench\t project  "})
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, "Workbench project", project.Name)
	require.EqualValues(t, 1, project.Revision)
	require.False(t, project.FilesEnabled)

	retry, conflict, err := projects.Put(ctx, owner, id, service.NativeProjectPut{Name: "Workbench project"})
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, project, retry)

	const revision = 1
	firstUpdate := service.NativeProjectPut{Name: "One update", ExpectedRevision: revision, FilesEnabled: true}
	secondUpdate := service.NativeProjectPut{Name: "Another update", ExpectedRevision: revision, FilesEnabled: true}
	var firstResult, secondResult service.NativeProject
	var firstConflict, secondConflict bool
	var firstErr, secondErr error
	var concurrent sync.WaitGroup
	concurrent.Go(func() { firstResult, firstConflict, firstErr = projects.Put(ctx, owner, id, firstUpdate) })
	concurrent.Go(func() { secondResult, secondConflict, secondErr = projects.Put(ctx, owner, id, secondUpdate) })
	concurrent.Wait()
	require.NoError(t, firstErr)
	require.NoError(t, secondErr)
	require.NotEqual(t, firstConflict, secondConflict)
	require.Equal(t, firstResult, secondResult)
	require.True(t, firstResult.FilesEnabled)
	require.EqualValues(t, 2, firstResult.Revision)

	_, _, err = projects.Put(ctx, anotherOwner, id, service.NativeProjectPut{Name: "Other owner", ExpectedRevision: revision})
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)
	_, _, err = projects.PutMembership(ctx, anotherOwner, conversationID, service.NativeProjectMembershipPut{ProjectID: &id})
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)
	_, _, err = projects.PutMembership(ctx, owner, uuid.NewString(), service.NativeProjectMembershipPut{ProjectID: &id})
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)
	otherConversationID := uuid.NewString()
	mustAppendNativeRound(t, conversations, anotherOwner, otherConversationID, nativeRoundTestAppend(service.NativeConversationRecord{}, "separate owner"))
	_, _, err = projects.PutMembership(ctx, anotherOwner, otherConversationID, service.NativeProjectMembershipPut{ProjectID: &id})
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)

	membership, conflict, err := projects.PutMembership(ctx, owner, conversationID, service.NativeProjectMembershipPut{ProjectID: &id})
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, service.NativeProjectMembership{ConversationID: conversationID, ProjectID: &id, Revision: 1}, membership)
	replayed, conflict, err := projects.PutMembership(ctx, owner, conversationID, service.NativeProjectMembershipPut{ProjectID: &id})
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, membership, replayed)
	current, conflict, err := projects.PutMembership(ctx, owner, conversationID, service.NativeProjectMembershipPut{})
	require.NoError(t, err)
	require.True(t, conflict)
	require.Equal(t, membership, current)

	unlinked, conflict, err := projects.PutMembership(ctx, owner, conversationID, service.NativeProjectMembershipPut{ExpectedRevision: 1})
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, service.NativeProjectMembership{ConversationID: conversationID, Revision: 2}, unlinked)
	otherCatalog, err := projects.List(ctx, anotherOwner)
	require.NoError(t, err)
	require.Empty(t, otherCatalog.Projects)
	require.Empty(t, otherCatalog.Memberships)
	ownCatalog, err := projects.List(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, []service.NativeProject{firstResult}, ownCatalog.Projects)
	require.Equal(t, []service.NativeProjectMembership{unlinked}, ownCatalog.Memberships)

	beforeRemoval, err := conversations.Summary(ctx, owner, conversationID)
	require.NoError(t, err)
	require.Equal(t, first.Conversation, beforeRemoval)
	_, conflict, err = conversations.Delete(ctx, owner, conversationID, first.Revision)
	require.NoError(t, err)
	require.False(t, conflict)
	ownCatalog, err = projects.List(ctx, owner)
	require.NoError(t, err)
	require.Empty(t, ownCatalog.Memberships)
	_, _, err = projects.PutMembership(ctx, owner, conversationID, service.NativeProjectMembershipPut{ProjectID: &id, ExpectedRevision: 2})
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)
}

func TestNativeProjectMembershipFollowsBothConversationForks(t *testing.T) {
	conversations, owner := nativeRoundTestService(t)
	projects := service.NewNativeProjectsService(NewNativeProjectsRepository(integrationDB))
	ctx := t.Context()
	id := uuid.NewString()
	projectID := uuid.NewString()
	first := mustAppendNativeRound(t, conversations, owner, id, nativeRoundTestAppend(service.NativeConversationRecord{}, "first"))
	_, _, err := projects.Put(ctx, owner, projectID, service.NativeProjectPut{Name: "Forked project"})
	require.NoError(t, err)
	_, _, err = projects.PutMembership(ctx, owner, id, service.NativeProjectMembershipPut{ProjectID: &projectID})
	require.NoError(t, err)

	forkInput := service.NativeConversationFork{OperationID: uuid.NewString(), TurnID: first.TurnID}
	manual, conflict, err := conversations.Fork(ctx, owner, id, forkInput)
	require.NoError(t, err)
	require.False(t, conflict)
	require.True(t, manual.Branched)
	manualRetry, conflict, err := conversations.Fork(ctx, owner, id, forkInput)
	require.NoError(t, err)
	require.False(t, conflict)
	require.Equal(t, manual, manualRetry)

	mustAppendNativeRound(t, conversations, owner, id, nativeRoundTestAppend(first.Conversation, "winning turn"))
	branchInput := nativeRoundTestAppend(first.Conversation, "concurrent turn")
	automatic := mustAppendNativeRound(t, conversations, owner, id, branchInput)
	require.True(t, automatic.Branched)
	require.Equal(t, automatic, mustAppendNativeRound(t, conversations, owner, id, branchInput))

	catalog, err := projects.List(ctx, owner)
	require.NoError(t, err)
	require.ElementsMatch(t, []service.NativeProjectMembership{
		{ConversationID: id, ProjectID: &projectID, Revision: 1},
		{ConversationID: manual.Conversation.ID, ProjectID: &projectID, Revision: 1},
		{ConversationID: automatic.Conversation.ID, ProjectID: &projectID, Revision: 1},
	}, catalog.Memberships)
}

func TestNativeProjectMembershipCapacityKeepsConcurrentTurn(t *testing.T) {
	conversations, owner := nativeRoundTestService(t)
	projects := service.NewNativeProjectsService(NewNativeProjectsRepository(integrationDB))
	ctx := t.Context()
	id := uuid.NewString()
	projectID := uuid.NewString()
	first := mustAppendNativeRound(t, conversations, owner, id, nativeRoundTestAppend(service.NativeConversationRecord{}, "first"))
	_, _, err := projects.Put(ctx, owner, projectID, service.NativeProjectPut{Name: "Full project"})
	require.NoError(t, err)
	_, _, err = projects.PutMembership(ctx, owner, id, service.NativeProjectMembershipPut{ProjectID: &projectID})
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `WITH created AS (
		INSERT INTO hahacode_browser_conversations (user_id,id,title,snapshot)
		SELECT $1,gen_random_uuid(),'Existing conversation','{}'
		FROM generate_series(1,$3::integer) RETURNING id
	)
	INSERT INTO hahacode_browser_project_memberships (user_id,conversation_id,project_id)
	SELECT $1,id,$2 FROM created`, owner, projectID, service.NativeProjectMembershipLimit-1)
	require.NoError(t, err)

	_, _, err = conversations.Fork(ctx, owner, id, service.NativeConversationFork{OperationID: uuid.NewString(), TurnID: first.TurnID})
	require.ErrorIs(t, err, service.ErrNativeProjectCapacity)
	mustAppendNativeRound(t, conversations, owner, id, nativeRoundTestAppend(first.Conversation, "winning turn"))
	conflictBranch := mustAppendNativeRound(t, conversations, owner, id, nativeRoundTestAppend(first.Conversation, "concurrent turn"))
	require.True(t, conflictBranch.Branched)

	catalog, err := projects.List(ctx, owner)
	require.NoError(t, err)
	require.Len(t, catalog.Memberships, service.NativeProjectMembershipLimit)
	for _, membership := range catalog.Memberships {
		require.NotEqual(t, conflictBranch.Conversation.ID, membership.ConversationID)
	}
	_, _, err = projects.PutMembership(ctx, owner, conflictBranch.Conversation.ID, service.NativeProjectMembershipPut{ProjectID: &projectID})
	require.ErrorIs(t, err, service.ErrNativeProjectCapacity)
}
