//go:build integration

package repository

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeConversationDeliveryAndAdminProjection(t *testing.T) {
	svc, owner := nativeRoundTestService(t)
	_, other := nativeRoundTestService(t)
	ctx := t.Context()
	sessionID, localVersion := uuid.NewString(), uuid.NewString()
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("final")))
	input := nativeRoundTestAppend(service.NativeConversationRecord{}, "Generate the report")
	input.Turn.Files = []service.NativeConversationFile{{VersionID: localVersion, State: "pending", Name: "report.txt", MIME: "text/plain", SHA256: hash, Bytes: 5, Source: "generated"}}
	input.Turn.OutputVersionIDs = []string{localVersion}
	input.Turn.Context = &service.NativeConversationReplay{
		Version:  1,
		Context:  service.NativeConversationReplayContext{Version: 1},
		Messages: []service.NativeConversationReplayMessage{{Role: "user", Timestamp: 1, Content: json.RawMessage(`"private replay content"`)}},
	}
	first := mustAppendNativeRound(t, svc, owner, sessionID, input)
	forkInput := service.NativeConversationFork{OperationID: uuid.NewString(), TurnID: first.TurnID}
	_, _, err := svc.Fork(ctx, owner, sessionID, forkInput)
	require.ErrorIs(t, err, service.ErrNativeConversationForkFilesPending)

	files := NewOfficeResourcesRepository(integrationDB)
	resource := service.OfficeResource{ID: uuid.NewString(), VersionID: uuid.NewString(), UserID: owner, Source: "upload", Name: "report.txt", MIME: "text/plain", Bytes: 5,
		SHA256: hash, PreviewKind: "text", PublicationID: "test:" + uuid.NewString(), Region: "auto", Bucket: "native-delivery-test", ObjectKey: "workspace/v1/example",
		Delivery: &service.NativeOfficeDelivery{ConversationID: sessionID, TurnID: first.TurnID, LocalVersionID: localVersion}}
	reserved, err := files.ReserveVersion(ctx, resource, nil)
	require.NoError(t, err)
	require.Equal(t, "pending", reserved.State)
	_, err = files.FinishVersion(ctx, owner, reserved.VersionID, nil)
	require.NoError(t, err)
	listed, _, err := files.ListResources(ctx, owner, "", 20)
	require.NoError(t, err)
	require.Empty(t, listed)

	ready := service.NativeConversationFileReady{OperationID: uuid.NewString(), TurnID: first.TurnID, VersionID: localVersion, ResourceID: reserved.ID, CloudVersionID: reserved.VersionID, SHA256: hash, Bytes: 5}
	_, err = svc.FileReady(ctx, other, sessionID, ready)
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)
	confirmed, err := svc.FileReady(ctx, owner, sessionID, ready)
	require.NoError(t, err)
	require.Equal(t, first.Revision+1, confirmed.Revision)
	again, err := svc.FileReady(ctx, owner, sessionID, ready)
	require.NoError(t, err)
	require.Equal(t, confirmed, again)
	ready.OperationID = uuid.NewString()
	again, err = svc.FileReady(ctx, owner, sessionID, ready)
	require.NoError(t, err)
	require.Equal(t, confirmed.Revision, again.Revision)

	detail, err := svc.AdminDetail(ctx, owner, sessionID, 0)
	require.NoError(t, err)
	require.Len(t, detail.Turns, 1)
	require.Nil(t, detail.Turns[0].Context)
	require.Equal(t, "synced", detail.Turns[0].Files[0].State)
	require.Equal(t, "generated", detail.Turns[0].Files[0].Source)
	require.Equal(t, reserved.VersionID, detail.Turns[0].Files[0].CloudVersionID)
	list, err := svc.AdminList(ctx, owner, "", 1)
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.Equal(t, owner, list.Items[0].UserID)

	left := mustAppendNativeRound(t, svc, owner, sessionID, nativeRoundTestAppend(first.Conversation, "left"))
	branch := mustAppendNativeRound(t, svc, owner, sessionID, nativeRoundTestAppend(first.Conversation, "right"))
	require.True(t, branch.Branched)
	branchHistory, err := svc.Changes(ctx, owner, branch.Conversation.ID, service.NativeConversationChangeQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, branchHistory.Changes, 2)
	require.Equal(t, "synced", branchHistory.Changes[0].Turn.Files[0].State)
	require.Equal(t, reserved.VersionID, branchHistory.Changes[0].Turn.Files[0].CloudVersionID)
	manual, conflict, err := svc.Fork(ctx, owner, sessionID, forkInput)
	require.NoError(t, err)
	require.False(t, conflict)
	selectedHistory, err := svc.Changes(ctx, owner, manual.Conversation.ID, service.NativeConversationChangeQuery{Limit: 10})
	require.NoError(t, err)
	require.Len(t, selectedHistory.Changes, 1)
	require.Equal(t, reserved.VersionID, selectedHistory.Changes[0].Turn.Files[0].CloudVersionID)
	_, conflict, err = svc.Delete(ctx, owner, sessionID, left.Revision)
	require.NoError(t, err)
	require.False(t, conflict)
	_, err = files.GetResourceVersion(ctx, owner, reserved.VersionID, false)
	require.NoError(t, err, "the branch still references the delivery")

	_, conflict, err = svc.Delete(ctx, owner, branch.Conversation.ID, branch.Revision)
	require.NoError(t, err)
	require.False(t, conflict)
	_, err = files.GetResourceVersion(ctx, owner, reserved.VersionID, false)
	require.NoError(t, err, "the manual fork still references the delivery")
	_, conflict, err = svc.Delete(ctx, owner, manual.Conversation.ID, manual.Revision)
	require.NoError(t, err)
	require.False(t, conflict)
	_, err = files.GetResourceVersion(ctx, owner, reserved.VersionID, false)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	_, err = svc.AdminDetail(ctx, owner, sessionID, 0)
	require.ErrorIs(t, err, service.ErrNativeConversationNotFound)
}
