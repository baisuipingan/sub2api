//go:build integration

package repository

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeOfficeFileLibraryLifecycle(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	_, other := nativeRoundTestService(t)
	ctx := t.Context()
	repo := NewOfficeResourcesRepository(integrationDB)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("file")))
	local := uuid.NewString()
	manifest := service.NativeConversationFile{
		VersionID: local, State: "pending", Name: "100% report.txt", MIME: "text/plain", SHA256: hash, Bytes: 4, Source: "generated",
	}
	initial := func(conversation string) (service.NativeConversationAppend, service.NativeConversationMutation) {
		input := nativeRoundTestAppend(service.NativeConversationRecord{}, "Keep the report")
		input.Turn.Files = []service.NativeConversationFile{manifest}
		input.Turn.OutputVersionIDs = []string{local}
		return input, mustAppendNativeRound(t, svc, owner, conversation, input)
	}
	firstID := uuid.NewString()
	firstInput, first := initial(firstID)
	in := service.OfficeResource{
		ID: uuid.NewString(), VersionID: uuid.NewString(), UserID: owner, Source: "generated",
		Name: manifest.Name, MIME: manifest.MIME, Bytes: manifest.Bytes, SHA256: hash, PreviewKind: "text",
		PublicationID: "test:" + uuid.NewString(), Region: "auto", Bucket: "native-delivery-test", ObjectKey: "workspace/v1/example",
		Delivery: &service.NativeOfficeDelivery{ConversationID: firstID, TurnID: first.TurnID, LocalVersionID: local},
	}
	file, err := repo.ReserveVersion(ctx, in, nil)
	require.NoError(t, err)
	_, err = repo.FinishVersion(ctx, owner, file.VersionID, nil)
	require.NoError(t, err)
	ready := service.NativeConversationFileReady{
		OperationID: uuid.NewString(), TurnID: first.TurnID, VersionID: local, ResourceID: file.ID,
		CloudVersionID: file.VersionID, SHA256: hash, Bytes: manifest.Bytes,
	}
	confirmed, err := svc.FileReady(ctx, owner, firstID, ready)
	require.NoError(t, err)
	count, err := svc.DeletePreview(ctx, owner, firstID)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	page, err := repo.ListLibrary(ctx, owner, service.OfficeLibraryFilter{Query: "100%", Source: "generated", FileKind: "text"})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, file.VersionID, page.Items[0].VersionID)
	require.EqualValues(t, 1, page.Items[0].ConversationCount)
	require.Equal(t, firstID, page.Items[0].OriginConversationID)
	require.False(t, page.Items[0].CanDelete)
	require.False(t, page.Items[0].InLibrary)
	require.EqualValues(t, 4, page.Quota.UsedBytes)

	_, err = repo.SetLibraryMembership(ctx, other, file.VersionID, true)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	promoted, err := repo.SetLibraryMembership(ctx, owner, file.VersionID, true)
	require.NoError(t, err)
	require.True(t, promoted.InLibrary)
	count, err = svc.DeletePreview(ctx, owner, firstID)
	require.NoError(t, err)
	require.Zero(t, count)
	_, err = repo.SetLibraryMembership(ctx, owner, file.VersionID, false)
	require.NoError(t, err)
	page, err = repo.ListLibrary(ctx, owner, service.OfficeLibraryFilter{})
	require.NoError(t, err)
	require.Empty(t, page.Items)
	require.EqualValues(t, 4, page.Quota.UsedBytes)
	_, err = repo.GetResourceVersion(ctx, owner, file.VersionID, false)
	require.NoError(t, err)

	otherChat := uuid.NewString()
	alias := uuid.NewString()
	reused := manifest
	reused.VersionID, reused.State = alias, "synced"
	reused.ResourceID, reused.CloudVersionID = file.ID, file.VersionID
	otherInput := nativeRoundTestAppend(service.NativeConversationRecord{}, "Use the same file")
	otherInput.Turn.Files = []service.NativeConversationFile{reused}
	otherInput.Turn.AttachmentVersionIDs = []string{alias}
	otherResult := mustAppendNativeRound(t, svc, owner, otherChat, otherInput)
	require.Equal(t, "synced", otherResult.Files[0].State)
	count, err = svc.DeletePreview(ctx, owner, firstID)
	require.NoError(t, err)
	require.Zero(t, count)
	require.ErrorIs(t, repo.DeleteResource(ctx, owner, file.ID), service.ErrOfficeConflict)
	require.ErrorIs(t, repo.PermanentlyDeleteResource(ctx, owner, file.ID, uuid.NewString()), service.ErrOfficeConflict)
	require.NoError(t, repo.PermanentlyDeleteResource(ctx, owner, file.ID, file.VersionID))
	require.NoError(t, repo.PermanentlyDeleteResource(ctx, owner, file.ID, file.VersionID))
	_, err = repo.GetResourceVersion(ctx, owner, file.VersionID, false)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	_, err = svc.FileReady(ctx, owner, firstID, ready)
	require.ErrorIs(t, err, service.ErrNativeConversationFileRevoked)
	_, err = repo.ReserveVersion(ctx, in, nil)
	require.ErrorIs(t, err, service.ErrOfficeResourceRevoked)
	for _, con := range []struct {
		id       string
		revision int64
		alias    string
	}{{firstID, confirmed.Revision, local}, {otherChat, otherResult.Revision, alias}} {
		changes, err := svc.Changes(ctx, owner, con.id, service.NativeConversationChangeQuery{After: con.revision, Limit: 5})
		require.NoError(t, err)
		require.Len(t, changes.Changes, 1)
		require.Equal(t, "files", changes.Changes[0].Kind)
		require.Equal(t, service.NativeConversationFile{
			VersionID: con.alias, State: "revoked", Name: manifest.Name, MIME: manifest.MIME, Source: "generated", ResourceID: file.ID,
		}, changes.Changes[0].Files[0])
	}
	retried := mustAppendNativeRound(t, svc, owner, firstID, firstInput)
	require.Equal(t, "revoked", retried.Files[0].State)
	stale := mustAppendNativeRound(t, svc, owner, uuid.NewString(), otherInput)
	require.Equal(t, "revoked", stale.Files[0].State)
}

func TestNativeOfficeFileLibraryRevokesOlderSnapshotAfterRoundUpgrade(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	ctx := t.Context()
	repo := NewOfficeResourcesRepository(integrationDB)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("file")))
	local, conversation := uuid.NewString(), uuid.NewString()
	in := service.OfficeResource{
		ID: uuid.NewString(), VersionID: uuid.NewString(), UserID: owner, Source: "upload",
		Name: "legacy.txt", MIME: "text/plain", Bytes: 4, SHA256: hash,
		PreviewKind: "text", PublicationID: "test:" + uuid.NewString(),
		Region: "auto", Bucket: "native-library-test", ObjectKey: "workspace/v1/legacy",
	}
	file, err := repo.ReserveVersion(ctx, in, nil)
	require.NoError(t, err)
	_, err = repo.FinishVersion(ctx, owner, file.VersionID, nil)
	require.NoError(t, err)
	message := nativeRoundTestAppend(service.NativeConversationRecord{}, "keep my old text").Turn.Messages[0]
	snapshot := service.NativeConversationSnapshot{Version: 1, Title: "old snapshot", Messages: []service.NativeConversationMessage{message},
		Files: []service.NativeConversationFile{{
			VersionID: local, State: "synced", ResourceID: file.ID, CloudVersionID: file.VersionID,
			Name: "legacy.txt", MIME: "text/plain", Bytes: 4, SHA256: hash,
		}},
	}
	old, conflict, err := svc.Put(ctx, owner, conversation, 0, "", snapshot)
	require.NoError(t, err)
	require.False(t, conflict)
	_, err = repo.SetLibraryMembership(ctx, owner, file.VersionID, false)
	require.NoError(t, err)
	_, err = repo.GetResourceVersion(ctx, owner, file.VersionID, false)
	require.NoError(t, err, "the old chat remains a live reference even after library removal")
	updated := mustAppendNativeRound(t, svc, owner, conversation, nativeRoundTestAppend(old, "continue in v2"))
	require.NoError(t, repo.PermanentlyDeleteResource(ctx, owner, file.ID, file.VersionID))
	changes, err := svc.Changes(ctx, owner, conversation, service.NativeConversationChangeQuery{After: updated.Revision, Limit: 5})
	require.NoError(t, err)
	require.Len(t, changes.Changes, 1)
	require.NotNil(t, changes.LegacySnapshot)
	require.Equal(t, snapshot.Messages, changes.LegacySnapshot.Messages)
	require.Equal(t, "revoked", changes.LegacySnapshot.Files[0].State)
	require.Equal(t, file.ID, changes.LegacySnapshot.Files[0].ResourceID)
	require.Empty(t, changes.LegacySnapshot.Files[0].CloudVersionID)
}

func TestNativeOfficeFileLibraryKeepWhenDeletingConversation(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	ctx := t.Context()
	repo := NewOfficeResourcesRepository(integrationDB)
	conversation, local := uuid.NewString(), uuid.NewString()
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("keep")))
	input := nativeRoundTestAppend(service.NativeConversationRecord{}, "Keep this result")
	input.Turn.Files = []service.NativeConversationFile{{
		VersionID: local, State: "pending", Name: "keep.txt", MIME: "text/plain", SHA256: hash, Bytes: 4, Source: "generated",
	}}
	first := mustAppendNativeRound(t, svc, owner, conversation, input)
	in := service.OfficeResource{
		ID: uuid.NewString(), VersionID: uuid.NewString(), UserID: owner, Source: "generated",
		Name: "keep.txt", MIME: "text/plain", Bytes: 4, SHA256: hash, PreviewKind: "text", PublicationID: "test:" + uuid.NewString(),
		Region: "auto", Bucket: "native-delivery-test", ObjectKey: "workspace/v1/keep",
		Delivery: &service.NativeOfficeDelivery{ConversationID: conversation, TurnID: first.TurnID, LocalVersionID: local},
	}
	file, err := repo.ReserveVersion(ctx, in, nil)
	require.NoError(t, err)
	_, err = repo.FinishVersion(ctx, owner, file.VersionID, nil)
	require.NoError(t, err)
	_, conflict, err := svc.Delete(ctx, owner, conversation, first.Revision, true)
	require.NoError(t, err)
	require.False(t, conflict)
	page, err := repo.ListLibrary(ctx, owner, service.OfficeLibraryFilter{})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, file.VersionID, page.Items[0].VersionID)
	require.True(t, page.Items[0].InLibrary)
	require.True(t, page.Items[0].CanDelete)
	require.Zero(t, page.Items[0].ConversationCount)
}

func TestNativeOfficeFileLibraryVersionHistoryAndExpiredDelivery(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	_, other := nativeRoundTestService(t)
	ctx := t.Context()
	repo := NewOfficeResourcesRepository(integrationDB)
	type delivery struct {
		input service.OfficeResource
		file  service.NativeConversationFile
		turn  service.NativeConversationMutation
	}
	makeDelivery := func(session, local, data, parentLocal, parent string, base service.NativeConversationRecord) delivery {
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
		file := service.NativeConversationFile{
			VersionID: local, State: "pending", Name: "report.txt", MIME: "text/plain",
			SHA256: hash, Bytes: 4, Source: "generated", ParentLocalVersionID: parentLocal, ParentVersionID: parent,
		}
		input := nativeRoundTestAppend(base, "Save report revision")
		input.Turn.Files = []service.NativeConversationFile{file}
		result := mustAppendNativeRound(t, svc, owner, session, input)
		resource := service.OfficeResource{
			ID: uuid.NewString(), VersionID: uuid.NewString(), UserID: owner, Source: "upload",
			Name: file.Name, MIME: file.MIME, Bytes: file.Bytes, SHA256: file.SHA256, PreviewKind: "text",
			PublicationID: "test:" + uuid.NewString(), Region: "auto", Bucket: "native-delivery-test", ObjectKey: "workspace/v1/" + local,
			Delivery: &service.NativeOfficeDelivery{ConversationID: session, TurnID: result.TurnID, LocalVersionID: local},
		}
		return delivery{input: resource, file: file, turn: result}
	}
	finish := func(item delivery, file *service.OfficeResource) service.NativeConversationMutation {
		t.Helper()
		_, err := repo.FinishVersion(ctx, owner, file.VersionID, nil)
		require.NoError(t, err)
		result, err := svc.FileReady(ctx, owner, item.input.Delivery.ConversationID, service.NativeConversationFileReady{
			OperationID: uuid.NewString(), TurnID: item.turn.TurnID, VersionID: item.file.VersionID,
			ResourceID: file.ID, CloudVersionID: file.VersionID, SHA256: item.file.SHA256, Bytes: 4,
		})
		require.NoError(t, err)
		return result
	}
	conversation, parentLocal := uuid.NewString(), uuid.NewString()
	original := makeDelivery(conversation, parentLocal, "base", "", "", service.NativeConversationRecord{})
	parent, err := repo.ReserveVersion(ctx, original.input, nil)
	require.NoError(t, err)
	first := finish(original, parent)
	alias := makeDelivery(uuid.NewString(), parentLocal, "base", "", "", service.NativeConversationRecord{})
	reused, err := repo.ReserveVersion(ctx, alias.input, nil)
	require.NoError(t, err)
	require.Equal(t, parent.VersionID, reused.VersionID, "identical local version uses existing object bytes")
	finish(alias, reused)

	child := makeDelivery(conversation, uuid.NewString(), "edit", parentLocal, "", first.Conversation)
	reserved, err := repo.ReserveVersion(ctx, child.input, nil)
	require.NoError(t, err)
	require.Equal(t, parent.ID, reserved.ID)
	require.Equal(t, parent.VersionID, reserved.ParentVersionID)
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_resource_versions SET updated_at=NOW()-INTERVAL '2 hours' WHERE id=$1`, reserved.VersionID)
	require.NoError(t, err)
	_, err = repo.ListCleanup(ctx, 50)
	require.NoError(t, err)
	replacement := child.input
	replacement.VersionID = uuid.NewString()
	reservedAgain, err := repo.ReserveVersion(ctx, replacement, nil)
	require.NoError(t, err)
	require.Equal(t, parent.ID, reservedAgain.ID)
	require.NotEqual(t, reserved.VersionID, reservedAgain.VersionID, "expired reservation is released without losing upload intent")
	revised := finish(child, reservedAgain)
	require.Equal(t, parent.VersionID, revised.Files[0].ParentVersionID)
	_, _, err = repo.ListFileVersions(ctx, other, parent.ID, "", 1)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	latest, cursor, err := repo.ListFileVersions(ctx, owner, parent.ID, "", 1)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	require.Equal(t, reservedAgain.VersionID, latest[0].VersionID)
	require.Equal(t, "generated", latest[0].Source)
	past, _, err := repo.ListFileVersions(ctx, owner, parent.ID, cursor, 1)
	require.NoError(t, err)
	require.Len(t, past, 1)
	require.Equal(t, parent.VersionID, past[0].VersionID)

	fork := makeDelivery(conversation, uuid.NewString(), "fork", parentLocal, parent.VersionID, revised.Conversation)
	forkedFile, err := repo.ReserveVersion(ctx, fork.input, nil)
	require.NoError(t, err)
	require.NotEqual(t, parent.ID, forkedFile.ID, "a sibling never replaces the current head")
	require.Empty(t, forkedFile.ParentVersionID)
	forked := finish(fork, forkedFile)
	_, _, err = svc.Delete(ctx, owner, conversation, forked.Revision)
	require.NoError(t, err)
	_, err = repo.GetResourceVersion(ctx, owner, reservedAgain.VersionID, false)
	require.NoError(t, err, "another conversation still references this logical file")
	_, err = repo.GetResourceVersion(ctx, owner, forkedFile.VersionID, false)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
}
