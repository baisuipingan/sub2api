//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testBrowserModelOwner(t *testing.T) (*service.User, *service.APIKey, *service.Group) {
	t.Helper()
	client := testEntClient(t)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com", Balance: 1})
	group := mustCreateGroup(t, client, &service.Group{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, GroupID: &group.ID, Key: "sk-" + uuid.NewString(), Name: "Agent专用"})
	return user, key, group
}

func testManagedBrowserModelOwner(t *testing.T) (*service.User, *service.APIKey, *service.Group) {
	t.Helper()
	user, key, group := testBrowserModelOwner(t)
	_, err := testEntClient(t).APIKey.UpdateOneID(key.ID).SetPurpose(service.APIKeyPurposeWorkbench).Save(t.Context())
	require.NoError(t, err)
	key.Purpose = service.APIKeyPurposeWorkbench
	return user, key, group
}

func TestBrowserModelOperationConcurrentAdmissionReplayAndForget(t *testing.T) {
	ctx := context.Background()
	user, key, group := testManagedBrowserModelOwner(t)
	repo := NewBrowserModelOperationRepository(integrationDB)
	ops := service.ProvideBrowserModelOperations(repo)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, ops.Stop(stopCtx))
	})

	var calls atomic.Int64
	gate := make(chan struct{})
	dispatch := func(ctx context.Context, writer http.ResponseWriter) {
		calls.Add(1)
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
		select {
		case <-ctx.Done():
		case <-gate:
			_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n")
		}
	}
	id := uuid.NewString()
	body := []byte(`{"model":"Sol","input":"hello","store":false,"stream":true}`)
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < cap(errs); i++ {
		wg.Go(func() {
			_, err := ops.Start(ctx, user.ID, key.ID, group.ID, id, body, dispatch)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		receipt, events, _, err := ops.Events(ctx, user.ID, id, 0)
		require.NoError(collect, err)
		require.Equal(collect, service.BrowserModelRunning, receipt.Status)
		require.Contains(collect, events, "id: 1\n")
	}, 3*time.Second, 20*time.Millisecond)
	require.EqualValues(t, 1, calls.Load())
	_, err := ops.Get(ctx, user.ID+10000000, id)
	require.ErrorIs(t, err, service.ErrBrowserModelNotFound)
	_, err = ops.Start(ctx, user.ID, key.ID, group.ID, id, []byte(`{"model":"Astra"}`), dispatch)
	require.ErrorIs(t, err, service.ErrBrowserModelConflict)
	_, err = ops.Start(ctx, user.ID, key.ID+1, group.ID, id, body, dispatch)
	require.ErrorIs(t, err, service.ErrBrowserModelConflict)
	close(gate)
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		receipt, err := repo.Get(ctx, user.ID, id, true)
		require.NoError(collect, err)
		require.Equal(collect, service.BrowserModelSucceeded, receipt.Status)
		require.Contains(collect, receipt.Events, "id: 2\n")
	}, 3*time.Second, 20*time.Millisecond)
	second := service.ProvideBrowserModelOperations(repo)
	defer func() { require.NoError(t, second.Stop(ctx)) }()
	receipt, events, _, err := second.Events(ctx, user.ID, id, 1)
	require.NoError(t, err)
	require.Equal(t, service.BrowserModelSucceeded, receipt.Status)
	require.Contains(t, events, "response.completed")
	require.NotContains(t, events, "response.output_text.delta")
	_, err = ops.Cancel(ctx, user.ID, id, true)
	require.NoError(t, err)
	receipt, events, _, err = second.Events(ctx, user.ID, id, 0)
	require.NoError(t, err)
	require.True(t, receipt.ReplayExpired)
	require.Empty(t, events)
	_, err = operationsStartWithKey(ctx, second, user, key, group, id, dispatch)
	require.NoError(t, err)
	require.EqualValues(t, 1, calls.Load())
}

func TestBrowserModelOperationCancelBeforeAdmissionAndManagedKeyFence(t *testing.T) {
	ctx := context.Background()
	user, key, group := testBrowserModelOwner(t)
	repo := NewBrowserModelOperationRepository(integrationDB)
	ops := service.ProvideBrowserModelOperations(repo)
	defer func() { require.NoError(t, ops.Stop(ctx)) }()
	var calls atomic.Int64
	dispatch := func(context.Context, http.ResponseWriter) { calls.Add(1) }
	id := uuid.NewString()
	receipt, err := ops.Cancel(ctx, user.ID, id, false)
	require.NoError(t, err)
	require.Equal(t, service.BrowserModelCancelled, receipt.Status)
	receipt, err = operationsStartWithKey(ctx, ops, user, key, group, id, dispatch)
	require.NoError(t, err)
	require.Equal(t, service.BrowserModelCancelled, receipt.Status)
	_, err = operationsStartWithKey(ctx, ops, user, key, group, uuid.NewString(), dispatch)
	require.ErrorIs(t, err, service.ErrBrowserModelKey)
	otherUser, managed, otherGroup := testManagedBrowserModelOwner(t)
	_, err = operationsStartWithKey(ctx, ops, user, managed, otherGroup, uuid.NewString(), dispatch)
	require.ErrorIs(t, err, service.ErrBrowserModelKey)
	_, err = operationsStartWithKey(ctx, ops, otherUser, managed, group, uuid.NewString(), dispatch)
	require.ErrorIs(t, err, service.ErrBrowserModelKey)
	require.Zero(t, calls.Load())
}

func TestBrowserModelManagedKeyIsIssuedOnceAndCannotBeReassignedByUser(t *testing.T) {
	ctx := t.Context()
	user, regular, group := testBrowserModelOwner(t)
	preserveWorkbenchSetting(t)
	client := testEntClient(t)
	keyRepo := NewAPIKeyRepository(client, integrationDB)
	keys := service.NewAPIKeyService(keyRepo, nil, nil, nil, nil, nil, &config.Config{})
	cfg, err := json.Marshal(service.WorkbenchConfig{ChatEnabled: true, BrowserNativeEnabled: true, AgentGroupID: group.ID})
	require.NoError(t, err)
	require.NoError(t, NewSettingRepository(client).Set(ctx, service.SettingKeyWorkbenchConfig, string(cfg)))

	type result struct {
		key *service.APIKey
		err error
	}
	results := make(chan result, 8)
	var wg sync.WaitGroup
	for i := 0; i < cap(results); i++ {
		wg.Go(func() {
			key, err := keys.GetWorkbenchKey(ctx, user.ID, group.ID)
			results <- result{key, err}
		})
	}
	wg.Wait()
	close(results)
	first := <-results
	require.NoError(t, first.err)
	require.NotEqual(t, regular.ID, first.key.ID, "a regular key with the same name cannot be used")
	for issued := range results {
		require.NoError(t, issued.err)
		require.Equal(t, first.key.ID, issued.key.ID)
		require.Equal(t, first.key.Key, issued.key.Key)
	}
	authKey, err := keyRepo.GetByKeyForAuth(ctx, first.key.Key)
	require.NoError(t, err)
	require.Equal(t, service.APIKeyPurposeWorkbench, authKey.Purpose)
	require.Equal(t, "Agent专用", authKey.Name)
	otherGroupID := group.ID + 1
	_, err = keys.Update(ctx, first.key.ID, user.ID, service.UpdateAPIKeyRequest{GroupID: &otherGroupID})
	require.ErrorIs(t, err, service.ErrInsufficientPerms)
	require.ErrorIs(t, keys.Delete(ctx, first.key.ID, user.ID), service.ErrInsufficientPerms)
}

func TestBrowserModelOperationExpiryAndInFlightCancellation(t *testing.T) {
	ctx := context.Background()
	user, key, group := testManagedBrowserModelOwner(t)
	repo := NewBrowserModelOperationRepository(integrationDB)
	ops := service.ProvideBrowserModelOperations(repo)
	defer func() { require.NoError(t, ops.Stop(ctx)) }()
	started := make(chan struct{})
	dispatch := func(ctx context.Context, writer http.ResponseWriter) {
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"started\"}\n\n")
		close(started)
		<-ctx.Done()
	}
	id := uuid.NewString()
	_, err := operationsStartWithKey(ctx, ops, user, key, group, id, dispatch)
	require.NoError(t, err)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("model dispatch did not start")
	}
	_, err = ops.Cancel(ctx, user.ID, id, false)
	require.NoError(t, err)
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		receipt, err := repo.Get(ctx, user.ID, id, true)
		require.NoError(collect, err)
		require.Equal(collect, service.BrowserModelCancelled, receipt.Status)
		require.True(collect, receipt.CancelRequested)
		require.Contains(collect, receipt.Events, "started")
	}, 3*time.Second, 20*time.Millisecond)
	_, err = integrationDB.ExecContext(ctx, `UPDATE hahacode_browser_model_operations SET replay_expires_at=NOW()-INTERVAL '1 hour'
		WHERE user_id=$1 AND operation_id=$2`, user.ID, id)
	require.NoError(t, err)
	_, err = repo.Cleanup(ctx)
	require.NoError(t, err)
	receipt, err := repo.Get(ctx, user.ID, id, true)
	require.NoError(t, err)
	require.True(t, receipt.ReplayExpired)
	require.Empty(t, receipt.Events)
	require.Equal(t, service.BrowserModelCancelled, receipt.Status)
}

func operationsStartWithKey(ctx context.Context, ops *service.BrowserModelOperations, user *service.User, key *service.APIKey,
	group *service.Group, id string, dispatch func(context.Context, http.ResponseWriter)) (service.BrowserModelReceipt, error) {
	return ops.Start(ctx, user.ID, key.ID, group.ID, id, []byte(`{"model":"Sol","input":"hello","store":false,"stream":true}`), dispatch)
}
