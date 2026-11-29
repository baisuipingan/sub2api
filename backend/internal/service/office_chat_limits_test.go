package service

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type workbenchRunAdmissionRecorder struct {
	OfficeAgentRepository
	admission OfficeRunAdmission
}

func (*workbenchRunAdmissionRecorder) GetConversation(_ context.Context, userID int64, id string) (*OfficeConversation, error) {
	return &OfficeConversation{ID: id, UserID: userID}, nil
}

func (r *workbenchRunAdmissionRecorder) AdmitRun(_ context.Context, in OfficeRunAdmission) (*OfficeRun, bool, error) {
	r.admission = in
	return &OfficeRun{ID: in.RunID, Limits: in.Limits}, true, nil
}

func TestWorkbenchServerSideChatExecutionIsDisabled(t *testing.T) {
	d := config.OfficeAgentConfig{Enabled: true, WorkerToken: strings.Repeat("x", 32), MaxConcurrentCalls: 1,
		MaxModelCalls: 12, MaxToolCalls: 24, MaxOutputTokens: 16384, MaxRunSeconds: 900}
	repo := &workbenchRunAdmissionRecorder{}
	svc := &OfficeAgentService{cfg: d, repo: repo}
	svc.BindGatewayRouter(http.NotFoundHandler())
	for _, nativeEnabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy mode", true: "browser-native mode"}[nativeEnabled], func(t *testing.T) {
			nativeFlag := "false"
			if nativeEnabled {
				nativeFlag = "true"
			}
			svc.settings = NewSettingService(&workbenchSettingsStub{values: map[string]string{
				SettingKeyWorkbenchConfig: `{"chat_enabled":true,"browser_native_enabled":` + nativeFlag + `,"agent_group_id":7,"models":[{"id":"gpt-6.1-sol"}]}`,
			}}, &config.Config{OfficeAgent: d})
			_, err := svc.SubmitChat(context.Background(), 4, uuid.NewString(), WorkbenchChatSubmit{
				RunID: uuid.NewString(), Model: "gpt-6.1-sol", Content: "Hello",
			})
			require.ErrorIs(t, err, ErrOfficeDisabled)
			require.Empty(t, repo.admission.RunID)
		})
	}
}

func TestBrowserNativeStatusDisablesLegacyExecutionAndUsesLocalOfficeTools(t *testing.T) {
	d := config.OfficeAgentConfig{Enabled: true, WorkerToken: strings.Repeat("x", 32)}
	settings := NewSettingService(&workbenchSettingsStub{values: map[string]string{
		SettingKeyWorkbenchConfig: `{"chat_enabled":true,"browser_native_enabled":true,"office_enabled":true,"files_enabled":false,"agent_group_id":7}`,
	}}, &config.Config{OfficeAgent: d})
	svc := &OfficeAgentService{cfg: d, settings: settings, repo: &workbenchRunAdmissionRecorder{}}
	svc.BindGatewayRouter(http.NotFoundHandler())

	status, err := svc.ChatStatus(context.Background())
	require.NoError(t, err)
	require.True(t, status.BrowserNativeEnabled)
	require.False(t, status.Enabled)
	require.False(t, status.BrowserDriven)
	require.True(t, status.OfficeEnabled)
	require.False(t, status.UploadsEnabled)
	require.Contains(t, status.OfficeFileExtensions, ".xlsx")
	require.Contains(t, status.OfficeFileExtensions, ".pptx")
	require.Equal(t, WorkbenchDefaultBrowserModelCalls, status.BrowserMaxModelCalls)
	require.Equal(t, WorkbenchDefaultBrowserToolCalls, status.BrowserMaxToolCalls)
	require.False(t, svc.LegacyExecutionEnabled(context.Background()))
	require.ErrorIs(t, svc.EnsureLegacyChatExecution(context.Background()), ErrOfficeDisabled)
	_, err = svc.AdvanceWorkbench(context.Background(), 4, uuid.NewString())
	require.ErrorIs(t, err, ErrOfficeDisabled)
}

func TestWorkbenchSharedModelNameAndOutputBudget(t *testing.T) {
	ctx := context.Background()
	const configJSON = `{"chat_enabled":true,"agent_group_id":7,"models":[{"id":"gpt-6.2-sol","display_name":"Office model","default_max_output_tokens":4000}]}`
	settings := &workbenchSettingsStub{values: map[string]string{
		"workbench_chat_enabled": "true", SettingKeyWorkbenchConfig: configJSON,
	}}
	repo := &workbenchRunAdmissionRecorder{}
	svc, _ := officeBridgeFixture(http.NotFoundHandler())
	svc.repo = repo
	svc.settings = NewSettingService(settings, nil)
	svc.groups = NewGroupService(&workbenchGroupStub{group: &Group{
		ID: 7, Status: StatusActive, Platform: PlatformOpenAI, SubscriptionType: SubscriptionTypeStandard,
	}}, nil)
	svc.catalog = &workbenchCatalogStub{models: []string{"gpt-6.2-sol"}}
	svc.workbenchKey = func(context.Context, int64, *Group) (int64, error) { return 5, nil }
	for _, tc := range []struct {
		name           string
		deployed, want int
		saved          int
	}{
		{"administrator default", 16384, 4000, 0},
		{"legacy deployment ceiling", 2048, 2048, 0},
		{"saved global ceiling", 16384, 3072, 3072},
		{"saved budget above legacy ceiling", 2048, 4000, 4096},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc.cfg.MaxOutputTokens = tc.deployed
			if tc.saved > 0 {
				cfg, err := svc.settings.GetWorkbenchConfig(ctx)
				require.NoError(t, err)
				cfg.MaxOutputTokens = &tc.saved
				_, err = NewWorkbenchAdminService(svc.settings, svc, nil).UpdateConfig(ctx, *cfg)
				require.NoError(t, err)
			}
			catalog, err := svc.ChatModels(ctx)
			require.NoError(t, err)
			require.Len(t, catalog.Models, 1)
			model := catalog.Models[0]
			require.Equal(t, "Office model", model.DisplayName)
			require.Equal(t, 922000, *model.MaxInputTokens)
			require.Equal(t, tc.want, model.DefaultMaxOutputTokens)
		})
	}
}

func TestWorkbenchResponsesOutputPolicyIsPinnedForReplay(t *testing.T) {
	const id = "gpt-6.2-sol"
	settings := &workbenchSettingsStub{values: map[string]string{
		SettingKeyWorkbenchConfig: `{"chat_enabled":true,"agent_group_id":7,"max_output_tokens":8192,
			"models":[{"id":"gpt-6.2-sol","default_max_output_tokens":128000}]}`,
	}}
	svc, _ := officeBridgeFixture(http.NotFoundHandler())
	svc.settings = NewSettingService(settings, nil)
	svc.groups = NewGroupService(&workbenchGroupStub{group: &Group{
		ID: 7, Status: StatusActive, Platform: PlatformOpenAI, SubscriptionType: SubscriptionTypeStandard,
	}}, nil)
	svc.catalog = NewWorkbenchChatModelCatalog(&workbenchFixtureModelAccounts{accounts: []Account{
		workbenchFixtureModelAccount(PlatformOpenAI, map[string]any{id: id}),
	}}, nil, nil)
	svc.workbenchKey = func(context.Context, int64, *Group) (int64, error) { return 5, nil }

	run := OfficeRun{ID: uuid.NewString(), Model: id, Limits: OfficeRunLimits{MaxOutputTokens: 0}}
	params := workbenchBrowserParameters{Protocol: workbenchProtocolResponses, HistoryVersion: workbenchReplayHistoryVersion,
		MaxInputTokens: 922000, OutputContextReserve: 128000}
	replay := &replayTestRepository{state: OfficeReplayState{Turns: []OfficeReplayTurn{{
		Sequence: 1, RunID: run.ID, User: OfficeMessage{Role: "user", Content: json.RawMessage(`"Hello"`)},
	}}}}
	input, err := svc.replayTestInput(t, replay, run, params, nil)
	require.NoError(t, err)
	_, body, err := buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(body, "max_output_tokens").Exists())
	require.Equal(t, 922000, svc.workbenchReplayLimit(params, input).tokens)

	// An admitted run from the old version keeps its captured request limit.
	run.Limits.MaxOutputTokens = 8192
	params.OutputContextReserve = 0
	input, err = svc.replayTestInput(t, replay, run, params, nil)
	require.NoError(t, err)
	_, body, err = buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.EqualValues(t, 8192, gjson.GetBytes(body, "max_output_tokens").Int())
}
