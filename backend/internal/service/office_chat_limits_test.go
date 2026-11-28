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

func TestWorkbenchSubmitUsesDeploymentLimitsInsteadOfLegacyTaskBudgets(t *testing.T) {
	d := config.OfficeAgentConfig{Enabled: true, WorkerToken: strings.Repeat("x", 32), MaxConcurrentCalls: 1,
		MaxModelCalls: 12, MaxToolCalls: 24, MaxOutputTokens: 16384, MaxRunSeconds: 900}
	settings := NewSettingService(&workbenchSettingsStub{values: map[string]string{
		"workbench_chat_enabled": "true", "workbench_office_enabled": "true", "workbench_files_enabled": "true",
		SettingKeyWorkbenchConfig: `{"chat_enabled":true,"agent_group_id":7,
			"models":[{"id":"gpt-6.1-sol","default_reasoning":"high"}],"default_model_id":"gpt-6.1-sol"}`,
		"workbench_chat_concurrent_runs": "7", "workbench_office_concurrent_runs": "2",
		"workbench_max_model_calls": "1", "workbench_max_tool_calls": "1", "workbench_max_output_tokens": "128",
		"workbench_max_run_seconds": "30", "workbench_max_run_credits": "1",
	}}, &config.Config{OfficeAgent: d})
	repo := &workbenchRunAdmissionRecorder{}
	svc := &OfficeAgentService{cfg: d, repo: repo, settings: settings,
		groups:       NewGroupService(&workbenchGroupStub{group: &Group{ID: 7, Status: StatusActive, Platform: PlatformComposite, SubscriptionType: SubscriptionTypeStandard}}, nil),
		catalog:      &workbenchCatalogStub{models: []string{"gpt-6.1-sol", "gpt-6-sol"}},
		workbenchKey: func(context.Context, int64, *Group) (int64, error) { return 5, nil }}
	svc.BindGatewayRouter(http.NotFoundHandler())

	for _, legacyTaskMode := range []bool{false, true} {
		run, err := svc.SubmitChat(context.Background(), 4, uuid.NewString(), WorkbenchChatSubmit{
			RunID: uuid.NewString(), Model: "gpt-6.1-sol", Content: "Hello", TaskMode: legacyTaskMode,
		})
		require.NoError(t, err)
		require.True(t, repo.admission.BrowserDriven)
		require.Equal(t, "chat", repo.admission.Mode)
		require.Zero(t, repo.admission.MaxActiveRuns)
		require.NotEmpty(t, repo.admission.AgentConfigRevision)
		require.Equal(t, "high", gjson.GetBytes(repo.admission.Parameters, "reasoning_effort").String())
		require.Equal(t, OfficeRunLimits{MaxModelCalls: 12, MaxToolCalls: 24, MaxOutputTokens: 16384, MaxRunSeconds: 900}, run.Limits)
	}

	_, err := svc.SubmitChat(context.Background(), 4, uuid.NewString(), WorkbenchChatSubmit{
		RunID: uuid.NewString(), Model: "gpt-6.1-sol", Content: "Explicit effort", ReasoningEffort: "low",
	})
	require.NoError(t, err)
	require.Equal(t, "low", gjson.GetBytes(repo.admission.Parameters, "reasoning_effort").String())

	_, err = svc.SubmitChat(context.Background(), 4, uuid.NewString(), WorkbenchChatSubmit{
		RunID: uuid.NewString(), Model: "gpt-6.1-sol", Content: "Stale effort", ReasoningEffort: "minimal",
	})
	require.ErrorIs(t, err, ErrOfficeRouteChanged)

	_, err = svc.SubmitChat(context.Background(), 4, uuid.NewString(), WorkbenchChatSubmit{
		RunID: uuid.NewString(), Model: "gpt-6-sol", Content: "Unlisted model",
	})
	require.ErrorIs(t, err, ErrOfficeRouteChanged)

	repo.admission = OfficeRunAdmission{}
	svc.workbenchKey = func(context.Context, int64, *Group) (int64, error) { return 0, ErrOfficeRouteChanged }
	_, err = svc.SubmitChat(context.Background(), 4, uuid.NewString(), WorkbenchChatSubmit{
		RunID: uuid.NewString(), Model: "gpt-6.1-sol", Content: "Group changed",
	})
	require.ErrorIs(t, err, ErrOfficeRouteChanged)
	require.Empty(t, repo.admission.RunID)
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
			run, err := svc.SubmitChat(ctx, 4, uuid.NewString(), WorkbenchChatSubmit{
				RunID: uuid.NewString(), Model: model.ID, Content: "Hello",
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, run.Limits.MaxOutputTokens)
			require.EqualValues(t, 922000, gjson.GetBytes(repo.admission.Parameters, "max_input_tokens").Int())
		})
	}
}

func TestWorkbenchResponsesOutputPolicyIsPinnedForReplay(t *testing.T) {
	const id = "gpt-6.2-sol"
	settings := &workbenchSettingsStub{values: map[string]string{
		SettingKeyWorkbenchConfig: `{"chat_enabled":true,"agent_group_id":7,"max_output_tokens":8192,
			"models":[{"id":"gpt-6.2-sol","default_max_output_tokens":128000}]}`,
	}}
	admission := &workbenchRunAdmissionRecorder{}
	svc, _ := officeBridgeFixture(http.NotFoundHandler())
	svc.repo = admission
	svc.settings = NewSettingService(settings, nil)
	svc.groups = NewGroupService(&workbenchGroupStub{group: &Group{
		ID: 7, Status: StatusActive, Platform: PlatformOpenAI, SubscriptionType: SubscriptionTypeStandard,
	}}, nil)
	svc.catalog = NewWorkbenchChatModelCatalog(&workbenchFixtureModelAccounts{accounts: []Account{
		workbenchFixtureModelAccount(PlatformOpenAI, map[string]any{id: id}),
	}}, nil, nil)
	svc.workbenchKey = func(context.Context, int64, *Group) (int64, error) { return 5, nil }

	run, err := svc.SubmitChat(context.Background(), 4, uuid.NewString(), WorkbenchChatSubmit{
		RunID: uuid.NewString(), Model: id, Content: "Hello",
	})
	require.NoError(t, err)
	require.Zero(t, run.Limits.MaxOutputTokens)
	var params workbenchBrowserParameters
	require.NoError(t, json.Unmarshal(admission.admission.Parameters, &params))
	require.Equal(t, workbenchProtocolResponses, params.Protocol)
	require.Equal(t, 128000, params.OutputContextReserve)

	run.Model = id
	replay := &replayTestRepository{state: OfficeReplayState{Turns: []OfficeReplayTurn{{
		Sequence: 1, RunID: run.ID, User: OfficeMessage{Role: "user", Content: admission.admission.UserContent},
	}}}}
	input, err := svc.replayTestInput(t, replay, *run, params, nil)
	require.NoError(t, err)
	_, body, err := buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(body, "max_output_tokens").Exists())
	require.Equal(t, 922000, svc.workbenchReplayLimit(params, input).tokens)

	// An admitted run from the old version keeps its captured request limit.
	run.Limits.MaxOutputTokens = 8192
	params.OutputContextReserve = 0
	input, err = svc.replayTestInput(t, replay, *run, params, nil)
	require.NoError(t, err)
	_, body, err = buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.EqualValues(t, 8192, gjson.GetBytes(body, "max_output_tokens").Int())
}
