//go:build integration

package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestOfficeAgentAdmissionRejectsStaleAgentCatalog(t *testing.T) {
	ctx := context.Background()
	repo, input := officeTestAdmission(t)
	preserveWorkbenchSetting(t)
	key := service.SettingKeyWorkbenchConfig
	save := func(model string) string {
		t.Helper()
		raw := fmt.Sprintf(`{"enabled":true,"group_id":%d,"models":[{"id":%q}]}`, input.GroupID, model)
		_, err := integrationDB.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES($1,$2)
			ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value`, key, raw)
		require.NoError(t, err)
		return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	}
	input.Mode = "chat"
	input.BrowserDriven = true
	input.AgentConfigRevision = save(input.Model)
	run, created, err := repo.AdmitRun(ctx, input)
	require.NoError(t, err)
	require.True(t, created)

	newRevision := save("replacement-model")
	replay, created, err := repo.AdmitRun(ctx, input)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, run.ID, replay.ID)

	input.RunID, input.IdempotencyKey = uuid.NewString(), uuid.NewString()
	_, _, err = repo.AdmitRun(ctx, input)
	require.ErrorIs(t, err, service.ErrOfficeRouteChanged)
	_, err = repo.CancelRun(ctx, input.UserID, run.ID)
	require.NoError(t, err)
	input.AgentConfigRevision, input.Model = newRevision, "replacement-model"
	_, created, err = repo.AdmitRun(ctx, input)
	require.NoError(t, err)
	require.True(t, created)
}

func TestSavedWorkbenchConfigRebindsOnlyManagedKeys(t *testing.T) {
	ctx := context.Background()
	_, run := officeTestAdmission(t)
	preserveWorkbenchSetting(t)
	client := testEntClient(t)
	ordinary := mustCreateApiKey(t, client, &service.APIKey{UserID: run.UserID, GroupID: &run.GroupID})
	target := mustCreateGroup(t, client, &service.Group{Name: "workbench-target-" + uuid.NewString(), Platform: service.PlatformOpenAI})
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), `DELETE FROM api_keys WHERE user_id=$1`, run.UserID)
		require.NoError(t, err)
		_, err = integrationDB.ExecContext(context.Background(), `DELETE FROM groups WHERE id=$1`, target.ID)
		require.NoError(t, err)
	})
	settings := NewSettingRepository(client).(*settingRepository)
	raw, err := json.Marshal(service.WorkbenchConfig{ChatEnabled: true, AgentGroupID: target.ID})
	require.NoError(t, err)
	_, hashes, err := settings.SaveWorkbenchConfig(ctx, string(raw), target.ID, "")
	require.NoError(t, err)
	var groupID int64
	var keyHash string
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT group_id,encode(sha256(convert_to(key,'UTF8')),'hex') FROM api_keys WHERE id=$1`, run.APIKeyID).Scan(&groupID, &keyHash))
	require.Equal(t, target.ID, groupID)
	require.Contains(t, hashes, keyHash)
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT group_id FROM api_keys WHERE id=$1`, ordinary.ID).Scan(&groupID))
	require.Equal(t, run.GroupID, groupID)
	invalid, err := json.Marshal(service.WorkbenchConfig{ChatEnabled: true, AgentGroupID: run.GroupID})
	require.NoError(t, err)
	_, _, err = settings.SaveWorkbenchConfig(ctx, string(invalid), run.GroupID, "")
	require.ErrorIs(t, err, service.ErrWorkbenchInvalid)
	saved, err := settings.GetValue(ctx, service.SettingKeyWorkbenchConfig)
	require.NoError(t, err)
	require.JSONEq(t, string(raw), saved)
}

func TestSavedWorkbenchConfigKeepsBudgetWhenOmitted(t *testing.T) {
	ctx := context.Background()
	preserveWorkbenchSetting(t)
	preserveWorkbenchSettingKey(t, service.SettingKeyWorkbenchProfileCatalog)
	repo := NewSettingRepository(testEntClient(t)).(*settingRepository)
	require.NoError(t, repo.Delete(ctx, service.SettingKeyWorkbenchConfig))
	require.NoError(t, repo.Delete(ctx, service.SettingKeyWorkbenchProfileCatalog))
	explicit := `{"chat_enabled":false,"files_enabled":true,"max_output_tokens":16384}`
	saved, _, err := repo.SaveWorkbenchConfig(ctx, explicit, 0, "")
	require.NoError(t, err)
	require.JSONEq(t, explicit, saved)

	saved, _, err = repo.SaveWorkbenchConfig(ctx, `{"chat_enabled":false,"files_enabled":false}`, 0, "")
	require.NoError(t, err)
	require.JSONEq(t, `{"chat_enabled":false,"files_enabled":false,"max_output_tokens":16384}`, saved)

	const provider = `{"chat_enabled":false,"files_enabled":true,"output_limit_mode":"provider"}`
	saved, _, err = repo.SaveWorkbenchConfig(ctx, provider, 0, "")
	require.NoError(t, err)
	require.JSONEq(t, provider, saved)

	saved, _, err = repo.SaveWorkbenchConfig(ctx, explicit, 0, "")
	require.NoError(t, err)
	require.JSONEq(t, provider, saved)

	const custom = `{"chat_enabled":false,"files_enabled":true,"output_limit_mode":"custom","max_output_tokens":8192}`
	saved, _, err = repo.SaveWorkbenchConfig(ctx, custom, 0, "")
	require.NoError(t, err)
	require.JSONEq(t, custom, saved)

	saved, _, err = repo.SaveWorkbenchConfig(ctx, explicit, 0, "")
	require.NoError(t, err)
	require.JSONEq(t, custom, saved)
}

func TestOfficeAgentAdmissionAllowsProviderOutputForBrowserRuns(t *testing.T) {
	ctx := context.Background()
	repo, request := officeTestAdmission(t)
	request.Limits.MaxOutputTokens = 0
	_, _, err := repo.AdmitRun(ctx, request)
	require.ErrorIs(t, err, service.ErrOfficeInvalid)

	request.BrowserDriven = true
	request.Mode = "chat"
	run, created, err := repo.AdmitRun(ctx, request)
	require.NoError(t, err)
	require.True(t, created)
	require.Zero(t, run.Limits.MaxOutputTokens)
}

func TestWorkbenchProfilePublicationGuardsConfigEachWayAndAdmission(t *testing.T) {
	ctx := context.Background()
	preserveWorkbenchSetting(t)
	preserveWorkbenchSettingKey(t, service.SettingKeyWorkbenchProfileCatalog)
	settings := NewSettingRepository(testEntClient(t)).(*settingRepository)
	repo, request := officeTestAdmission(t)
	const original = `{"chat_enabled":true}`
	const next = `{"chat_enabled":false}`
	const catalog = `{"schema_version":1,"revision":"test"}`
	digest := func(raw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) }
	require.NoError(t, settings.Delete(ctx, service.SettingKeyWorkbenchProfileCatalog))
	_, _, err := settings.SaveWorkbenchConfig(ctx, original, 0, "")
	require.NoError(t, err)
	require.ErrorIs(t, settings.SaveWorkbenchProfileCatalog(ctx, "", catalog, digest(next)), service.ErrWorkbenchProfileCatalogChanged)
	require.NoError(t, settings.SaveWorkbenchProfileCatalog(ctx, "", catalog, digest(original)))
	_, _, err = settings.SaveWorkbenchConfig(ctx, next, 0, "")
	require.ErrorIs(t, err, service.ErrWorkbenchProfileCatalogChanged)
	request.Mode = "chat"
	request.BrowserDriven = true
	request.AgentConfigRevision = digest(original)
	request.ProfileCatalogDigest = digest("")
	_, _, err = repo.AdmitRun(ctx, request)
	require.ErrorIs(t, err, service.ErrOfficeRouteChanged)
	request.ProfileCatalogDigest = digest(catalog)
	run, created, err := repo.AdmitRun(ctx, request)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, settings.SaveWorkbenchProfileCatalog(ctx, catalog, "", digest(original)))
	replay, created, err := repo.AdmitRun(ctx, request)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, run.ID, replay.ID)
}

func preserveWorkbenchSetting(t *testing.T) {
	t.Helper()
	preserveWorkbenchSettingKey(t, service.SettingKeyWorkbenchConfig)
}

func preserveWorkbenchSettingKey(t *testing.T, key string) {
	t.Helper()
	ctx := context.Background()
	// Settings are global to the isolated integration database.
	var previous string
	if err := integrationDB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&previous); err == nil {
		t.Cleanup(func() {
			_, err := integrationDB.ExecContext(context.Background(), `INSERT INTO settings(key,value) VALUES($1,$2)
				ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value`, key, previous)
			require.NoError(t, err)
		})
	} else {
		require.ErrorIs(t, err, sql.ErrNoRows)
		t.Cleanup(func() {
			_, err := integrationDB.ExecContext(context.Background(), `DELETE FROM settings WHERE key=$1`, key)
			require.NoError(t, err)
		})
	}
}

func officeTestAdmission(t *testing.T) (service.OfficeAgentRepository, service.OfficeRunAdmission) {
	t.Helper()
	ctx := context.Background()
	var userID, groupID, keyID int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO users(email,password_hash) VALUES($1,'office-test') RETURNING id`, uuid.NewString()+"@office.test").Scan(&userID))
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO groups(name) VALUES($1) RETURNING id`, "office-"+uuid.NewString()).Scan(&groupID))
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO api_keys(user_id,group_id,key,name,purpose) VALUES($1,$2,$3,'office-test','workbench') RETURNING id`, userID, groupID, "sk-"+uuid.NewString()).Scan(&keyID))
	t.Cleanup(func() {
		// Summaries reference both users and messages without delete cascades.
		// Delete this fixture's derived records before their parent records;
		// relying on the users cascade leaves the entire DELETE rolled back.
		for _, table := range []string{"office_agent_context_summaries", "office_agent_conversations", "users"} {
			column := "user_id"
			if table == "users" {
				column = "id"
			}
			_, err := integrationDB.ExecContext(context.Background(), `DELETE FROM `+table+` WHERE `+column+`=$1`, userID)
			require.NoError(t, err, "clean office fixture %s for user %d", table, userID)
		}
		_, err := integrationDB.ExecContext(context.Background(), `DELETE FROM groups WHERE id=$1`, groupID)
		require.NoError(t, err, "clean office fixture group %d", groupID)
	})
	repo := NewOfficeAgentRepository(integrationDB)
	conversationID := uuid.NewString()
	_, err := repo.CreateConversation(ctx, userID, conversationID, "办公对话")
	require.NoError(t, err)
	return repo, service.OfficeRunAdmission{UserID: userID, ConversationID: conversationID, RunID: uuid.NewString(), IdempotencyKey: uuid.NewString(), RequestHash: strings.Repeat("a", 64), APIKeyID: keyID, GroupID: groupID, Model: "public-model", UserContent: json.RawMessage(`{"text":"生成一份中文文档"}`), Limits: service.OfficeRunLimits{MaxModelCalls: 2, MaxToolCalls: 2, MaxOutputTokens: 1024, MaxRunSeconds: 60}}
}

func officeAdmitAndClaim(t *testing.T) (service.OfficeAgentRepository, service.OfficeRunAdmission, *service.OfficeRunLease) {
	t.Helper()
	repo, in := officeTestAdmission(t)
	_, created, err := repo.AdmitRun(context.Background(), in)
	require.NoError(t, err)
	require.True(t, created)
	lease, err := repo.ClaimRun(context.Background(), "test-worker", time.Minute)
	require.NoError(t, err)
	require.NotNil(t, lease)
	require.Equal(t, in.RunID, lease.Run.ID)
	return repo, in, lease
}

func officePrepared(t *testing.T, repo service.OfficeAgentRepository, lease service.OfficeRunLease, id string) *service.OfficeOperation {
	t.Helper()
	op, created, err := repo.PrepareOperation(context.Background(), lease, service.OfficeOperationPrepare{ID: id, Kind: service.OfficeOperationModel, InputHash: strings.Repeat("b", 64), Input: json.RawMessage(`{"model":"public-model","prompt":"hello"}`), RequestID: uuid.NewString()})
	require.NoError(t, err)
	require.True(t, created)
	return op
}

func TestOfficeAgentAdmissionAtomicIdempotentAndUserScoped(t *testing.T) {
	ctx := context.Background()
	repo, in := officeTestAdmission(t)
	var created atomic.Int32
	var wg sync.WaitGroup
	failures := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run, isNew, err := repo.AdmitRun(ctx, in)
			if err != nil {
				failures <- err
				return
			}
			if run.ID != in.RunID {
				failures <- fmt.Errorf("different run %s", run.ID)
			}
			if isNew {
				created.Add(1)
			}
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	require.EqualValues(t, 1, created.Load())
	messages, err := repo.ListMessages(ctx, in.UserID, in.ConversationID, 0, 20)
	require.NoError(t, err)
	require.Len(t, messages, 1)
	var outbox int
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM office_agent_run_outbox WHERE run_id=$1`, in.RunID).Scan(&outbox))
	require.Equal(t, 1, outbox)
	changed := in
	changed.RequestHash = strings.Repeat("c", 64)
	_, _, err = repo.AdmitRun(ctx, changed)
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	_, err = repo.GetRun(ctx, in.UserID+999, in.RunID)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	_, err = repo.ListMessages(ctx, in.UserID+999, in.ConversationID, 0, 20)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	_, err = repo.ListEvents(ctx, in.UserID+999, in.RunID, 0, 20)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	second := in
	second.RunID = uuid.NewString()
	second.IdempotencyKey = uuid.NewString()
	_, _, err = repo.AdmitRun(ctx, second)
	require.ErrorIs(t, err, service.ErrOfficeActiveRun)
	messages, err = repo.ListMessages(ctx, in.UserID, in.ConversationID, 0, 20)
	require.NoError(t, err)
	require.Len(t, messages, 1, "failed admission must roll back message/sequence/outbox")
	second.ConversationID = uuid.NewString()
	_, err = repo.CreateConversation(ctx, in.UserID, second.ConversationID, "第二个会话")
	require.NoError(t, err)
	_, _, err = repo.AdmitRun(ctx, second)
	require.ErrorIs(t, err, service.ErrOfficeActiveRun, "the pilot cap is per user, not just per conversation")
}

func TestOfficeAgentRunDeadlineCannotBeExtendedByHeartbeatOrReclaim(t *testing.T) {
	ctx := context.Background()
	repo, in, lease := officeAdmitAndClaim(t)
	_, err := integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET started_at=clock_timestamp()-INTERVAL '2 minutes' WHERE id=$1`, in.RunID)
	require.NoError(t, err)
	require.ErrorIs(t, repo.CheckLease(ctx, *lease), service.ErrOfficeLeaseLost)
	_, err = repo.RenewLease(ctx, *lease, time.Minute)
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
	_, _, err = repo.PrepareOperation(ctx, *lease, service.OfficeOperationPrepare{ID: "too-late", Kind: service.OfficeOperationModel, InputHash: strings.Repeat("b", 64), Input: json.RawMessage(`{}`), RequestID: uuid.NewString()})
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET lease_until=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, in.RunID)
	require.NoError(t, err)
	next, err := repo.ClaimRun(ctx, "new-worker", time.Minute)
	require.NoError(t, err)
	require.Nil(t, next)
	run, err := repo.GetRun(ctx, in.UserID, in.RunID)
	require.NoError(t, err)
	require.Equal(t, service.OfficeRunFailed, run.Status)
	require.Equal(t, "RUN_TIME_LIMIT", run.ErrorCode)
	require.NotNil(t, run.FinishedAt)
}

func TestOfficeAgentConcurrentDifferentAdmissionHasOneWinner(t *testing.T) {
	ctx := context.Background()
	repo, in := officeTestAdmission(t)
	inputs := []service.OfficeRunAdmission{in, in}
	inputs[1].RunID = uuid.NewString()
	inputs[1].IdempotencyKey = uuid.NewString()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, input := range inputs {
		wg.Add(1)
		go func(input service.OfficeRunAdmission) {
			defer wg.Done()
			_, _, err := repo.AdmitRun(ctx, input)
			results <- err
		}(input)
	}
	wg.Wait()
	close(results)
	success, blocked := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else {
			require.ErrorIs(t, err, service.ErrOfficeActiveRun)
			blocked++
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, blocked)
}

func TestOfficeAgentOperationInboxPreventsRedispatchAndChargesOncePerIdentity(t *testing.T) {
	ctx := context.Background()
	repo, in, lease := officeAdmitAndClaim(t)
	op := officePrepared(t, repo, *lease, "model:one")
	replayed, created, err := repo.PrepareOperation(ctx, *lease, service.OfficeOperationPrepare{ID: op.ID, Kind: op.Kind, InputHash: op.InputHash, Input: op.Input, RequestID: op.RequestID})
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, op.RequestID, replayed.RequestID)
	_, _, err = repo.PrepareOperation(ctx, *lease, service.OfficeOperationPrepare{ID: op.ID, Kind: op.Kind, InputHash: op.InputHash, Input: json.RawMessage(`{"different":true}`), RequestID: op.RequestID})
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	_, err = repo.DispatchOperation(ctx, *lease, op.ID)
	require.NoError(t, err)
	_, err = repo.DispatchOperation(ctx, *lease, op.ID)
	require.ErrorIs(t, err, service.ErrOfficeOperationDispatched)
	_, err = repo.FinishRun(ctx, *lease, service.OfficeRunCompleted, json.RawMessage(`{"text":"done"}`), "", "")
	require.ErrorIs(t, err, service.ErrOfficeResultUnknown)
	result := service.OfficeOperationResult{HTTPStatus: 200, Output: json.RawMessage(`{"text":"model output"}`)}
	stored, err := repo.RecordOperationResult(ctx, *lease, op.ID, result)
	require.NoError(t, err)
	require.Equal(t, service.OfficeOperationCompleted, stored.State)
	_, err = repo.RecordOperationResult(ctx, *lease, op.ID, result)
	require.NoError(t, err)
	result.Output = json.RawMessage(`{"text":"different response"}`)
	_, err = repo.RecordOperationResult(ctx, *lease, op.ID, result)
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	finished, err := repo.FinishRun(ctx, *lease, service.OfficeRunCompleted, json.RawMessage(`{"text":"done"}`), "", "")
	require.NoError(t, err)
	require.Equal(t, service.OfficeRunCompleted, finished.Status)
	require.Equal(t, 1, finished.ModelCalls)
	messages, err := repo.ListMessages(ctx, in.UserID, in.ConversationID, 0, 20)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	require.ErrorIs(t, repo.CheckLease(ctx, *lease), service.ErrOfficeLeaseLost)
}

func TestOfficeAgentModelDigestOnlyInboxReplaysLegacyRows(t *testing.T) {
	ctx := context.Background()
	repo, _, lease := officeAdmitAndClaim(t)
	legacy := officePrepared(t, repo, *lease, "model:legacy")
	legacyReplay, created, err := repo.PrepareOperation(ctx, *lease, service.OfficeOperationPrepare{
		ID: legacy.ID, Kind: legacy.Kind, InputHash: legacy.InputHash, RequestID: legacy.RequestID,
	})
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, legacy.Input, legacyReplay.Input)

	large := service.OfficeOperationPrepare{
		ID: "model:large", Kind: service.OfficeOperationModel, InputHash: strings.Repeat("d", 64), RequestID: uuid.NewString(),
	}
	prepared, created, err := repo.PrepareOperation(ctx, *lease, large)
	require.NoError(t, err)
	require.True(t, created)
	require.JSONEq(t, "{}", string(prepared.Input))
	_, created, err = repo.PrepareOperation(ctx, *lease, large)
	require.NoError(t, err)
	require.False(t, created)
	large.InputHash = strings.Repeat("e", 64)
	_, _, err = repo.PrepareOperation(ctx, *lease, large)
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	large.Kind = service.OfficeOperationTool
	_, _, err = repo.PrepareOperation(ctx, *lease, large)
	require.ErrorIs(t, err, service.ErrOfficeInvalid)
}

func TestOfficeAgentPreparedBudgetIsAtomic(t *testing.T) {
	ctx := context.Background()
	repo, in := officeTestAdmission(t)
	in.Limits.MaxModelCalls = 1
	_, _, err := repo.AdmitRun(ctx, in)
	require.NoError(t, err)
	lease, err := repo.ClaimRun(ctx, "budget-worker", time.Minute)
	require.NoError(t, err)
	require.NotNil(t, lease)
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, err := repo.PrepareOperation(ctx, *lease, service.OfficeOperationPrepare{ID: fmt.Sprintf("op:%d", i), Kind: service.OfficeOperationModel, InputHash: strings.Repeat("b", 64), Input: json.RawMessage(`{}`), RequestID: uuid.NewString()})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else {
			require.ErrorIs(t, err, service.ErrOfficeBudgetExceeded)
		}
	}
	require.Equal(t, 1, winners)
	run, err := repo.GetRun(ctx, in.UserID, in.RunID)
	require.NoError(t, err)
	require.Equal(t, 1, run.ModelCalls)
}

func TestOfficeAgentFencingRecoveryAndCompletedOperationGate(t *testing.T) {
	ctx := context.Background()
	repo, in, old := officeAdmitAndClaim(t)
	op := officePrepared(t, repo, *old, "prepared")
	_, err := integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET lease_until=NOW()-INTERVAL '1 second' WHERE id=$1`, in.RunID)
	require.NoError(t, err)
	next, err := repo.ClaimRun(ctx, "new-worker", time.Minute)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Greater(t, next.Epoch, old.Epoch)
	_, err = repo.DispatchOperation(ctx, *old, op.ID)
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
	_, err = repo.AppendEvent(ctx, *old, "late", "progress", json.RawMessage(`{}`))
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
	_, err = repo.DispatchOperation(ctx, *next, op.ID)
	require.NoError(t, err)
	_, err = repo.RecordOperationResult(ctx, *next, op.ID, service.OfficeOperationResult{HTTPStatus: 200, Output: json.RawMessage(`{}`)})
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET lease_until=NOW()-INTERVAL '1 second' WHERE id=$1`, in.RunID)
	require.NoError(t, err)
	again, err := repo.ClaimRun(ctx, "third-worker", time.Minute)
	require.NoError(t, err)
	require.Nil(t, again)
	run, err := repo.GetRun(ctx, in.UserID, in.RunID)
	require.NoError(t, err)
	require.Equal(t, service.OfficeRunNeedsConfirmation, run.Status, "until checkpoint recovery is validated, even completed operations prevent automatic graph replay")
	_, err = repo.RenewLease(ctx, *next, time.Minute)
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
}

func TestOfficeAgentCancelledOrUnknownRunAcceptsLateInboxOnly(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		t.Run(fmt.Sprintf("cancel=%t", cancel), func(t *testing.T) {
			ctx := context.Background()
			repo, in, lease := officeAdmitAndClaim(t)
			op := officePrepared(t, repo, *lease, strings.Repeat("a", 128))
			_, err := repo.DispatchOperation(ctx, *lease, op.ID)
			require.NoError(t, err)
			want := service.OfficeRunNeedsConfirmation
			if cancel {
				want = service.OfficeRunCancelled
				_, err = repo.CancelRun(ctx, in.UserID, in.RunID)
			} else {
				err = repo.MarkOperationUnknown(ctx, *lease, op.ID, "provider acknowledgement was lost")
			}
			require.NoError(t, err)
			_, err = repo.RecordOperationResult(ctx, *lease, op.ID, service.OfficeOperationResult{HTTPStatus: 200, Output: json.RawMessage(`{"late":true}`)})
			require.NoError(t, err)
			run, err := repo.GetRun(ctx, in.UserID, in.RunID)
			require.NoError(t, err)
			require.Equal(t, want, run.Status)
			_, err = repo.FinishRun(ctx, *lease, service.OfficeRunCompleted, nil, "", "")
			require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
			forged := *lease
			forged.Token = uuid.NewString()
			_, err = repo.RecordOperationResult(ctx, forged, op.ID, service.OfficeOperationResult{Output: json.RawMessage(`{}`)})
			require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
		})
	}
}

func TestOfficeAgentEventDedupSequenceAndReservedSystemIDs(t *testing.T) {
	ctx := context.Background()
	repo, in, lease := officeAdmitAndClaim(t)
	var wg sync.WaitGroup
	events := make(chan *service.OfficeRunEvent, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			event, err := repo.AppendEvent(ctx, *lease, "token:one", "message.delta", json.RawMessage(`{"text":"好"}`))
			events <- event
			errs <- err
		}()
	}
	wg.Wait()
	close(events)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var seq int64
	for event := range events {
		if seq == 0 {
			seq = event.Sequence
		}
		require.Equal(t, seq, event.Sequence)
	}
	_, err := repo.AppendEvent(ctx, *lease, "token:one", "message.delta", json.RawMessage(`{"text":"不同"}`))
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	_, err = repo.AppendEvent(ctx, *lease, "system:finished", "run.completed", json.RawMessage(`{}`))
	require.ErrorIs(t, err, service.ErrOfficeInvalid)
	page, err := repo.ListEvents(ctx, in.UserID, in.RunID, 0, 20)
	require.NoError(t, err)
	require.Len(t, page, 3)
	for i, event := range page {
		require.EqualValues(t, i+1, event.Sequence)
	}
	next, err := repo.ListEvents(ctx, in.UserID, in.RunID, page[1].Sequence, 20)
	require.NoError(t, err)
	require.Len(t, next, 1)
	_, err = repo.CancelRun(ctx, in.UserID, in.RunID)
	require.NoError(t, err)
	_, err = repo.AppendEvent(ctx, *lease, "after-cancel", "message.delta", json.RawMessage(`{}`))
	require.ErrorIs(t, err, service.ErrOfficeLeaseLost)
}

func TestOfficeEventSnapshotReadsRunAndEventsByOwner(t *testing.T) {
	ctx := context.Background()
	base, input := officeTestAdmission(t)
	repo := base.(*officeAgentRepository)
	_, _, err := repo.AdmitRun(ctx, input)
	require.NoError(t, err)
	_, _, err = repo.EventSnapshot(ctx, input.UserID+10_000_000, input.RunID, 0, 100)
	require.ErrorIs(t, err, service.ErrOfficeNotFound)
	status, queued, err := repo.EventSnapshot(ctx, input.UserID, input.RunID, 0, 1)
	require.NoError(t, err)
	require.Equal(t, service.OfficeRunQueued, status)
	require.Len(t, queued, 1)
	require.Equal(t, "system:queued", queued[0].ID)
	require.Equal(t, "run.queued", queued[0].Type)
	require.Equal(t, input.RunID, queued[0].RunID)

	_, err = repo.CancelRun(ctx, input.UserID, input.RunID)
	require.NoError(t, err)
	status, events, err := repo.EventSnapshot(ctx, input.UserID, input.RunID, queued[0].Sequence, 100)
	require.NoError(t, err)
	require.Equal(t, service.OfficeRunCancelled, status)
	require.NotEmpty(t, events)
	require.Greater(t, events[0].Sequence, queued[0].Sequence)
}

func TestOfficeAgentConcurrentClaimAndEventBudgetKeepCancellationAvailable(t *testing.T) {
	ctx := context.Background()
	repo, in := officeTestAdmission(t)
	_, _, err := repo.AdmitRun(ctx, in)
	require.NoError(t, err)
	var wg sync.WaitGroup
	claimed := make(chan *service.OfficeRunLease, 4)
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			lease, err := repo.ClaimRun(ctx, fmt.Sprintf("claim-%d", i), time.Minute)
			claimed <- lease
			errs <- err
		}(i)
	}
	wg.Wait()
	close(claimed)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	var lease *service.OfficeRunLease
	winners := 0
	for next := range claimed {
		if next != nil {
			winners++
			lease = next
		}
	}
	require.Equal(t, 1, winners)
	_, err = integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET event_bytes=16711680,next_event_seq=9900 WHERE id=$1`, in.RunID)
	require.NoError(t, err)
	_, err = repo.AppendEvent(ctx, *lease, "extra", "progress", json.RawMessage(`{}`))
	require.ErrorIs(t, err, service.ErrOfficeBudgetExceeded)
	run, err := repo.CancelRun(ctx, in.UserID, in.RunID)
	require.NoError(t, err)
	require.Equal(t, service.OfficeRunCancelled, run.Status, "exhausting progress-event storage must never prevent cancellation")
}

func TestOfficeAgentCannotPublishSuccessWithPreparedOperation(t *testing.T) {
	ctx := context.Background()
	repo, _, lease := officeAdmitAndClaim(t)
	officePrepared(t, repo, *lease, "not-dispatched")
	_, err := repo.FinishRun(ctx, *lease, service.OfficeRunCompleted, json.RawMessage(`"done"`), "", "")
	require.ErrorIs(t, err, service.ErrOfficeConflict)
	run, err := repo.FinishRun(ctx, *lease, service.OfficeRunFailed, nil, "CAPACITY_UNAVAILABLE", "No operation was dispatched")
	require.NoError(t, err)
	require.Equal(t, service.OfficeRunFailed, run.Status)
}

func TestOfficeAgentLeaseExpiresWhileWaitingForRunLock(t *testing.T) {
	ctx := context.Background()
	repo, in, lease := officeAdmitAndClaim(t)
	_, err := integrationDB.ExecContext(ctx, `UPDATE office_agent_runs SET lease_until=clock_timestamp()+INTERVAL '250 milliseconds' WHERE id=$1`, in.RunID)
	require.NoError(t, err)
	locker, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer locker.Rollback()
	var id string
	require.NoError(t, locker.QueryRowContext(ctx, `SELECT id::text FROM office_agent_runs WHERE id=$1 FOR UPDATE`, in.RunID).Scan(&id))
	checked := make(chan error, 1)
	go func() { checked <- repo.CheckLease(ctx, *lease) }()
	// The waiting check starts before expiry, but it may progress only after
	// the lock is released. A transaction-start NOW() check would pass here.
	time.Sleep(350 * time.Millisecond)
	require.NoError(t, locker.Commit())
	require.ErrorIs(t, <-checked, service.ErrOfficeLeaseLost)
}
