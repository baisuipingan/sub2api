//go:build integration

package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNativeWebReadReceiptAdmissionReplayAndOwnership(t *testing.T) {
	ctx := context.Background()
	user, key, _ := testBrowserModelOwner(t)
	otherUser, otherKey, _ := testBrowserModelOwner(t)
	repo := NewNativeWebReadRepository(integrationDB)
	id := uuid.NewString()
	pageURL := "https://public.example/article"
	digest := sha256.Sum256([]byte(pageURL))

	receipt, created, err := repo.Admit(ctx, user.ID, key.ID, 0, id, digest[:])
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, service.NativeWebReadRunning, receipt.Status)

	replayed, created, err := repo.Admit(ctx, user.ID, key.ID, 0, id, digest[:])
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, receipt.OperationID, replayed.OperationID)

	_, err = repo.Get(ctx, otherUser.ID, key.ID, id)
	require.ErrorIs(t, err, service.ErrNativeWebReadNotFound)
	_, err = repo.Get(ctx, user.ID, otherKey.ID, id)
	require.ErrorIs(t, err, service.ErrNativeWebReadNotFound)

	result, err := repo.Finish(ctx, user.ID, key.ID, id, digest[:], service.NativeWebReadReceipt{
		Status: service.NativeWebReadSucceeded, URL: pageURL, Text: "已安全读取正文",
	})
	require.NoError(t, err)
	require.Equal(t, service.NativeWebReadSucceeded, result.Status)
	require.Equal(t, "已安全读取正文", result.Text)

	loaded, err := repo.Get(ctx, user.ID, key.ID, id)
	require.NoError(t, err)
	require.Equal(t, pageURL, loaded.URL)
	require.Equal(t, "已安全读取正文", loaded.Text)

	_, err = integrationDB.ExecContext(ctx, `UPDATE api_keys SET purpose='workbench' WHERE id=$1`, key.ID)
	require.NoError(t, err)
	_, _, err = repo.Admit(ctx, user.ID, key.ID, 0, uuid.NewString(), digest[:])
	require.ErrorIs(t, err, service.ErrNativeWebReadKey)

	_, err = integrationDB.ExecContext(ctx, `UPDATE api_keys SET purpose='', expires_at=NOW()-INTERVAL '1 minute' WHERE id=$1`, key.ID)
	require.NoError(t, err)
	_, _, err = repo.Admit(ctx, user.ID, key.ID, 0, uuid.NewString(), digest[:])
	require.ErrorIs(t, err, service.ErrNativeWebReadKey)
}

func TestNativeWebReadReceiptRateLimitIsPerKeyAndKeepsSameIDReplay(t *testing.T) {
	ctx := context.Background()
	user, key, _ := testBrowserModelOwner(t)
	repo := NewNativeWebReadRepository(integrationDB)
	digest := sha256.Sum256([]byte("https://public.example/article"))
	ids := make([]string, service.NativeWebReadMaxPerMinute)
	for i := range ids {
		ids[i] = uuid.NewString()
		_, created, err := repo.Admit(ctx, user.ID, key.ID, 0, ids[i], digest[:])
		require.NoError(t, err)
		require.True(t, created)
	}
	_, created, err := repo.Admit(ctx, user.ID, key.ID, 0, ids[0], digest[:])
	require.NoError(t, err)
	require.False(t, created)
	_, _, err = repo.Admit(ctx, user.ID, key.ID, 0, uuid.NewString(), digest[:])
	require.ErrorIs(t, err, service.ErrNativeWebReadRateLimit)
}

func TestNativeWebReadBrowserAdmissionRequiresCurrentManagedGroup(t *testing.T) {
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

	repo := NewNativeWebReadRepository(integrationDB)
	digest := sha256.Sum256([]byte("https://public.example/article"))
	operationID := uuid.NewString()
	_, _, err := repo.Admit(ctx, user.ID, managedKey.ID, group.ID, operationID, digest[:])
	require.ErrorIs(t, err, service.ErrNativeWebReadDisabled)

	cfg.BrowserNativeEnabled = true
	setConfig()
	_, _, err = repo.Admit(ctx, user.ID, managedKey.ID, group.ID+1, operationID, digest[:])
	require.ErrorIs(t, err, service.ErrOfficeRouteChanged)
	_, _, err = repo.Admit(ctx, user.ID, ordinaryKey.ID, group.ID, operationID, digest[:])
	require.ErrorIs(t, err, service.ErrNativeWebReadKey)
	_, _, err = repo.Admit(ctx, user.ID, managedKey.ID, 0, operationID, digest[:])
	require.ErrorIs(t, err, service.ErrNativeWebReadKey)
	receipt, created, err := repo.Admit(ctx, user.ID, managedKey.ID, group.ID, operationID, digest[:])
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, managedKey.ID, receipt.APIKeyID)
}
