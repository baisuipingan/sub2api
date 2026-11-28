package service

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchProfileCatalogRoundTripAndRunLimits(t *testing.T) {
	ctx := context.Background()
	const alias = "public-office"
	const profileID = "gpt-6.2-sol"
	repo := &workbenchSettingsStub{values: map[string]string{
		SettingKeyWorkbenchConfig: `{"chat_enabled":true,"agent_group_id":7,"max_output_tokens":4096,"models":[{"id":"public-office","profile_id":"gpt-6.2-sol","default_reasoning":"high"}]}`,
	}}
	settings := NewSettingService(repo, nil)
	agent, _ := officeBridgeFixture(http.NotFoundHandler())
	agent.settings = settings
	agent.groups = NewGroupService(&workbenchGroupStub{group: &Group{ID: 7, Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard}}, nil)
	agent.catalog = &workbenchCatalogStub{models: []string{alias}}
	admission := &workbenchRunAdmissionRecorder{}
	agent.repo = admission
	agent.workbenchKey = func(context.Context, int64, *Group) (int64, error) { return 5, nil }
	admin := NewWorkbenchAdminService(settings, agent, nil)

	builtins, err := admin.ExportModelProfileCatalog(ctx)
	require.NoError(t, err)
	require.Greater(t, len(builtins.Profiles), 30)
	body, err := json.Marshal(builtins)
	require.NoError(t, err)
	all, err := parseWorkbenchProfileCatalog(body)
	require.NoError(t, err)
	merged, err := mergeWorkbenchProfileCatalog(all.Profiles)
	require.NoError(t, err)
	require.Equal(t, builtins.Profiles, merged)

	profile := *workbenchProfileByID(profileID, builtins.Profiles)
	profile.OfficialMaxOutputTokens = workbenchProfileTokenLimit(2048)
	profile.Model.MaxOutputTokens = 2048
	profile.Model.DefaultMaxOutputTokens = 2048
	document := WorkbenchProfileCatalogDocument{SchemaVersion: 1, Revision: "2026-11-28.1", Profiles: []WorkbenchModelProfile{profile}}
	body, err = json.Marshal(document)
	require.NoError(t, err)
	imported, err := admin.ImportModelProfileCatalog(ctx, body)
	require.NoError(t, err)
	require.Equal(t, "imported", imported.Catalog.Source)
	require.Equal(t, 4096, imported.DeploymentMaxOutputTokens)
	require.Equal(t, document.Revision, imported.Catalog.Revision)
	require.NotEmpty(t, imported.Catalog.ImportedAt)
	require.Equal(t, len(builtins.Profiles), imported.Catalog.ProfileCount)
	require.Equal(t, 1, imported.Catalog.ImportedProfileCount)
	require.Zero(t, repo.groupID)
	active, err := admin.ExportModelProfileCatalog(ctx)
	require.NoError(t, err)
	require.Equal(t, document, active)

	public, err := agent.ChatModels(ctx)
	require.NoError(t, err)
	require.Len(t, public.Models, 1)
	require.Equal(t, alias, public.Models[0].DisplayName)
	require.Equal(t, 2048, public.Models[0].DefaultMaxOutputTokens)
	*public.Models[0].MaxOutputTokens = 8888
	run, err := agent.SubmitChat(ctx, 3, uuid.NewString(), WorkbenchChatSubmit{RunID: uuid.NewString(), Model: alias, Content: "Hi"})
	require.NoError(t, err)
	require.Equal(t, 2048, run.Limits.MaxOutputTokens)
	require.Equal(t, officeDigest([]byte(repo.values[SettingKeyWorkbenchProfileCatalog])), admission.admission.ProfileCatalogDigest)

	profile.OfficialReasoningLevels = []string{"low"}
	profile.Model.ReasoningLevels = []string{"low"}
	profile.Model.DefaultReasoning = "low"
	document.Profiles[0] = profile
	body, err = json.Marshal(document)
	require.NoError(t, err)
	_, err = admin.ImportModelProfileCatalog(ctx, body)
	require.ErrorIs(t, err, ErrWorkbenchProfileCatalogConflict)
	require.Equal(t, map[string]string{"model_id": alias, "field": "default_reasoning"}, infraerrors.FromError(err).Metadata)
	loaded, err := admin.ModelProfiles(ctx)
	require.NoError(t, err)
	require.Equal(t, imported.Catalog, loaded.Catalog)

	restored, err := admin.ResetModelProfileCatalog(ctx)
	require.NoError(t, err)
	require.Equal(t, "builtin", restored.Catalog.Source)
	public, err = agent.ChatModels(ctx)
	require.NoError(t, err)
	require.Equal(t, 4096, public.Models[0].DefaultMaxOutputTokens)
}

func TestWorkbenchProfileCatalogRejectsConflictingResetAndRecoversInvalidImport(t *testing.T) {
	ctx := context.Background()
	repo := &workbenchSettingsStub{values: map[string]string{}}
	settings := NewSettingService(repo, nil)
	admin := NewWorkbenchAdminService(settings, &OfficeAgentService{}, nil)
	p := *workbenchProfileByID("gpt-6.2-sol", workbenchBuiltinProfiles())
	p.ID, p.Model.ID, p.Aliases = "new-reviewed-model", "new-reviewed-model", []string{"new-reviewed-model"}
	body, err := json.Marshal(WorkbenchProfileCatalogDocument{SchemaVersion: 1, Revision: "new", Profiles: []WorkbenchModelProfile{p}})
	require.NoError(t, err)
	_, err = admin.ImportModelProfileCatalog(ctx, body)
	require.NoError(t, err)
	_, err = admin.UpdateConfig(ctx, WorkbenchConfig{Models: []WorkbenchAgentModel{{ID: "public-alias", ProfileID: p.ID}}})
	require.NoError(t, err)
	_, err = admin.ResetModelProfileCatalog(ctx)
	require.ErrorIs(t, err, ErrWorkbenchProfileCatalogConflict)
	require.Equal(t, "profile_id", infraerrors.FromError(err).Metadata["field"])

	repo.values[SettingKeyWorkbenchProfileCatalog] = `{"schema_version":999}`
	fallback, err := admin.ModelProfiles(ctx)
	require.NoError(t, err)
	require.Equal(t, "builtin", fallback.Catalog.Source)
	require.True(t, fallback.Catalog.InvalidImport)
	restored, err := admin.ResetModelProfileCatalog(ctx)
	require.NoError(t, err)
	require.False(t, restored.Catalog.InvalidImport)
}

func TestWorkbenchProfileCatalogValidation(t *testing.T) {
	profile := workbenchBuiltinProfiles()[0]
	body, err := json.Marshal(WorkbenchProfileCatalogDocument{SchemaVersion: 1, Revision: "test", Profiles: []WorkbenchModelProfile{profile}})
	require.NoError(t, err)
	for _, tc := range []struct{ name, before, after, field string }{
		{"unknown field", `"revision":"test"`, `"revision":"test","api_key":"secret"`, ""},
		{"duplicate field", `"revision":"test"`, `"revision":"one","revision":"test"`, ""},
		{"case variant", `"revision":"test"`, `"Revision":"test"`, ""},
		{"future schema", `"schema_version":1`, `"schema_version":2`, "schema_version"},
		{"non official source", "developers.openai.com", "developers.openai.com.other.net", "profiles[0].source_url"},
		{"unsafe source", "https://developers.openai.com", "javascript://developers.openai.com", "profiles[0].source_url"},
		{"missing boolean", `"supports_tool_call":true`, `"supports_tool_call":null`, "profiles[0].model"},
		{"invalid context", `"official_context_window":1050000`, `"official_context_window":90000000`, "profiles[0].official_context_window"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := strings.Replace(string(body), tc.before, tc.after, 1)
			require.NotEqual(t, string(body), changed)
			_, err := parseWorkbenchProfileCatalog([]byte(changed))
			require.ErrorIs(t, err, ErrWorkbenchProfileCatalogInvalid)
			require.Equal(t, tc.field, infraerrors.FromError(err).Metadata["field"])
		})
	}
	profile.Aliases = append(profile.Aliases, "deepseek-v4.1-flash")
	_, err = mergeWorkbenchProfileCatalog([]WorkbenchModelProfile{profile})
	require.ErrorIs(t, err, ErrWorkbenchProfileCatalogInvalid)
	require.Equal(t, "profiles[0].aliases", infraerrors.FromError(err).Metadata["field"])
}

func TestWorkbenchProfileCatalogMiloDocument(t *testing.T) {
	path := os.Getenv("WORKBENCH_TEST_MILO_PROFILE_DOCUMENT")
	if path == "" {
		t.Skip("optional MiloRouter catalog compatibility fixture unavailable")
	}
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	document, err := parseWorkbenchProfileCatalog(body)
	require.NoError(t, err)
	_, err = mergeWorkbenchProfileCatalog(document.Profiles)
	require.NoError(t, err)
}
