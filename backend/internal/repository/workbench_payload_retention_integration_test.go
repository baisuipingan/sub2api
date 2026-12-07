//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchRetentionPreservesLateSearchSettlementAndPartialAnswer(t *testing.T) {
	ctx := context.Background()
	base, input := officeTestAdmission(t)
	repo := base.(*officeAgentRepository)
	preserveWorkbenchSetting(t)
	config, err := json.Marshal(service.WorkbenchConfig{ChatEnabled: true, SearchEnabled: true, AgentGroupID: input.GroupID})
	require.NoError(t, err)
	require.NoError(t, NewSettingRepository(testEntClient(t)).Set(ctx, service.SettingKeyWorkbenchConfig, string(config)))
	_, err = integrationDB.ExecContext(ctx, `UPDATE groups SET platform='openai' WHERE id=$1`, input.GroupID)
	require.NoError(t, err)
	input.BrowserDriven = true
	_, _, err = repo.AdmitRun(ctx, input)
	require.NoError(t, err)
	claimed, _, err := repo.ClaimBrowserStep(ctx, input.UserID, input.RunID, time.Minute)
	require.NoError(t, err)
	lease := *claimed
	op, _, err := repo.PrepareOperation(ctx, lease, service.OfficeOperationPrepare{
		ID: "browser:tool:0:0", Kind: service.OfficeOperationTool, InputHash: strings.Repeat("b", 64),
		Input: json.RawMessage(`{"tool":"web_search","query":"交付"}`), RequestID: uuid.NewString(),
	})
	require.NoError(t, err)
	_, err = repo.DispatchOperation(ctx, lease, op.ID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE users SET balance=1 WHERE id=$1`, input.UserID)
	require.NoError(t, err)
	search := NewHaHaSearchRepository(integrationDB)
	searchID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("workbench-search:"+input.RunID+":"+op.ID)).String()
	_, created, err := search.Reserve(ctx, service.HaHaSearchInput{
		UserID: input.UserID, APIKeyID: input.APIKeyID, OperationID: searchID,
		Query: "交付", Limit: 5, Provider: "deepseek", WorkbenchGroupID: input.GroupID,
		WorkbenchRunID: input.RunID, WorkbenchOperationID: op.ID,
	}, 0.00075, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.True(t, created)
	for _, chunk := range []struct{ id, kind, text string }{
		{"delta:a", "assistant.delta", `{"text":"部分","operation_id":"browser:model:0"}`},
		{"summary:a", "reasoning.delta", `{"text":"摘要"}`},
		{"delta:b", "assistant.delta", `{"text":"回答","operation_id":"browser:model:0"}`},
		{"delta:abandoned", "assistant.delta", `{"text":"已丢弃的回答","operation_id":"browser:model:1"}`},
		{"summary:abandoned", "reasoning.delta", `{"text":"已丢弃的摘要","operation_id":"browser:model:1"}`},
		{"retry:one", "model.retrying", `{"operation_id":"browser:model:1","attempt":1,"max_retries":2}`},
		{"delta:c", "assistant.delta", `{"text":"下一步","operation_id":"browser:model:1:retry:1"}`},
		{"summary:b", "reasoning.delta", `{"text":"继续","operation_id":"browser:model:1:retry:1"}`},
	} {
		_, err := repo.AppendEvent(ctx, lease, chunk.id, chunk.kind, json.RawMessage(chunk.text))
		require.NoError(t, err)
	}
	_, err = repo.CancelRun(ctx, lease.Run.UserID, lease.Run.ID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET finished_at=NOW()-INTERVAL '2 days' WHERE id=$1`, lease.Run.ID)
	require.NoError(t, err)
	cutoff := time.Now().Add(-24 * time.Hour)
	require.NoError(t, repo.SweepWorkbenchPayloads(ctx, cutoff, cutoff, 20))
	var snapshots, retries, deltas int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FILTER(WHERE event_type='assistant.partial'),
		COUNT(*) FILTER(WHERE event_type='model.retrying'),
		COUNT(*) FILTER(WHERE event_type IN ('assistant.delta','reasoning.delta')) FROM office_agent_run_events WHERE run_id=$1`, lease.Run.ID).Scan(&snapshots, &retries, &deltas))
	require.Equal(t, 1, snapshots)
	require.Equal(t, 1, retries)
	require.Zero(t, deltas)
	var snapshot string
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT payload::text FROM office_agent_run_events
		WHERE run_id=$1 AND event_type='assistant.partial'`, lease.Run.ID).Scan(&snapshot))
	require.JSONEq(t, `{"text":"部分回答\n\n下一步","reasoning_summary":"摘要继续"}`, snapshot)
	// A late result can still settle with the original dispatch identity; it only
	// stores a bounded projection and its replay fingerprint after compaction.
	settled, err := search.Finish(ctx, input.UserID, searchID, []websearch.SearchResult{{URL: "https://example.org/", Title: "来源", Snippet: "temporary payload"}}, "")
	require.NoError(t, err)
	receipt, err := json.Marshal(settled)
	require.NoError(t, err)
	result := service.OfficeOperationResult{Output: receipt}
	for range 2 {
		stored, err := repo.RecordOperationResult(ctx, lease, op.ID, result)
		require.NoError(t, err)
		require.NotNil(t, stored.Result)
		require.JSONEq(t, `null`, string(stored.Result.Output))
		require.JSONEq(t, `{"tool":"web_search"}`, string(stored.Input))
		require.NotNil(t, stored.ToolProjection)
		require.Equal(t, "completed", stored.ToolProjection.Detail.State)
		require.Equal(t, "交付", stored.ToolProjection.Detail.Query)
		require.Len(t, stored.ToolProjection.Citations, 1)
	}
	changed := service.OfficeOperationResult{Output: json.RawMessage(`{"provider":"deepseek","results":[]}`)}
	_, err = repo.RecordOperationResult(ctx, lease, op.ID, changed)
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	var receipts int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_logs WHERE user_id=$1 AND request_id=$2`,
		lease.Run.UserID, "hahacode-search:"+searchID).Scan(&receipts))
	require.Equal(t, 1, receipts)
	require.NoError(t, repo.SweepWorkbenchPayloads(ctx, cutoff, cutoff, 20))
}

func TestWorkbenchRetentionProtectsLegacyActiveHistoryUntilRunExpires(t *testing.T) {
	ctx := context.Background()
	base, historical := officeTestAdmission(t)
	repo := base.(*officeAgentRepository)
	historical.Mode, historical.BrowserDriven = "chat", true
	_, _, err := repo.AdmitRun(ctx, historical)
	require.NoError(t, err)
	lease, _, err := repo.ClaimBrowserStep(ctx, historical.UserID, historical.RunID, time.Minute)
	require.NoError(t, err)
	op := officePrepared(t, repo, *lease, "browser:model:0")
	_, err = repo.DispatchOperation(ctx, *lease, op.ID)
	require.NoError(t, err)
	result := service.OfficeOperationResult{Output: json.RawMessage(`{"private":"temporary raw model result"}`), HTTPStatus: 200}
	_, err = repo.RecordOperationResult(ctx, *lease, op.ID, result)
	require.NoError(t, err)
	_, err = repo.FinishRun(ctx, *lease, service.OfficeRunCompleted, json.RawMessage(`"visible answer"`), "", "")
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET finished_at=NOW()-INTERVAL '2 days' WHERE id=$1`, historical.RunID)
	require.NoError(t, err)
	active := historical
	active.RunID, active.IdempotencyKey = uuid.NewString(), uuid.NewString()
	_, _, err = repo.AdmitRun(ctx, active)
	require.NoError(t, err)
	cutoff := time.Now().Add(-24 * time.Hour)
	require.NoError(t, repo.SweepWorkbenchPayloads(ctx, cutoff, cutoff, 20))
	stored, err := repo.GetOperation(ctx, historical.UserID, historical.RunID, op.ID)
	require.NoError(t, err)
	require.JSONEq(t, string(result.Output), string(stored.Result.Output))
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET updated_at=NOW()-INTERVAL '2 days' WHERE id=$1`, active.RunID)
	require.NoError(t, err)
	require.NoError(t, repo.SweepWorkbenchPayloads(ctx, cutoff, cutoff, 20))
	stored, err = repo.GetOperation(ctx, historical.UserID, historical.RunID, op.ID)
	require.NoError(t, err)
	require.JSONEq(t, `null`, string(stored.Result.Output))
	require.Equal(t, 200, stored.Result.HTTPStatus)
	require.JSONEq(t, `{}`, string(stored.Input))
	require.NotEmpty(t, stored.ResultHash)
	expired, err := repo.GetRun(ctx, active.UserID, active.RunID)
	require.NoError(t, err)
	require.Equal(t, service.OfficeRunFailed, expired.Status)
	require.Equal(t, "WORKBENCH_RUN_EXPIRED", expired.ErrorCode)
	stored, err = repo.RecordOperationResult(ctx, *lease, op.ID, result)
	require.NoError(t, err)
	require.JSONEq(t, `null`, string(stored.Result.Output))
	messages, err := repo.ListMessages(ctx, historical.UserID, historical.ConversationID, 0, 10)
	require.NoError(t, err)
	require.Len(t, messages, 3)
	require.JSONEq(t, `"visible answer"`, string(messages[1].Content))
}
