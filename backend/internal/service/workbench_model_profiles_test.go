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

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestWorkbenchDeepSeekV41FlashUsesOfficialFlashProfile(t *testing.T) {
	profiles := workbenchBuiltinProfiles()
	const publicID = "deepseek-v4.1-flash"
	profile := workbenchModelProfile(publicID, profiles)
	require.NotNil(t, profile)
	require.Equal(t, "deepseek-flash", profile.ID)
	require.Equal(t, []string{"none", "low", "high", "max"}, profile.OfficialReasoningLevels)
	require.True(t, *profile.Model.SupportsToolCall)
	require.Nil(t, workbenchModelProfile(publicID+"-custom", profiles))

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
			config: `{"chat_enabled":true,"agent_group_id":12,"default_model_id":"deepseek-v4.1-flash",
				"models":[{"id":"gpt-6.1-sol","default_reasoning":"high"},{"id":"deepseek-v4.1-flash","default_reasoning":"low"}]}`,
			expectedDefault: "deepseek-v4.1-flash",
			models:          []string{preferred, "deepseek-v4.1-flash"}, efforts: []string{"high", "low"},
		},
		{
			name: "lost route and incompatible reasoning",
			config: `{"chat_enabled":true,"agent_group_id":12,"default_model_id":"not-routed",
				"models":[{"id":"not-routed"},{"id":"gpt-6.1-sol","default_reasoning":"minimal"}]}`,
			models: []string{preferred}, efforts: []string{""},
		},
		{
			name:   "empty selection does not expose all group models",
			config: `{"chat_enabled":true,"agent_group_id":12,"models":[]}`,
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
	require.Equal(t, "gpt-6.1-sol", models[1].profileModel)
	require.Contains(t, models[1].ReasoningEfforts, "high")
	require.True(t, models[1].SupportsTools)

	_, err = svc.AdminChatModelOptions(ctx, group.ID+1)
	require.ErrorIs(t, err, ErrWorkbenchInvalid)
	group.SubscriptionType = SubscriptionTypeSubscription
	_, err = svc.AdminChatModelOptions(ctx, group.ID)
	require.ErrorIs(t, err, ErrWorkbenchInvalid)
}

func TestWorkbenchGeminiCatalogDefaultMatchesNativeRequest(t *testing.T) {
	const carbon = "gemini-4-carbon"
	const carbonAlias = "carbon-office"
	const carbonTier = "gemini-4-carbon-low"
	const responsesAlias = "carbon-responses"
	svc, _ := officeBridgeFixture(http.NotFoundHandler())
	svc.settings = NewSettingService(&workbenchSettingsStub{values: map[string]string{
		"workbench_chat_enabled": "true",
		SettingKeyWorkbenchConfig: `{"chat_enabled":true,"agent_group_id":12,"models":[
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
