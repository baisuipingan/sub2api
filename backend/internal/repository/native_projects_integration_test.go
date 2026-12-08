//go:build integration

package repository

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeProjectDeleteRemovesConversationsAndReleasesOnlyItsProjectFiles(t *testing.T) {
	conversations, owner := nativeRoundTestService(t)
	_, other := nativeRoundTestService(t)
	projects := service.NewNativeProjectsService(NewNativeProjectsRepository(integrationDB))
	files := NewNativeProjectFilesRepository(integrationDB)
	ctx := t.Context()
	id, otherProject, conversationID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	first := mustAppendNativeRound(t, conversations, owner, conversationID, nativeRoundTestAppend(service.NativeConversationRecord{}, "Remove this conversation"))
	secondID := uuid.NewString()
	mustAppendNativeRound(t, conversations, owner, secondID, nativeRoundTestAppend(service.NativeConversationRecord{}, "Remove this one too"))
	unrelatedID := uuid.NewString()
	unrelated := mustAppendNativeRound(t, conversations, owner, unrelatedID, nativeRoundTestAppend(service.NativeConversationRecord{}, "Keep this conversation"))
	_, _, err := projects.Put(ctx, owner, id, service.NativeProjectPut{Name: "Deleted project", FilesEnabled: true})
	require.NoError(t, err)
	saved, _, err := projects.Put(ctx, owner, id, service.NativeProjectPut{Name: "Renamed project", ExpectedRevision: 1, FilesEnabled: true})
	require.NoError(t, err)
	_, _, err = projects.Put(ctx, owner, otherProject, service.NativeProjectPut{Name: "Keep this project", FilesEnabled: true})
	require.NoError(t, err)
	membership, _, err := projects.PutMembership(ctx, owner, conversationID, service.NativeProjectMembershipPut{ProjectID: &id})
	require.NoError(t, err)
	_, _, err = projects.PutMembership(ctx, owner, secondID, service.NativeProjectMembershipPut{ProjectID: &id})
	require.NoError(t, err)
	preserveWorkbenchSetting(t)
	require.NoError(t, NewSettingRepository(testEntClient(t)).Set(ctx, service.SettingKeyWorkbenchConfig, `{"files_enabled":true}`))

	file := service.NativeProjectFile{Path: "example.txt", VersionID: uuid.NewString(), SHA256: strings.Repeat("a", 64), Bytes: 4}
	changes := []service.NativeProjectFileChange{{Kind: "write", NativeProjectFile: file}}
	storage := service.NativeProjectFileStorage{Bucket: "private"}
	for _, projectID := range []string{id, otherProject} {
		prepared, err := files.PrepareNativeProjectFiles(ctx, owner, projectID, 0, changes, storage)
		require.NoError(t, err)
		_, err = files.CommitNativeProjectFiles(ctx, owner, projectID, 0, changes, prepared.Objects)
		require.NoError(t, err)
	}
	preview, err := projects.DeletePreview(ctx, owner, id)
	require.NoError(t, err)
	require.Equal(t, service.NativeProjectDeletePreview{Conversations: 2, ProjectFiles: 1}, preview)
	_, err = projects.GetDeletion(ctx, owner, id)
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)
	_, _, err = projects.Delete(ctx, other, id, service.NativeProjectDelete{ExpectedRevision: saved.Revision})
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)
	_, conflict, err := projects.Delete(ctx, owner, id, service.NativeProjectDelete{ExpectedRevision: saved.Revision - 1})
	require.NoError(t, err)
	require.Equal(t, &saved, conflict)
	result, conflict, err := projects.Delete(ctx, owner, id, service.NativeProjectDelete{ExpectedRevision: saved.Revision})
	require.NoError(t, err)
	require.Nil(t, conflict)
	require.True(t, result.Deleted)
	require.False(t, result.KeptFiles)
	require.ElementsMatch(t, []string{conversationID, secondID}, result.ConversationIDs)
	retry, conflict, err := projects.Delete(ctx, owner, id, service.NativeProjectDelete{ExpectedRevision: saved.Revision, KeepFiles: true})
	require.NoError(t, err)
	require.Nil(t, conflict)
	require.Equal(t, result, retry)
	receipt, err := projects.GetDeletion(ctx, owner, id)
	require.NoError(t, err)
	require.Equal(t, result, receipt)
	_, err = projects.GetDeletion(ctx, other, id)
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)

	remaining, err := projects.List(ctx, owner)
	require.NoError(t, err)
	require.Len(t, remaining.Projects, 1)
	require.Equal(t, otherProject, remaining.Projects[0].ID)
	require.Empty(t, remaining.Memberships)
	deleted, err := conversations.Summary(ctx, owner, conversationID)
	require.NoError(t, err)
	require.True(t, deleted.Deleted)
	require.Equal(t, first.Conversation.Revision+1, deleted.Revision)
	deletedSecond, err := conversations.Summary(ctx, owner, secondID)
	require.NoError(t, err)
	require.True(t, deletedSecond.Deleted)
	preserved, err := conversations.Summary(ctx, owner, unrelatedID)
	require.NoError(t, err)
	require.Equal(t, unrelated.Conversation, preserved)
	_, _, err = projects.Put(ctx, owner, id, service.NativeProjectPut{Name: "Stale browser"})
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)
	_, _, err = projects.PutMembership(ctx, owner, conversationID, service.NativeProjectMembershipPut{ProjectID: &id, ExpectedRevision: membership.Revision})
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)
	_, err = files.ListNativeProjectFiles(ctx, owner, id)
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)
	_, err = files.CommitNativeProjectFiles(ctx, owner, id, 1, changes, nil)
	require.ErrorIs(t, err, service.ErrNativeProjectNotFound)
	keptFiles, err := files.ListNativeProjectFiles(ctx, owner, otherProject)
	require.NoError(t, err)
	require.Equal(t, []service.NativeProjectFile{file}, keptFiles.Files)
	var scheduled bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM hahacode_browser_project_objects o
		WHERE o.user_id=$1 AND o.project_id=$2 AND o.cleanup_after>NOW()
		  AND NOT EXISTS (SELECT 1 FROM hahacode_browser_project_file_heads h
		                  WHERE (h.user_id,h.project_id,h.object_id)=(o.user_id,o.project_id,o.id)))`,
		owner, id).Scan(&scheduled))
	require.True(t, scheduled)
}

func TestNativeProjectDeleteCanKeepConversationFiles(t *testing.T) {
	for _, keepFiles := range []bool{true, false} {
		t.Run(fmt.Sprintf("keep=%t", keepFiles), func(t *testing.T) {
			conversations, owner := nativeRoundTestService(t)
			projects := service.NewNativeProjectsService(NewNativeProjectsRepository(integrationDB))
			resources := NewOfficeResourcesRepository(integrationDB)
			ctx := t.Context()
			projectID, conversationID, local := uuid.NewString(), uuid.NewString(), uuid.NewString()
			project, _, err := projects.Put(ctx, owner, projectID, service.NativeProjectPut{Name: "Project"})
			require.NoError(t, err)
			hash := fmt.Sprintf("%x", sha256.Sum256([]byte("keep")))
			input := nativeRoundTestAppend(service.NativeConversationRecord{}, "Response with file")
			input.Turn.Files = []service.NativeConversationFile{{
				VersionID: local, State: "pending", Name: "keep.txt", MIME: "text/plain", SHA256: hash, Bytes: 4, Source: "generated",
			}}
			turn := mustAppendNativeRound(t, conversations, owner, conversationID, input)
			_, _, err = projects.PutMembership(ctx, owner, conversationID, service.NativeProjectMembershipPut{ProjectID: &projectID})
			require.NoError(t, err)
			file, err := resources.ReserveVersion(ctx, service.OfficeResource{
				ID: uuid.NewString(), VersionID: uuid.NewString(), UserID: owner, Source: "generated",
				Name: "keep.txt", MIME: "text/plain", Bytes: 4, SHA256: hash, PreviewKind: "text",
				PublicationID: "test:" + uuid.NewString(), Region: "auto", Bucket: "native-delivery-test", ObjectKey: "workspace/v1/project-delete-test",
				Delivery: &service.NativeOfficeDelivery{ConversationID: conversationID, TurnID: turn.TurnID, LocalVersionID: local},
			}, nil)
			require.NoError(t, err)
			_, err = resources.FinishVersion(ctx, owner, file.VersionID, nil)
			require.NoError(t, err)

			preview, err := projects.DeletePreview(ctx, owner, projectID)
			require.NoError(t, err)
			require.Equal(t, service.NativeProjectDeletePreview{Conversations: 1, ExclusiveFiles: 1}, preview)
			result, conflict, err := projects.Delete(ctx, owner, projectID, service.NativeProjectDelete{ExpectedRevision: project.Revision, KeepFiles: keepFiles})
			require.NoError(t, err)
			require.Nil(t, conflict)
			require.Equal(t, keepFiles, result.KeptFiles)
			library, err := resources.ListLibrary(ctx, owner, service.OfficeLibraryFilter{})
			require.NoError(t, err)
			if keepFiles {
				require.Len(t, library.Items, 1)
				require.Equal(t, file.VersionID, library.Items[0].VersionID)
				require.True(t, library.Items[0].InLibrary)
				require.Zero(t, library.Items[0].ConversationCount)
			} else {
				require.Empty(t, library.Items)
				var trashed bool
				require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT deleted_at IS NOT NULL FROM office_resources WHERE user_id=$1 AND id=$2`, owner, file.ID).Scan(&trashed))
				require.True(t, trashed)
			}
		})
	}
}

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
