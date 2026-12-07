package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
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
	groupID  int64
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

func (r *workbenchSettingsStub) SaveWorkbenchConfig(ctx context.Context, value string, groupID int64, expectedCatalog string) (string, []string, error) {
	if r.values[SettingKeyWorkbenchProfileCatalog] != expectedCatalog {
		return "", nil, ErrWorkbenchProfileCatalogChanged
	}
	r.groupID = groupID
	var previous, incoming WorkbenchConfig
	_ = json.Unmarshal([]byte(r.values[SettingKeyWorkbenchConfig]), &previous)
	if err := json.Unmarshal([]byte(value), &incoming); err != nil {
		return "", nil, err
	}
	if incoming.OutputLimitMode == "" {
		if previous.OutputLimitMode != "" {
			incoming.OutputLimitMode = previous.OutputLimitMode
			incoming.MaxOutputTokens = previous.MaxOutputTokens
		} else if incoming.MaxOutputTokens == nil {
			incoming.MaxOutputTokens = previous.MaxOutputTokens
		}
		merged, err := json.Marshal(incoming)
		if err != nil {
			return "", nil, err
		}
		value = string(merged)
	}
	return value, nil, r.Set(ctx, SettingKeyWorkbenchConfig, value)
}

func (r *workbenchSettingsStub) SaveWorkbenchProfileCatalog(ctx context.Context, previous, next, configRevision string) error {
	cfg, err := decodeWorkbenchConfig(r.values[SettingKeyWorkbenchConfig])
	if err != nil {
		return err
	}
	if r.values[SettingKeyWorkbenchProfileCatalog] != previous || cfg.revision != configRevision {
		return ErrWorkbenchProfileCatalogChanged
	}
	return r.Set(ctx, SettingKeyWorkbenchProfileCatalog, next)
}

func TestWorkbenchAdminOutputLimitValidatesAndReportsCurrentValue(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{}}
	admin := NewWorkbenchAdminService(NewSettingService(repo, nil),
		&OfficeAgentService{cfg: config.OfficeAgentConfig{MaxOutputTokens: 12288}}, nil)
	before, err := admin.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, 12288, *before.MaxOutputTokens)
	require.Equal(t, workbenchOutputCustom, before.OutputLimitMode)

	for _, invalid := range []int{-1, 0, 127, 32769} {
		cfg := WorkbenchConfig{MaxOutputTokens: &invalid}
		_, err := admin.UpdateConfig(ctx, cfg)
		require.ErrorIs(t, err, ErrWorkbenchOutputLimitInvalid)
	}
	require.Empty(t, repo.written)

	limit := 32768
	saved, err := admin.UpdateConfig(ctx, WorkbenchConfig{MaxOutputTokens: &limit})
	require.NoError(t, err)
	require.Equal(t, limit, *saved.MaxOutputTokens)
	actual, err := admin.ModelProfiles(ctx)
	require.NoError(t, err)
	require.Equal(t, limit, actual.DeploymentMaxOutputTokens)

	// Existing clients can still save workbench settings without the new field.
	saved, err = admin.UpdateConfig(ctx, WorkbenchConfig{FilesEnabled: true})
	require.NoError(t, err)
	require.Equal(t, limit, *saved.MaxOutputTokens)
	require.True(t, saved.FilesEnabled)

	defaultLimit := config.OfficeAgentDefaultMaxOutputTokens
	saved, err = admin.UpdateConfig(ctx, WorkbenchConfig{OutputLimitMode: workbenchOutputCustom, MaxOutputTokens: &defaultLimit})
	require.NoError(t, err)
	require.Equal(t, workbenchOutputCustom, saved.OutputLimitMode)
	require.Equal(t, defaultLimit, *saved.MaxOutputTokens)

	saved, err = admin.UpdateConfig(ctx, WorkbenchConfig{OutputLimitMode: workbenchOutputProvider})
	require.NoError(t, err)
	require.Equal(t, workbenchOutputProvider, saved.OutputLimitMode)
	require.Zero(t, *saved.MaxOutputTokens)

	saved, err = admin.UpdateConfig(ctx, WorkbenchConfig{MaxOutputTokens: &limit})
	require.NoError(t, err)
	require.Equal(t, workbenchOutputProvider, saved.OutputLimitMode)
	require.Zero(t, *saved.MaxOutputTokens)
}

func TestWorkbenchBrowserOutputPolicyMigratesLegacyDefaults(t *testing.T) {
	for _, test := range []struct {
		name, config string
		legacy, want int
	}{
		{"new install", "", 8192, 0},
		{"default saved by old UI", `{"max_output_tokens":8192}`, 8192, 0},
		{"nondefault deployment", "", 4096, 4096},
		{"nondefault setting", `{"max_output_tokens":16384}`, 8192, 16384},
		{"explicit current default", `{"output_limit_mode":"custom","max_output_tokens":8192}`, 4096, 8192},
		{"explicit provider", `{"output_limit_mode":"provider"}`, 4096, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg, err := decodeWorkbenchConfig(test.config)
			require.NoError(t, err)
			require.Equal(t, test.want, cfg.browserOutputLimit(test.legacy))
			require.Positive(t, cfg.workerOutputLimit(test.legacy))
		})
	}
}

func TestWorkbenchOwnsModelConfiguration(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{"site_name": "keep"}}
	groups := &workbenchGroupStub{group: &Group{ID: 7, Platform: PlatformComposite, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard}}
	agent := &OfficeAgentService{
		groups:  NewGroupService(groups, nil),
		catalog: &workbenchCatalogStub{models: []string{"gpt-6.2-sol"}},
	}
	svc := NewWorkbenchAdminService(NewSettingService(repo, nil), agent, nil)
	cfg := WorkbenchConfig{ChatEnabled: true, BrowserNativeEnabled: true, AgentGroupID: 7, DefaultModelID: "gpt-6.2-sol",
		BrowserRunLimitMode: workbenchRunLimitUnlimited, BrowserMaxModelCalls: WorkbenchDefaultBrowserModelCalls, BrowserMaxToolCalls: WorkbenchDefaultBrowserToolCalls,
		Models: []WorkbenchAgentModel{{ID: "gpt-6.2-sol"}}}
	_, err := svc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	saved, err := svc.GetConfig(ctx)
	require.NoError(t, err)
	require.True(t, saved.ChatEnabled)
	require.Equal(t, int64(7), repo.groupID)
	require.Equal(t, cfg.Models, saved.Models)
	require.NotEmpty(t, saved.revision)
	require.Equal(t, "keep", repo.values["site_name"])
	var persisted WorkbenchConfig
	require.NoError(t, json.Unmarshal([]byte(repo.values[SettingKeyWorkbenchConfig]), &persisted))
	require.Equal(t, cfg, persisted)
	cfg.DefaultModelID = "missing"
	_, err = svc.UpdateConfig(ctx, cfg)
	require.ErrorIs(t, err, ErrWorkbenchInvalid)

	cfg.Models[0].ID = "missing"
	_, err = svc.UpdateConfig(ctx, cfg)
	require.ErrorIs(t, err, ErrWorkbenchModelUnavailable)
	saved, err = svc.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "gpt-6.2-sol", saved.Models[0].ID)
}

func TestWorkbenchRejectsChatWithoutBrowserNativeExecution(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{}}
	groups := &workbenchGroupStub{group: &Group{ID: 7, Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard}}
	agent := &OfficeAgentService{
		groups:  NewGroupService(groups, nil),
		catalog: &workbenchCatalogStub{models: []string{"gpt-6.2-sol"}},
	}
	svc := NewWorkbenchAdminService(NewSettingService(repo, nil), agent, nil)
	cfg := WorkbenchConfig{ChatEnabled: true, AgentGroupID: 7, DefaultModelID: "gpt-6.2-sol",
		Models: []WorkbenchAgentModel{{ID: "gpt-6.2-sol"}}}

	_, err := svc.UpdateConfig(ctx, cfg)
	require.ErrorIs(t, err, ErrWorkbenchBrowserNativeRequired)
	require.Empty(t, repo.written)

	cfg.BrowserNativeEnabled = true
	saved, err := svc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	require.True(t, saved.ChatEnabled)
	require.True(t, saved.BrowserNativeEnabled)
}

func TestBrowserNativeOfficeDoesNotRequirePrivateFileStorage(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{}}
	groups := &workbenchGroupStub{group: &Group{ID: 7, Platform: PlatformComposite, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard}}
	agent := &OfficeAgentService{
		groups:  NewGroupService(groups, nil),
		catalog: &workbenchCatalogStub{models: []string{"gpt-6.2-sol"}},
	}
	svc := NewWorkbenchAdminService(NewSettingService(repo, nil), agent, nil)
	cfg := WorkbenchConfig{ChatEnabled: true, BrowserNativeEnabled: true, OfficeEnabled: true,
		AgentGroupID: 7, DefaultModelID: "gpt-6.2-sol", BrowserMaxModelCalls: 24, BrowserMaxToolCalls: 64,
		Models: []WorkbenchAgentModel{{ID: "gpt-6.2-sol"}}}
	saved, err := svc.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	require.True(t, saved.OfficeEnabled)
	require.False(t, saved.FilesEnabled)
}

func TestWorkbenchBrowserRunBudgetsDefaultValidateAndPersist(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{SettingKeyWorkbenchConfig: `{"chat_enabled":false}`}}
	admin := NewWorkbenchAdminService(NewSettingService(repo, nil), &OfficeAgentService{cfg: config.OfficeAgentConfig{}}, nil)
	legacy, err := admin.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, workbenchRunLimitUnlimited, legacy.BrowserRunLimitMode)
	require.Equal(t, 64, legacy.BrowserMaxModelCalls)
	require.Equal(t, 256, legacy.BrowserMaxToolCalls)

	for _, test := range []struct {
		mode                string
		model, tool         int
		wantMode            string
		wantModel, wantTool int
	}{
		{"", 0, 0, workbenchRunLimitUnlimited, 64, 256},
		{workbenchRunLimitUnlimited, 24, 64, workbenchRunLimitUnlimited, 24, 64},
		{workbenchRunLimitCapped, 1, 1, workbenchRunLimitCapped, 1, 1},
		{workbenchRunLimitCapped, 512, 9999, workbenchRunLimitCapped, 512, 9999},
		{"invalid", 24, 64, "", 0, 0},
		{workbenchRunLimitCapped, 513, 9999, "", 0, 0},
		{workbenchRunLimitCapped, 512, 10000, "", 0, 0},
		{workbenchRunLimitCapped, -1, 256, "", 0, 0},
		{workbenchRunLimitCapped, 64, -1, "", 0, 0},
	} {
		cfg := WorkbenchConfig{BrowserRunLimitMode: test.mode, BrowserMaxModelCalls: test.model, BrowserMaxToolCalls: test.tool}
		previous := repo.values[SettingKeyWorkbenchConfig]
		saved, err := admin.UpdateConfig(ctx, cfg)
		if test.wantModel == 0 {
			require.ErrorIs(t, err, ErrWorkbenchInvalid)
			require.Equal(t, previous, repo.values[SettingKeyWorkbenchConfig])
			continue
		}
		require.NoError(t, err)
		require.Equal(t, test.wantMode, saved.BrowserRunLimitMode)
		require.Equal(t, test.wantModel, saved.BrowserMaxModelCalls)
		require.Equal(t, test.wantTool, saved.BrowserMaxToolCalls)
		current, err := admin.GetConfig(ctx)
		require.NoError(t, err)
		require.Equal(t, test.wantMode, current.BrowserRunLimitMode)
		require.Equal(t, test.wantModel, current.BrowserMaxModelCalls)
		require.Equal(t, test.wantTool, current.BrowserMaxToolCalls)
	}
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
