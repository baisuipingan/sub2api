package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type workbenchCatalogStub struct{ models []string }

func (s *workbenchCatalogStub) ModelsForGroup(context.Context, *Group) ([]string, error) {
	return s.models, nil
}

type workbenchSettingsStub struct {
	SettingRepository
	values   map[string]string
	written  map[string]string
	writeErr error
}

func (r *workbenchSettingsStub) GetValue(_ context.Context, key string) (string, error) {
	if value, ok := r.values[key]; ok {
		return value, nil
	}
	return "", ErrSettingNotFound
}

func (r *workbenchSettingsStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, key := range keys {
		out[key] = r.values[key]
	}
	return out, nil
}
func (r *workbenchSettingsStub) SetMultiple(_ context.Context, values map[string]string) error {
	r.written = values
	if r.writeErr != nil {
		return r.writeErr
	}
	for key, value := range values {
		r.values[key] = value
	}
	return nil
}

type workbenchGroupStub struct {
	GroupRepository
	group *Group
	err   error
}

func (r *workbenchGroupStub) GetByID(context.Context, int64) (*Group, error) { return r.group, r.err }

func (r *workbenchSettingsStub) Set(_ context.Context, key, value string) error {
	return r.SetMultiple(context.Background(), map[string]string{key: value})
}

func TestWorkbenchOwnsModelConfiguration(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{"site_name": "keep"}}
	groups := &workbenchGroupStub{group: &Group{ID: 7, Platform: PlatformComposite, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard}}
	svc := NewWorkbenchAdminService(NewSettingService(repo, nil), groups)
	cfg := WorkbenchConfig{ChatEnabled: true, AgentGroupID: 7, DefaultModelID: "gpt-6.2-sol", Models: []WorkbenchAgentModel{{ID: "gpt-6.2-sol"}}}
	_, err := svc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	saved, err := svc.GetConfig(ctx)
	require.NoError(t, err)
	require.True(t, saved.ChatEnabled)
	require.Equal(t, cfg.Models, saved.Models)
	require.NotEmpty(t, saved.revision)
	require.Equal(t, "keep", repo.values["site_name"])
	var persisted WorkbenchConfig
	require.NoError(t, json.Unmarshal([]byte(repo.values[SettingKeyWorkbenchConfig]), &persisted))
	require.Equal(t, cfg, persisted)
	cfg.DefaultModelID = "missing"
	_, err = svc.UpdateConfig(ctx, cfg)
	require.ErrorIs(t, err, ErrWorkbenchInvalid)
}

func workbenchPrivateStorageFixture(storageConfig OfficeStorageSettings) *PrivateFileStorageService {
	storageConfig.SecretAccessKey = "ENC:" + storageConfig.SecretAccessKey
	data, _ := json.Marshal(storageConfig)
	repo := &workbenchSettingsStub{values: map[string]string{settingKeyPrivateFileStorage: string(data)}}
	return NewPrivateFileStorageService(repo, workbenchStorageTestEncryptor{}, &BackupService{}, nil,
		func(context.Context) (func(), error) { return func() {}, nil })
}

func TestOfficeStorageDefaultsToPathStyleBeforeFirstSave(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{}}
	storage := NewPrivateFileStorageService(repo, nil, &BackupService{}, nil, nil)
	view, err := storage.GetOfficeStorageSettings(ctx)
	require.NoError(t, err)
	require.False(t, view.Configured)
	require.Equal(t, privateStorageCustom, view.Config.Source)
	require.True(t, view.Config.ForcePathStyle)

	repo.values[settingKeyPrivateFileStorage] = `{"source":"custom","force_path_style":false}`
	view, err = storage.GetOfficeStorageSettings(ctx)
	require.NoError(t, err)
	require.False(t, view.Config.ForcePathStyle)
}

type workbenchStorageTestEncryptor struct{}

func (workbenchStorageTestEncryptor) Encrypt(value string) (string, error) {
	return "ENC:" + value, nil
}

func (workbenchStorageTestEncryptor) Decrypt(value string) (string, error) {
	return strings.TrimPrefix(value, "ENC:"), nil
}
