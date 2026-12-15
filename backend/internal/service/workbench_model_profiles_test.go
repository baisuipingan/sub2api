package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestWorkbenchGPT63AstraOfficialProfile(t *testing.T) {
	profiles := workbenchBuiltinProfiles()
	const id = "gpt-6.3-astra"
	profile := workbenchModelProfile(id, profiles)
	require.NotNil(t, profile)
	require.True(t, *profile.Model.Input.Audio)
	require.False(t, *profile.Model.Input.Video)
	require.False(t, *workbenchModelProfile("gpt-6.2-astra", profiles).Model.Input.Audio)

	for _, protocol := range []workbenchProtocol{workbenchProtocolResponses, workbenchProtocolChatCompletions} {
		model, match := workbenchChatModelInfo(WorkbenchAgentModel{ID: id}, workbenchModelRoute{protocol: protocol}, profiles)
		require.Equal(t, "public", match)
		require.Equal(t, 1050000, *model.ContextWindow)
		require.Equal(t, 922000, *model.MaxInputTokens)
		require.Equal(t, 128000, *model.MaxOutputTokens)
		require.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, model.ReasoningEfforts)
		require.True(t, model.SupportsVision)
		require.True(t, model.SupportsTools)
	}
	require.Nil(t, workbenchModelProfile(id+"-custom", profiles))
}

func TestWorkbenchDeepSeekV41FlashUsesOfficialFlashProfile(t *testing.T) {
	profiles := workbenchBuiltinProfiles()
	for _, id := range []string{"deepseek-flash", "deepseek-v4.1-flash-1214", "deepseek-v4.1-flash", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp"} {
		model, match := workbenchChatModelInfo(WorkbenchAgentModel{ID: id}, workbenchModelRoute{protocol: workbenchProtocolResponses}, profiles)
		require.Equal(t, "public", match, id)
		require.Equal(t, "deepseek-flash", model.profileModel)
		require.Equal(t, id, model.ID, "matching a profile must preserve the configured route")
		require.Equal(t, 1048576, *model.ContextWindow)
		require.Nil(t, model.MaxInputTokens)
		require.Equal(t, 393216, *model.MaxOutputTokens)
		require.Equal(t, []string{"none", "low", "high", "max"}, model.ReasoningEfforts)
		require.True(t, model.SupportsTools)
		require.True(t, model.SupportsVision)
		require.True(t, model.replayToolReasoning)
	}
	require.Nil(t, workbenchModelProfile("deepseek-v4.1-flash-custom", profiles))
}

func TestWorkbenchChatCatalogUsesSavedAgentSelection(t *testing.T) {
	const preferred = "gpt-6.1-sol"
	settings := &workbenchSettingsStub{values: map[string]string{"workbench_chat_enabled": "true"}}
	svc, _ := officeBridgeFixture(http.NotFoundHandler())
	svc.settings = NewSettingService(settings, nil)
	svc.groups = NewGroupService(&workbenchGroupStub{group: &Group{
		ID: 12, Status: StatusActive, Platform: PlatformComposite, SubscriptionType: SubscriptionTypeStandard,
	}}, nil)
	accounts := &workbenchFixtureModelAccounts{accounts: []Account{
		workbenchFixtureModelAccount(PlatformOpenAI, map[string]any{
			"deepseek-asr": "deepseek-asr", "deepseek-tts": "deepseek-tts", "deepseek-ocr": "deepseek-ocr",
			"deepseek-fetch": "deepseek-fetch", "deepseek-search": "deepseek-search", "gpt-image-2": "gpt-image-2",
			"deepseek-search-assistant": preferred, "deepseek-v4.1-flash": "deepseek-v4.1-flash", preferred: preferred,
		}),
	}}
	svc.catalog = NewWorkbenchChatModelCatalog(accounts, compositeRouteRepoStub{}, nil)
	for _, tc := range []struct {
		name, config, expectedDefault string
		models, efforts               []string
	}{
		{
			name: "saved order and defaults",
			config: `{"chat_enabled":true,"browser_native_enabled":true,"agent_group_id":12,"default_model_id":"deepseek-v4.1-flash",
				"models":[{"id":"gpt-6.1-sol","default_reasoning":"high"},{"id":"deepseek-v4.1-flash","default_reasoning":"low"}]}`,
			expectedDefault: "deepseek-v4.1-flash",
			models:          []string{preferred, "deepseek-v4.1-flash"}, efforts: []string{"high", "low"},
		},
		{
			name: "lost route and incompatible reasoning",
			config: `{"chat_enabled":true,"browser_native_enabled":true,"agent_group_id":12,"default_model_id":"not-routed",
				"models":[{"id":"not-routed"},{"id":"gpt-6.1-sol","default_reasoning":"minimal"}]}`,
			models: []string{preferred}, efforts: []string{""},
		},
		{
			name:   "empty selection does not expose all group models",
			config: `{"chat_enabled":true,"browser_native_enabled":true,"agent_group_id":12,"models":[]}`,
			models: []string{}, efforts: []string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings.values[SettingKeyWorkbenchConfig] = tc.config
			catalog, err := svc.ChatModels(context.Background())
			require.NoError(t, err)
			ids := make([]string, 0, len(catalog.Models))
			efforts := make([]string, 0, len(catalog.Models))
			for _, model := range catalog.Models {
				ids = append(ids, model.ID)
				efforts = append(efforts, model.DefaultReasoningEffort)
			}
			require.Equal(t, tc.models, ids)
			require.Equal(t, tc.efforts, efforts)
			require.Equal(t, tc.expectedDefault, catalog.DefaultModel)
		})
	}
}

func TestWorkbenchAdminModelOptionsUseGroupRoutesBeforeEnablingChat(t *testing.T) {
	ctx := context.Background()
	group := &Group{ID: 12, Status: StatusActive, Platform: PlatformOpenAI, SubscriptionType: SubscriptionTypeStandard}
	svc := &OfficeAgentService{
		groups: NewGroupService(&workbenchGroupStub{group: group}, nil),
		catalog: NewWorkbenchChatModelCatalog(&workbenchFixtureModelAccounts{accounts: []Account{
			workbenchFixtureModelAccount(PlatformOpenAI, map[string]any{
				"my-chat-alias": "gpt-6.1-sol", "gpt-image-2": "gpt-image-2", "another-model": "another-model",
			}),
		}}, nil, nil),
	}
	models, err := svc.AdminChatModelOptions(ctx, group.ID)
	require.NoError(t, err)
	require.Len(t, models, 2)
	require.Equal(t, "another-model", models[0].ID)
	require.Equal(t, "my-chat-alias", models[1].ID)
	require.Equal(t, "my-chat-alias", models[1].DisplayName)
	require.Equal(t, "gpt-6.1-sol", models[1].profileModel)
	require.Equal(t, "gpt-6.1-sol", models[1].ProfileID)
	require.Equal(t, "upstream", models[1].ProfileMatch)
	require.Contains(t, models[1].ReasoningEfforts, "high")
	require.True(t, models[1].SupportsTools)

	_, err = svc.AdminChatModelOptions(ctx, group.ID+1)
	require.ErrorIs(t, err, ErrWorkbenchInvalid)
	group.SubscriptionType = SubscriptionTypeSubscription
	_, err = svc.AdminChatModelOptions(ctx, group.ID)
	require.ErrorIs(t, err, ErrWorkbenchInvalid)
}

func TestWorkbenchOfficialProfileBindingAndRestrictionsReachRunBudget(t *testing.T) {
	ctx := context.Background()
	const publicID = "my-chat-alias"
	settings := NewSettingService(&workbenchSettingsStub{values: map[string]string{}}, nil)
	group := &Group{ID: 7, Status: StatusActive, Platform: PlatformOpenAI, SubscriptionType: SubscriptionTypeStandard}
	agent, _ := officeBridgeFixture(http.NotFoundHandler())
	agent.settings = settings
	agent.groups = NewGroupService(&workbenchGroupStub{group: group}, nil)
	agent.catalog = &workbenchCatalogStub{models: []string{publicID, "gpt-6.2-sol"}}
	agent.workbenchKey = func(context.Context, int64, *Group) (int64, error) { return 5, nil }
	admin := NewWorkbenchAdminService(settings, agent, nil)
	profiles, err := admin.ModelProfiles(ctx)
	require.NoError(t, err)
	require.Zero(t, profiles.DeploymentMaxOutputTokens)
	require.Equal(t, config.OfficeAgentMaxOutputTokens, profiles.DeploymentMaxOutputTokensMax)
	var official WorkbenchAdminModelProfile
	for _, candidate := range profiles.Profiles {
		if candidate.ID == "gpt-6.2-sol" {
			official = candidate
			break
		}
	}
	require.NotEmpty(t, official.SourceURL)
	require.Equal(t, 128000, *official.OfficialMaxOutputTokens)
	require.Contains(t, official.ReasoningEffortsByProtocol[workbenchProtocolResponses], "high")

	reasoning := []string{"high"}
	disabled := false
	cfg := WorkbenchConfig{ChatEnabled: true, BrowserNativeEnabled: true, AgentGroupID: group.ID, DefaultModelID: publicID,
		Models: []WorkbenchAgentModel{{ID: publicID, ProfileID: official.ID, DisplayName: "Office chat",
			DefaultReasoning: "high", DefaultMaxOutputTokens: 128000,
			ProfileOverrides: &WorkbenchProfileOverrides{
				MaxOutputTokens: workbenchProfileTokenLimit(6000), MaxInputTokens: workbenchProfileTokenLimit(50000),
				SupportsTools: &disabled, SupportsVision: &disabled, ReasoningEfforts: &reasoning,
			}}}}
	_, err = admin.UpdateConfig(ctx, cfg)
	require.NoError(t, err)
	saved, err := admin.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, cfg.Models, saved.Models)

	catalog, err := agent.ChatModels(ctx)
	require.NoError(t, err)
	require.Len(t, catalog.Models, 1)
	model := catalog.Models[0]
	require.Equal(t, publicID, model.ID)
	require.Equal(t, "Office chat", model.DisplayName)
	require.Equal(t, []string{"high"}, model.ReasoningEfforts)
	require.False(t, model.SupportsTools)
	require.False(t, model.SupportsVision)
	require.Equal(t, 6000, model.DefaultMaxOutputTokens)
	data, err := json.Marshal(model)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(data, "profile_id").Exists())
	for protocol, capPath := range map[workbenchProtocol]string{
		workbenchProtocolResponses: "max_output_tokens", workbenchProtocolChatCompletions: "max_tokens",
		workbenchProtocolAnthropic: "max_tokens", workbenchProtocolGemini: "generationConfig.maxOutputTokens",
	} {
		_, request, err := buildWorkbenchNativeRequest(workbenchNativeRequest{
			Protocol: protocol, Model: publicID, History: []workbenchNativeMessage{{Role: "user", Text: "Hi"}},
			MaxOutputTokens: model.DefaultMaxOutputTokens,
		})
		require.NoError(t, err)
		require.EqualValues(t, 6000, gjson.GetBytes(request, capPath).Int(), protocol)
	}
}

func TestWorkbenchRejectsInvalidProfileRestrictions(t *testing.T) {
	profiles := workbenchBuiltinProfiles()
	contextWindow := workbenchProfileTokenLimit(2048)
	maxOutput := workbenchProfileTokenLimit(128001)
	enable := true
	reasoning := []string{"max", "max"}
	cases := []WorkbenchAgentModel{
		{ID: "gpt-6.2-sol", ProfileID: "gpt-6.2-astra"},
		{ID: "unknown-alias", ProfileID: "missing-profile"},
		{ID: "unknown-alias", ProfileOverrides: &WorkbenchProfileOverrides{MaxOutputTokens: maxOutput}},
		{ID: "gpt-6.2-sol", ProfileOverrides: &WorkbenchProfileOverrides{MaxOutputTokens: maxOutput}},
		{ID: "gpt-6.2-sol", ProfileOverrides: &WorkbenchProfileOverrides{ContextWindow: contextWindow}},
		{ID: "gpt-6.2-sol", ProfileOverrides: &WorkbenchProfileOverrides{SupportsTools: &enable}},
		{ID: "gpt-6.2-sol", ProfileOverrides: &WorkbenchProfileOverrides{ReasoningEfforts: &reasoning}},
	}
	for _, model := range cases {
		require.ErrorIs(t, validateWorkbenchProfileConfig(model, workbenchModelRoute{}, true, profiles, 8192), ErrWorkbenchProfileInvalid, "%+v", model)
	}
	empty := []string{}
	configured := WorkbenchAgentModel{ID: "gpt-6.2-sol", DefaultMaxOutputTokens: 1024,
		ProfileOverrides: &WorkbenchProfileOverrides{ContextWindow: contextWindow, ReasoningEfforts: &empty}}
	require.NoError(t, validateWorkbenchProfileConfig(configured, workbenchModelRoute{}, true, profiles, 8192))
	model, _ := workbenchChatModelInfo(configured, workbenchModelRoute{}, profiles)
	require.Empty(t, model.ReasoningEfforts)
}

func TestWorkbenchProviderOutputIsProtocolAware(t *testing.T) {
	for _, test := range []struct {
		name, model, field string
		protocol           workbenchProtocol
		want               int
	}{
		{"Responses", "gpt-6.2-sol", "max_output_tokens", workbenchProtocolResponses, 0},
		{"Chat Completions", "gpt-6.2-sol", "max_tokens", workbenchProtocolChatCompletions, 0},
		{"Gemini", "gemini-4-carbon", "generationConfig.maxOutputTokens", workbenchProtocolGemini, 0},
		{"Anthropic", "claude-sonnet-4-6", "max_tokens", workbenchProtocolAnthropic, 16384},
		{"Anthropic without profile", "unknown-claude", "max_tokens", workbenchProtocolAnthropic, 8192},
	} {
		t.Run(test.name, func(t *testing.T) {
			selection := WorkbenchAgentModel{ID: test.model}
			model, _ := workbenchChatModelInfo(selection, workbenchModelRoute{protocol: test.protocol}, workbenchBuiltinProfiles())
			limit := model.requestOutputLimit(0, selection)
			require.Equal(t, test.want, limit)
			_, body, err := buildWorkbenchNativeRequest(workbenchNativeRequest{
				Protocol: test.protocol, Model: test.model, MaxOutputTokens: limit,
				History: []workbenchNativeMessage{{Role: "user", Text: "Hello"}},
			})
			require.NoError(t, err)
			value := gjson.GetBytes(body, test.field)
			require.Equal(t, test.want > 0, value.Exists())
			require.EqualValues(t, test.want, value.Int())
		})
	}
}

func TestWorkbenchGeminiReasoningRestrictionUsesProviderDefault(t *testing.T) {
	levels := []string{"low"}
	model, _ := workbenchChatModelInfo(
		WorkbenchAgentModel{ID: "gemini-4-carbon", ProfileOverrides: &WorkbenchProfileOverrides{ReasoningEfforts: &levels}},
		workbenchModelRoute{protocol: workbenchProtocolGemini}, workbenchBuiltinProfiles(),
	)
	require.Equal(t, levels, model.ReasoningEfforts)
	input := workbenchNativeRequest{Protocol: model.Protocol, Model: model.ID,
		History: []workbenchNativeMessage{{Role: "user", Text: "Hi"}},
	}
	_, body, err := buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.Equal(t, "MEDIUM", gjson.GetBytes(body, "generationConfig.thinkingConfig.thinkingLevel").String())
	input.UseProviderDefaultReasoning = model.useProviderReasoning
	_, body, err = buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(body, "generationConfig.thinkingConfig.thinkingLevel").Exists())
	input.ReasoningEffort = "low"
	_, body, err = buildWorkbenchNativeRequest(input)
	require.NoError(t, err)
	require.Equal(t, "LOW", gjson.GetBytes(body, "generationConfig.thinkingConfig.thinkingLevel").String())
}

func TestWorkbenchGeminiCatalogDefaultMatchesNativeRequest(t *testing.T) {
	const carbon = "gemini-4-carbon"
	const carbonAlias = "carbon-office"
	const carbonTier = "gemini-4-carbon-low"
	const responsesAlias = "carbon-responses"
	svc, _ := officeBridgeFixture(http.NotFoundHandler())
	svc.settings = NewSettingService(&workbenchSettingsStub{values: map[string]string{
		"workbench_chat_enabled": "true",
		SettingKeyWorkbenchConfig: `{"chat_enabled":true,"browser_native_enabled":true,"agent_group_id":12,"models":[
			{"id":"gemini-4-carbon"},{"id":"carbon-office","default_reasoning":"low"},
			{"id":"gemini-4-carbon-low"},{"id":"carbon-responses"}]}`,
		"workbench_model_profiles_v1": `{"carbon-office":{"profile_id":"gemini-4-carbon"},"carbon-responses":{"profile_id":"gemini-4-carbon"}}`,
	}}, nil)
	svc.groups = NewGroupService(&workbenchGroupStub{group: &Group{
		ID: 12, Status: StatusActive, Platform: PlatformComposite, SubscriptionType: SubscriptionTypeStandard,
	}}, nil)
	accounts := &workbenchFixtureModelAccounts{accounts: []Account{
		workbenchFixtureModelAccount(PlatformGemini, map[string]any{carbon: carbon, carbonTier: carbonTier}),
		workbenchFixtureModelAccount(PlatformOpenAI, map[string]any{"openai-target": "openai-target"}),
	}}
	routes := compositeRouteRepoStub{routes: []CompositeModelRoute{
		{ID: 1, GroupID: 12, Enabled: true, MatchType: CompositeRouteMatchExact, PublicModel: carbonAlias, Endpoint: CompositeRouteEndpointGemini, TargetPlatform: PlatformGemini, UpstreamModel: carbon},
		{ID: 2, GroupID: 12, Enabled: true, MatchType: CompositeRouteMatchExact, PublicModel: responsesAlias, Endpoint: CompositeRouteEndpointResponses, TargetPlatform: PlatformOpenAI, UpstreamModel: "openai-target"},
	}}
	svc.catalog = NewWorkbenchChatModelCatalog(accounts, routes, nil)
	catalog, err := svc.ChatModels(context.Background())
	require.NoError(t, err)
	models := make(map[string]WorkbenchChatModel, len(catalog.Models))
	for _, item := range catalog.Models {
		models[item.ID] = item
	}
	for _, id := range []string{carbon, carbonAlias} {
		model := models[id]
		expectedEffort := "medium"
		if id == carbonAlias {
			expectedEffort = "low"
		}
		require.Equal(t, workbenchProtocolGemini, model.Protocol)
		require.Equal(t, []string{"low", "medium", "high"}, model.ReasoningEfforts)
		require.Equal(t, expectedEffort, model.DefaultReasoningEffort)
		catalog, err := json.Marshal(model)
		require.NoError(t, err)
		require.Equal(t, expectedEffort, gjson.GetBytes(catalog, "default_reasoning_effort").String())
		request := workbenchNativeRequest{Protocol: model.Protocol, Model: model.ID, ProfileModel: model.profileModel, ReasoningEffort: model.DefaultReasoningEffort,
			History: []workbenchNativeMessage{{Role: "user", Text: "Hello"}}}
		_, payload, err := buildWorkbenchNativeRequest(request)
		require.NoError(t, err)
		require.Equal(t, strings.ToUpper(expectedEffort), gjson.GetBytes(payload, "generationConfig.thinkingConfig.thinkingLevel").String())
		request.ReasoningEffort = "high"
		_, payload, err = buildWorkbenchNativeRequest(request)
		require.NoError(t, err)
		require.Equal(t, "HIGH", gjson.GetBytes(payload, "generationConfig.thinkingConfig.thinkingLevel").String())
	}
	require.Equal(t, workbenchProtocolGemini, models[carbonTier].Protocol)
	require.Empty(t, models[carbonTier].ReasoningEfforts)
	require.Equal(t, workbenchProtocolResponses, models[responsesAlias].Protocol)
	require.Empty(t, models[responsesAlias].ReasoningEfforts)
	for _, id := range []string{carbonTier, responsesAlias} {
		catalog, err := json.Marshal(models[id])
		require.NoError(t, err)
		require.False(t, gjson.GetBytes(catalog, "default_reasoning_effort").Exists())
	}
}

func TestWorkbenchDeepSeekReasoningAndToolsReachRawGateway(t *testing.T) {
	const model = "deepseek-v4.1-flash"
	const searchTool = `[{"type":"function","function":{"name":"web_search","parameters":{"type":"object"}}}]`
	const question = `{"role":"user","content":"请搜索资料"}`
	const toolHistory = `,{"role":"assistant","content":"","reasoning_content":"需查证","tool_calls":[{"id":"search-1","type":"function","function":{"name":"web_search","arguments":"{}"}}]},{"role":"tool","tool_call_id":"search-1","content":"结果"}`
	for _, effort := range []string{"none", "high"} {
		t.Run(effort, func(t *testing.T) {
			history := question
			if effort == "high" {
				history += toolHistory
			}
			body := []byte(`{"model":"` + model + `","reasoning_effort":"` + effort + `","messages":[` + history + `],"tools":` + searchTool + `,"max_tokens":1024}`)
			run := OfficeRun{Model: model, Mode: "chat", SearchEnabled: true, Limits: OfficeRunLimits{MaxOutputTokens: 1024}}
			if effort == "high" {
				_, err := normalizeOfficeModelRequest(body, run)
				require.ErrorIs(t, err, ErrOfficeInvalid, "old runs cannot pass back reasoning")
			}
			run.Parameters = json.RawMessage(`{"replay_tool_reasoning":true}`)
			payload, err := normalizeOfficeModelRequest(body, run)
			require.NoError(t, err)
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"fixture","choices":[{"message":{"role":"assistant","content":"已找到资料"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":6}}`)),
			}}
			svc := &OpenAIGatewayService{cfg: deepSeekChatFallbackTestConfig(), httpUpstream: upstream}
			account := &Account{ID: 1, Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey, Concurrency: 1,
				Credentials: map[string]any{"api_key": "fixture-key", "base_url": DefaultOpenCodeGoBaseURL}}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(payload))
			_, err = svc.forwardAsRawChatCompletions(context.Background(), c, account, payload, "")
			require.NoError(t, err)
			require.Equal(t, model, gjson.GetBytes(upstream.lastBody, "model").String())
			require.Equal(t, effort, gjson.GetBytes(upstream.lastBody, "reasoning_effort").String())
			require.Equal(t, "web_search", gjson.GetBytes(upstream.lastBody, "tools.0.function.name").String())
			if effort == "high" {
				require.Equal(t, "需查证", gjson.GetBytes(upstream.lastBody, "messages.1.reasoning_content").String())
			}
		})
	}
}

type workbenchFixtureModelAccounts struct {
	AccountRepository
	accounts     []Account
	err          error
	queriedGroup int64
}

func (r *workbenchFixtureModelAccounts) ListModelAvailabilityCandidates(_ context.Context, group *int64, platforms []string, includeGrouped bool) ([]Account, error) {
	if group != nil {
		r.queriedGroup = *group
	}
	if includeGrouped {
		return nil, errors.New("catalog must remain group scoped")
	}
	return r.accounts, r.err
}
func workbenchFixtureModelAccount(platform string, mapping map[string]any) Account {
	return Account{Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"model_mapping": mapping}}
}
