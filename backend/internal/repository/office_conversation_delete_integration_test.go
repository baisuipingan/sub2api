//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDeleteOfficeConversationRemovesDataAndRetriesExclusiveStorage(t *testing.T) {
	ctx := context.Background()
	agent, in, resources, svc, store := officeResourceFixture(t)
	chat := officeChatRepo(t, agent)
	dispatch := agent.(*officeAgentRepository)

	original, err := svc.Upload(ctx, in.UserID, "source.txt", []byte("source"), "independent-source")
	require.NoError(t, err)
	in.InputResources = []service.OfficeResourceVersion{{ResourceID: original.ID, VersionID: original.VersionID}}
	lease := officeResourceClaim(t, agent, in)
	reserve := func(run *service.OfficeRunLease, parent *service.OfficeResource, name, mime string, preview, ready bool) *service.OfficeResource {
		t.Helper()
		id, version := uuid.NewString(), uuid.NewString()
		file := service.OfficeResource{ID: id, VersionID: version, UserID: run.Run.UserID, RunID: run.Run.ID,
			PublicationID: uuid.NewString(), Name: name, MIME: mime, Bytes: 1, SHA256: strings.Repeat("a", 64),
			Source: "generated", Endpoint: "https://private.example", Region: "auto", Bucket: "private-files",
			ObjectKey: "workspace/v1/resources/" + version + "/original", PreviewKind: "unsupported"}
		if parent != nil {
			file.ID, file.ParentVersionID = parent.ID, parent.VersionID
		}
		if preview {
			file.PreviewKey = path.Join(path.Dir(file.ObjectKey), "preview")
			require.NoError(t, store.Put(ctx, file.PreviewKey, "application/pdf", []byte("preview")))
		}
		reserved, err := resources.ReserveVersion(ctx, file, run)
		require.NoError(t, err)
		require.NoError(t, store.Put(ctx, reserved.ObjectKey, mime, []byte("x")))
		if ready {
			reserved, err = resources.FinishVersion(ctx, in.UserID, file.VersionID, run)
			require.NoError(t, err)
		}
		return reserved
	}
	textMIME := "text/plain"
	docxMIME := "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	editedUpload := reserve(lease, original, original.Name, textMIME, false, true)
	shared := reserve(lease, nil, "shared.txt", textMIME, false, true)
	exclusive := reserve(lease, nil, "exclusive.docx", docxMIME, true, true)
	pending := reserve(lease, nil, "pending.txt", textMIME, false, false)
	printKey := path.Join(path.Dir(exclusive.ObjectKey), "print.pdf")
	require.NoError(t, store.Put(ctx, printKey, "application/pdf", []byte("uncommitted print")))

	snapshot, err := svc.SaveWorkspace(ctx, *lease, service.OfficeWorkspaceSave{
		OperationID: "first-snapshot", Files: []service.OfficeWorkspaceFile{officeWorkspaceFile("output/note.txt", []byte("temp"))},
	})
	require.NoError(t, err)
	var snapshotKey string
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT object_key FROM office_workspace_snapshots WHERE id=$1", snapshot.SnapshotID).Scan(&snapshotKey))
	_, err = chat.SaveCheckpoint(ctx, *lease, json.RawMessage(`{"history":"conversation-only"}`), 0, "checkpoint")
	require.NoError(t, err)
	officePrepared(t, agent, *lease, "test-operation")

	_, err = integrationDB.ExecContext(ctx, `INSERT INTO office_agent_context_summaries(conversation_id,user_id,version,operation_id,content,through_message_id,source_hash)
		SELECT conversation_id,user_id,1,'summary','private summary',id,$2 FROM office_agent_messages WHERE run_id=$1`, in.RunID, in.RequestHash)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO office_agent_replay_checkpoints(id,user_id,conversation_id,before_sequence,content,published)
		VALUES($1,$2,$3,1,'{"private":"checkpoint"}',true)`, uuid.NewString(), in.UserID, in.ConversationID)
	require.NoError(t, err)

	nodeID, jobKey := uuid.NewString(), uuid.NewString()
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO workbench_office_nodes(id,name,url,state,max_concurrent,token_encrypted) VALUES($1,'test',$2,'active',1,'fixture')`, nodeID, "https://"+nodeID+".example.test")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, `DELETE FROM workbench_office_dispatch WHERE job_key=$1`, jobKey)
		_, _ = integrationDB.ExecContext(ctx, `DELETE FROM workbench_office_nodes WHERE id=$1`, nodeID)
	})
	_, err = dispatch.QueueOfficeDispatch(ctx, service.OfficeDispatch{Key: jobKey, UserID: in.UserID, RunID: in.RunID})
	require.NoError(t, err)
	job, err := dispatch.AssignOfficeDispatch(ctx, jobKey, nodeID, 1)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, dispatch.SaveOfficeDispatchReceipt(ctx, *job, json.RawMessage(`{"private":"operation output"}`)))

	other := officeNextAdmission(in, "referenced another conversation's file")
	other.ConversationID, other.Mode = uuid.NewString(), "chat"
	other.InputResources = []service.OfficeResourceVersion{{ResourceID: shared.ID, VersionID: shared.VersionID}}
	_, err = agent.CreateConversation(ctx, other.UserID, other.ConversationID, "keep")
	require.NoError(t, err)
	_, _, err = agent.AdmitRun(ctx, other)
	require.NoError(t, err)
	otherLease := officeClaimPreset(t, chat, "chat", other.RunID)
	sharedEdit := reserve(otherLease, shared, shared.Name, textMIME, false, true)

	require.ErrorIs(t, chat.DeleteConversation(ctx, in.UserID+10_000_000, in.ConversationID), service.ErrOfficeNotFound)
	require.NoError(t, chat.DeleteConversation(ctx, in.UserID, in.ConversationID))
	require.ErrorIs(t, chat.DeleteConversation(ctx, in.UserID, in.ConversationID), service.ErrOfficeNotFound)
	_, err = agent.GetRun(ctx, in.UserID, in.RunID)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	_, _, _, _, err = chat.MessagePage(ctx, in.UserID, in.ConversationID, 0)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	_, err = resources.FinishVersion(ctx, in.UserID, pending.VersionID, lease)
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
	_, err = resources.FinishSnapshot(ctx, *lease, snapshot.SnapshotID)
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
	require.ErrorIs(t, dispatch.SaveOfficeDispatchReceipt(ctx, *job, json.RawMessage(`{"late":true}`)), service.ErrOfficeConflict)
	require.NoError(t, dispatch.FinishOfficeDispatch(ctx, *job, "done"))
	purge, err := dispatch.OfficeDispatch(ctx, jobKey)
	require.NoError(t, err)
	require.NotNil(t, purge)
	require.True(t, purge.PurgePending)
	require.Empty(t, purge.Receipt)
	require.NoError(t, dispatch.FinishOfficeDispatch(ctx, *purge, "cancelled"))
	job, err = dispatch.QueueOfficeDispatch(ctx, service.OfficeDispatch{Key: jobKey, UserID: in.UserID, RunID: in.RunID})
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	require.Nil(t, job)
	job, err = dispatch.QueueOfficeDispatch(ctx, service.OfficeDispatch{Key: jobKey, UserID: in.UserID, VersionID: exclusive.VersionID})
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	require.Nil(t, job)

	var remaining int
	for _, table := range []string{"office_agent_messages", "office_agent_operations", "office_agent_run_events", "office_agent_run_outbox", "office_checkpoints.snapshots"} {
		require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE run_id=$1", in.RunID).Scan(&remaining))
		require.Zero(t, remaining, table)
	}
	for _, table := range []string{"office_agent_context_summaries", "office_agent_replay_checkpoints", "office_resource_refs"} {
		require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE conversation_id=$1", in.ConversationID).Scan(&remaining))
		require.Zero(t, remaining, table)
	}
	listed, _, err := resources.ListResources(ctx, in.UserID, "", 20)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	for _, file := range listed {
		require.Contains(t, []string{original.VersionID, sharedEdit.VersionID}, file.VersionID)
	}
	pinned, err := resources.GetResourceVersion(ctx, in.UserID, shared.VersionID, true)
	require.NoError(t, err)
	require.Equal(t, "output", pinned.Role)
	require.Empty(t, pinned.RunID)

	store.failDelete = true
	svc.Cleanup(ctx)
	for _, key := range []string{exclusive.ObjectKey, exclusive.PreviewKey, printKey, snapshotKey} {
		_, err := store.Get(ctx, key, service.OfficeResourceMaxBytes)
		require.NoError(t, err, key)
	}
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM office_resource_versions WHERE id=$1 AND state='deleting'`, exclusive.VersionID).Scan(&remaining))
	require.Equal(t, 1, remaining, "a failed delete retains enough information to retry")
	store.failDelete = false
	svc.Cleanup(ctx)
	for _, key := range []string{editedUpload.ObjectKey, exclusive.ObjectKey, exclusive.PreviewKey, printKey, snapshotKey} {
		_, err := store.Get(ctx, key, service.OfficeResourceMaxBytes)
		require.ErrorIs(t, err, service.ErrOfficeNotFound, key)
	}
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM office_workspace_snapshots WHERE id=$1`, snapshot.SnapshotID).Scan(&remaining))
	require.Zero(t, remaining, "workspace snapshots are finalized after object removal")
	_, err = store.Get(ctx, pending.ObjectKey, 100)
	require.NoError(t, err, "a pending upload stays on a grace period while a worker may still be writing")
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_resource_versions SET cleanup_not_before=NOW()-INTERVAL '1 second' WHERE id=$1`, pending.VersionID)
	require.NoError(t, err)
	svc.Cleanup(ctx)
	_, err = store.Get(ctx, pending.ObjectKey, 100)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	for _, file := range []*service.OfficeResource{original, shared, sharedEdit} {
		_, err := store.Get(ctx, file.ObjectKey, 100)
		require.NoError(t, err, file.Name)
	}

	last := officeNextAdmission(in, "reused the child with a detached ancestor")
	last.ConversationID = uuid.NewString()
	last.InputResources = []service.OfficeResourceVersion{{ResourceID: sharedEdit.ID, VersionID: sharedEdit.VersionID}}
	_, err = agent.CreateConversation(ctx, last.UserID, last.ConversationID, "last reference")
	require.NoError(t, err)
	_, _, err = agent.AdmitRun(ctx, last)
	require.NoError(t, err)

	require.NoError(t, chat.DeleteConversation(ctx, other.UserID, other.ConversationID))
	svc.Cleanup(ctx)
	for _, file := range []*service.OfficeResource{shared, sharedEdit} {
		_, err := store.Get(ctx, file.ObjectKey, 100)
		require.NoError(t, err, file.Name)
	}
	require.NoError(t, chat.DeleteConversation(ctx, last.UserID, last.ConversationID))
	// Leaf and parent are picked in that order by successive bounded sweeps.
	svc.Cleanup(ctx)
	svc.Cleanup(ctx)
	for _, file := range []*service.OfficeResource{shared, sharedEdit} {
		_, err := store.Get(ctx, file.ObjectKey, 100)
		require.ErrorIs(t, err, service.ErrOfficeNotFound, file.Name)
	}
	_, err = store.Get(ctx, original.ObjectKey, 100)
	require.NoError(t, err, "the uploaded original can be reused independently of both conversations")
}

func TestDeleteOfficeConversationPurgesSearchPayloadAndPreservesSettlement(t *testing.T) {
	ctx := context.Background()
	agent, in := officeTestAdmission(t)
	cleanupHaHaSearchUsage(t, in.UserID)
	_, _, err := agent.AdmitRun(ctx, in)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE users SET balance=1 WHERE id=$1`, in.UserID)
	require.NoError(t, err)

	search := NewHaHaSearchRepository(integrationDB)
	start := func(operation string) service.HaHaSearchInput {
		t.Helper()
		input := service.HaHaSearchInput{UserID: in.UserID, APIKeyID: in.APIKeyID, OperationID: uuid.NewString(),
			Query: "private query", Limit: 5, Provider: "brave", WorkbenchRunID: in.RunID, WorkbenchOperationID: operation}
		_, reserved, err := search.Reserve(ctx, input, 0.12, time.Now().Add(time.Minute))
		require.NoError(t, err)
		require.True(t, reserved)
		return input
	}
	results := []websearch.SearchResult{{URL: "https://example.com", Title: "Private result"}}
	settled := start("completed-search")
	_, err = search.Finish(ctx, in.UserID, settled.OperationID, results, "")
	require.NoError(t, err)
	pending := start("running-search")
	assertHaHaSearchBalance(t, in.UserID, .76, .12)

	require.NoError(t, officeChatRepo(t, agent).DeleteConversation(ctx, in.UserID, in.ConversationID))
	settledReplay, reserved, err := search.Reserve(ctx, settled, .12, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.False(t, reserved)
	require.True(t, settledReplay.PayloadPurged)
	require.Equal(t, service.HaHaSearchSucceeded, settledReplay.Status)
	require.Empty(t, settledReplay.Query)
	require.Empty(t, settledReplay.Results)

	late, err := search.Finish(ctx, in.UserID, pending.OperationID, results, "")
	require.NoError(t, err)
	require.Equal(t, service.HaHaSearchSucceeded, late.Status)
	require.True(t, late.PayloadPurged)
	require.Empty(t, late.Query)
	require.Empty(t, late.Results)
	assertHaHaSearchBalance(t, in.UserID, .76, 0)
	var usage int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_logs WHERE user_id=$1 AND search_provider='brave'`, in.UserID).Scan(&usage))
	require.Equal(t, 2, usage)

	pending.OperationID, pending.WorkbenchOperationID = uuid.NewString(), "late-new-search"
	_, reserved, err = search.Reserve(ctx, pending, .12, time.Now().Add(time.Minute))
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
	require.False(t, reserved)
	assertHaHaSearchBalance(t, in.UserID, .76, 0)
}

func TestDeleteOfficeConversationSupportsExistingSoftDeletedRow(t *testing.T) {
	ctx := context.Background()
	agent, in := officeTestAdmission(t)
	chat := officeChatRepo(t, agent)
	_, _, err := agent.AdmitRun(ctx, in)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_agent_conversations SET deleted_at=NOW() WHERE id=$1`, in.ConversationID)
	require.NoError(t, err)
	admin := agent.(service.OfficeAdminRepository)
	_, err = admin.AdminRun(ctx, in.RunID)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	_, err = agent.(*officeAgentRepository).AdminToolRun(ctx, in.RunID)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	require.NoError(t, chat.DeleteConversation(ctx, in.UserID, in.ConversationID))
	var remaining int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM office_agent_conversations WHERE id=$1`, in.ConversationID).Scan(&remaining))
	require.Zero(t, remaining)
}

func TestDeleteOfficeConversationRetiresConversationRunAndIdempotencyIdentities(t *testing.T) {
	ctx := context.Background()
	agent, in := officeTestAdmission(t)
	_, _, err := agent.AdmitRun(ctx, in)
	require.NoError(t, err)
	require.NoError(t, officeChatRepo(t, agent).DeleteConversation(ctx, in.UserID, in.ConversationID))

	_, err = agent.CreateConversation(ctx, in.UserID, in.ConversationID, "a delayed recreate")
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	replacement := officeNextAdmission(in, "replacement")
	replacement.ConversationID = uuid.NewString()
	_, err = agent.CreateConversation(ctx, in.UserID, replacement.ConversationID, "replacement")
	require.NoError(t, err)
	oldID := replacement
	oldID.RunID = in.RunID
	_, _, err = agent.AdmitRun(ctx, oldID)
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	oldIdempotency := replacement
	oldIdempotency.IdempotencyKey = in.IdempotencyKey
	_, _, err = agent.AdmitRun(ctx, oldIdempotency)
	require.ErrorIs(t, err, service.ErrOfficeConflict)

	_, another := officeTestAdmission(t)
	another.RunID = in.RunID
	_, _, err = agent.AdmitRun(ctx, another)
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	_, _, err = agent.AdmitRun(ctx, replacement)
	require.NoError(t, err)
}
