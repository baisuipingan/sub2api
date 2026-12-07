//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestHaHaSearchWorkbenchReservationRespectsCurrentGrant(t *testing.T) {
	ctx := context.Background()
	agent, run := officeTestAdmission(t)
	_, _, err := agent.AdmitRun(ctx, run)
	require.NoError(t, err)
	preserveWorkbenchSetting(t)
	settings := NewSettingRepository(testEntClient(t))
	cfg, err := json.Marshal(service.WorkbenchConfig{ChatEnabled: true, SearchEnabled: true, AgentGroupID: run.GroupID})
	require.NoError(t, err)
	require.NoError(t, settings.Set(ctx, service.SettingKeyWorkbenchConfig, string(cfg)))
	_, err = integrationDB.ExecContext(ctx, `UPDATE groups SET platform='openai', is_exclusive=TRUE WHERE id=$1`, run.GroupID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE users SET balance=1 WHERE id=$1`, run.UserID)
	require.NoError(t, err)

	search := NewHaHaSearchRepository(integrationDB)
	input := service.HaHaSearchInput{UserID: run.UserID, APIKeyID: run.APIKeyID, OperationID: uuid.NewString(),
		Query: "test", Limit: 5, Provider: "brave", WorkbenchGroupID: run.GroupID,
		WorkbenchRunID: run.RunID, WorkbenchOperationID: "browser:tool:0:0"}
	expires := time.Now().Add(time.Minute)
	_, reserved, err := search.Reserve(ctx, input, 0.12, expires)
	require.ErrorIs(t, err, service.ErrGroupNotAllowed)
	require.False(t, reserved)
	assertHaHaSearchBalance(t, run.UserID, 1, 0)
	_, err = search.Get(ctx, run.UserID, input.OperationID)
	require.ErrorIs(t, err, service.ErrHaHaSearchNotFound)

	require.NoError(t, testEntClient(t).UserAllowedGroup.Create().SetUserID(run.UserID).SetGroupID(run.GroupID).Exec(ctx))
	_, reserved, err = search.Reserve(ctx, input, 0.12, expires)
	require.NoError(t, err)
	require.True(t, reserved)
	assertHaHaSearchBalance(t, run.UserID, 0.88, 0.12)

	require.NoError(t, NewUserRepository(testEntClient(t), integrationDB).RemoveGroupFromUserAllowedGroups(ctx, run.UserID, run.GroupID))
	_, reserved, err = search.Reserve(ctx, input, 0.12, expires)
	require.NoError(t, err)
	require.False(t, reserved, "an existing operation can be read without authorizing a new provider call")
	original := input.OperationID
	input.OperationID, input.WorkbenchOperationID = uuid.NewString(), "browser:tool:0:1"
	_, reserved, err = search.Reserve(ctx, input, 0.12, expires)
	require.ErrorIs(t, err, service.ErrGroupNotAllowed)
	require.False(t, reserved)
	assertHaHaSearchBalance(t, run.UserID, 0.88, 0.12)
	_, err = search.Finish(ctx, run.UserID, original, nil, "SEARCH_CANCELLED")
	require.NoError(t, err)
	assertHaHaSearchBalance(t, run.UserID, 1, 0)
}

func TestHaHaSearchBrowserReservationRequiresManagedKeyAndNativeMode(t *testing.T) {
	ctx := t.Context()
	user, managedKey, group := testManagedBrowserModelOwner(t)
	ordinaryKey := mustCreateApiKey(t, testEntClient(t), &service.APIKey{
		UserID: user.ID, GroupID: &group.ID, Key: "sk-" + uuid.NewString(), Name: "ordinary",
	})
	preserveWorkbenchSetting(t)
	settings := NewSettingRepository(testEntClient(t))
	cfg := service.WorkbenchConfig{ChatEnabled: true, SearchEnabled: true, AgentGroupID: group.ID}
	setConfig := func() {
		raw, err := json.Marshal(cfg)
		require.NoError(t, err)
		require.NoError(t, settings.Set(ctx, service.SettingKeyWorkbenchConfig, string(raw)))
	}
	setConfig()

	search := NewHaHaSearchRepository(integrationDB)
	input := service.HaHaSearchInput{UserID: user.ID, APIKeyID: managedKey.ID, OperationID: uuid.NewString(),
		Query: "test", Limit: 5, Provider: "brave", WorkbenchGroupID: group.ID}
	expires := time.Now().Add(time.Minute)
	_, _, err := search.Reserve(ctx, input, 0.12, expires)
	require.ErrorIs(t, err, service.ErrHaHaSearchUnavailable)

	cfg.BrowserNativeEnabled = true
	setConfig()
	input.APIKeyID = ordinaryKey.ID
	_, _, err = search.Reserve(ctx, input, 0.12, expires)
	require.ErrorIs(t, err, service.ErrHaHaSearchKey)
	input.APIKeyID, input.WorkbenchGroupID = managedKey.ID, 0
	_, _, err = search.Reserve(ctx, input, 0.12, expires)
	require.ErrorIs(t, err, service.ErrHaHaSearchKey)
	assertHaHaSearchBalance(t, user.ID, 1, 0)

	input.WorkbenchGroupID = group.ID
	receipt, created, err := search.Reserve(ctx, input, 0.12, expires)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, managedKey.ID, receipt.APIKeyID)
	assertHaHaSearchBalance(t, user.ID, 0.88, 0.12)
	_, err = search.Finish(ctx, user.ID, input.OperationID, nil, "SEARCH_CANCELLED")
	require.NoError(t, err)
	assertHaHaSearchBalance(t, user.ID, 1, 0)
}

func TestHaHaSearchReservationCaptureAndReplay(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com", Balance: 1})
	cleanupHaHaSearchUsage(t, user.ID)
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Key: "sk-" + uuid.NewString(), Name: "Workbench"})
	repo := NewHaHaSearchRepository(integrationDB)
	input := service.HaHaSearchInput{UserID: user.ID, APIKeyID: key.ID, OperationID: uuid.NewString(), Query: "test", Limit: 5, Provider: "brave"}
	const workers = 10
	type reserveResult struct {
		op       *service.HaHaSearchOperation
		reserved bool
		err      error
	}
	var wg sync.WaitGroup
	responses := make(chan reserveResult, workers)
	for i := 0; i < workers; i++ {
		wg.Go(func() {
			op, reserved, err := repo.Reserve(ctx, input, 0.12, time.Now().Add(time.Minute))
			responses <- reserveResult{op, reserved, err}
		})
	}
	wg.Wait()
	close(responses)
	claims := 0
	for response := range responses {
		require.NoError(t, response.err)
		require.Equal(t, input.OperationID, response.op.OperationID)
		if response.reserved {
			claims++
		}
	}
	require.Equal(t, 1, claims)
	assertHaHaSearchBalance(t, user.ID, 0.88, 0.12)
	_, err := repo.Get(ctx, user.ID+10_000_000, input.OperationID)
	require.ErrorIs(t, err, service.ErrHaHaSearchNotFound)

	results := []websearch.SearchResult{{URL: "https://example.com", Title: "Example"}}
	for i := 0; i < 2; i++ {
		op, err := repo.Finish(ctx, user.ID, input.OperationID, results, "")
		require.NoError(t, err)
		require.Equal(t, service.HaHaSearchSucceeded, op.Status)
		require.Equal(t, results, op.Results)
	}
	assertHaHaSearchBalance(t, user.ID, 0.88, 0)
	usage, _, err := NewUsageLogRepository(client, integrationDB).ListByUser(ctx, user.ID, pagination.PaginationParams{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, usage, 1)
	require.Zero(t, usage[0].AccountID)
	require.NotNil(t, usage[0].SearchProvider)
	require.Equal(t, "brave", *usage[0].SearchProvider)
	require.Equal(t, "workbench-web-search", usage[0].Model)
	require.InDelta(t, .12, usage[0].ActualCost, 1e-9)
}

func TestHaHaSearchPayloadRetentionKeepsReceiptAndPreventsNewReservation(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com", Balance: 1})
	cleanupHaHaSearchUsage(t, user.ID)
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Key: "sk-" + uuid.NewString(), Name: "Search"})
	repo := NewHaHaSearchRepository(integrationDB)
	input := service.HaHaSearchInput{UserID: user.ID, APIKeyID: key.ID, OperationID: uuid.NewString(), Query: "search text", Limit: 5, Provider: "brave"}
	_, reserved, err := repo.Reserve(ctx, input, 0.005, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.True(t, reserved)
	_, err = repo.Finish(ctx, user.ID, input.OperationID, []websearch.SearchResult{{URL: "https://example.com", Title: "Example"}}, "")
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE hahacode_search_operations
		SET expires_at=NOW()-INTERVAL '32 days' WHERE user_id=$1 AND operation_id=$2`, user.ID, input.OperationID)
	require.NoError(t, err)
	require.NoError(t, repo.PurgePayloads(ctx, time.Now().Add(-30*24*time.Hour), 500))
	purged, err := repo.Get(ctx, user.ID, input.OperationID)
	require.NoError(t, err)
	require.True(t, purged.PayloadPurged)
	require.Equal(t, service.HaHaSearchSucceeded, purged.Status)
	require.Empty(t, purged.Query)
	require.Empty(t, purged.Results)
	_, reserved, err = repo.Reserve(ctx, input, 0.005, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.False(t, reserved)
	assertHaHaSearchBalance(t, user.ID, 0.995, 0)
}

func TestHaHaSearchFailureAndExpiryRelease(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com", Balance: 1})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, Key: "sk-" + uuid.NewString(), Name: "Workbench"})
	repo := NewHaHaSearchRepository(integrationDB)
	input := service.HaHaSearchInput{UserID: user.ID, APIKeyID: key.ID, OperationID: uuid.NewString(), Query: "test", Limit: 5, Provider: "deepseek"}
	_, reserved, err := repo.Reserve(ctx, input, 1.01, time.Now().Add(time.Minute))
	require.ErrorIs(t, err, service.ErrHaHaSearchInsufficient)
	require.False(t, reserved)
	_, err = repo.Get(ctx, user.ID, input.OperationID)
	require.ErrorIs(t, err, service.ErrHaHaSearchNotFound)

	_, reserved, err = repo.Reserve(ctx, input, 0.05, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.True(t, reserved)
	op, err := repo.Finish(ctx, user.ID, input.OperationID, nil, "SEARCH_NO_RESULTS")
	require.NoError(t, err)
	require.Equal(t, service.HaHaSearchFailed, op.Status)
	assertHaHaSearchBalance(t, user.ID, 1, 0)

	input.OperationID = uuid.NewString()
	_, reserved, err = repo.Reserve(ctx, input, 0.05, time.Now().Add(-time.Second))
	require.NoError(t, err)
	require.True(t, reserved)
	users, err := repo.Expire(ctx, 100)
	require.NoError(t, err)
	require.Contains(t, users, user.ID)
	op, err = repo.Finish(ctx, user.ID, input.OperationID, []websearch.SearchResult{{URL: "https://example.org"}}, "")
	require.NoError(t, err)
	require.Equal(t, service.HaHaSearchExpired, op.Status)
	require.Empty(t, op.Results)
	assertHaHaSearchBalance(t, user.ID, 1, 0)
	logs, _, err := NewUsageLogRepository(client, integrationDB).ListByUser(ctx, user.ID, pagination.PaginationParams{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Empty(t, logs)
}

func TestHaHaSearchRespectsKeyLimitsAndSettlesAtomically(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com", Balance: 1})
	cleanupHaHaSearchUsage(t, user.ID)
	key := mustCreateApiKey(t, client, &service.APIKey{
		UserID: user.ID, Key: "sk-" + uuid.NewString(), Name: "Workbench", Quota: 0.1, RateLimit5h: 0.12,
	})
	repo := NewHaHaSearchRepository(integrationDB)
	input := service.HaHaSearchInput{UserID: user.ID, APIKeyID: key.ID, OperationID: uuid.NewString(), Query: "test", Limit: 5, Provider: "exa"}
	_, reserved, err := repo.Reserve(ctx, input, 0.06, time.Now().Add(time.Minute))
	require.NoError(t, err)
	require.True(t, reserved)
	other := input
	other.OperationID = uuid.NewString()
	_, reserved, err = repo.Reserve(ctx, other, 0.05, time.Now().Add(time.Minute))
	require.ErrorIs(t, err, service.ErrHaHaSearchKeyLimit)
	require.False(t, reserved)
	assertHaHaSearchBalance(t, user.ID, .94, .06)

	// A deliberately conflicting usage row forces log insertion to fail. The
	// transaction must roll back both the capture and API key counters.
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO usage_logs (user_id, api_key_id, request_id, model, search_provider)
		VALUES ($1, $2, $3, 'duplicate', 'exa')`, user.ID, key.ID, "hahacode-search:"+input.OperationID)
	require.NoError(t, err)
	results := []websearch.SearchResult{{URL: "https://example.com", Title: "Example"}}
	_, err = repo.Finish(ctx, user.ID, input.OperationID, results, "")
	require.Error(t, err)
	assertHaHaSearchBalance(t, user.ID, .94, .06)
	op, err := repo.Get(ctx, user.ID, input.OperationID)
	require.NoError(t, err)
	require.Equal(t, service.HaHaSearchRunning, op.Status)
	var quotaUsed, usage5h float64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT quota_used, usage_5h FROM api_keys WHERE id=$1`, key.ID).Scan(&quotaUsed, &usage5h))
	require.Zero(t, quotaUsed)
	require.Zero(t, usage5h)

	_, err = integrationDB.ExecContext(ctx, `DELETE FROM usage_logs WHERE api_key_id=$1 AND model='duplicate'`, key.ID)
	require.NoError(t, err)
	op, err = repo.Finish(ctx, user.ID, input.OperationID, results, "")
	require.NoError(t, err)
	require.Equal(t, service.HaHaSearchSucceeded, op.Status)
	assertHaHaSearchBalance(t, user.ID, .94, 0)
	require.NoError(t, integrationDB.QueryRowContext(ctx, `SELECT quota_used, usage_5h FROM api_keys WHERE id=$1`, key.ID).Scan(&quotaUsed, &usage5h))
	require.InDelta(t, .06, quotaUsed, 1e-9)
	require.InDelta(t, .06, usage5h, 1e-9)
}

func cleanupHaHaSearchUsage(t *testing.T, userID int64) {
	t.Helper()
	// Search settlement commits its own transaction. Remove its usage rows before
	// the dashboard suite reads totals across every user in the shared test DB.
	t.Cleanup(func() {
		_, err := integrationDB.ExecContext(context.Background(), "DELETE FROM usage_logs WHERE user_id=$1", userID)
		require.NoError(t, err)
	})
}

func assertHaHaSearchBalance(t *testing.T, userID int64, balance, frozen float64) {
	t.Helper()
	var actualBalance, actualFrozen float64
	require.NoError(t, integrationDB.QueryRowContext(context.Background(), "SELECT balance, frozen_balance FROM users WHERE id=$1", userID).Scan(&actualBalance, &actualFrozen))
	require.InDelta(t, balance, actualBalance, 1e-9)
	require.InDelta(t, frozen, actualFrozen, 1e-9)
}
