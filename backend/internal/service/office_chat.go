package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/google/uuid"
)

type WorkbenchChatStatus struct {
	OfficeFileExtensions  []string              `json:"office_file_extensions,omitempty"`
	BrowserDriven         bool                  `json:"-"`
	BrowserNativeEnabled  bool                  `json:"browser_native_enabled"`
	AgentGroupID          int64                 `json:"agent_group_id,omitempty"`
	Enabled               bool                  `json:"-"`
	OfficeEnabled         bool                  `json:"office_enabled"`
	SearchAllowed         bool                  `json:"search_allowed"`
	SearchEnabled         bool                  `json:"search_enabled"`
	SearchPricePer1000USD float64               `json:"search_price_per_1000_usd,omitempty"`
	ImageEnabled          bool                  `json:"image_enabled"`
	DefaultImageModel     string                `json:"default_image_model,omitempty"`
	ImageModels           []WorkbenchImageModel `json:"image_models,omitempty"`
	FilesEnabled          bool                  `json:"files_enabled"`
	UploadsEnabled        bool                  `json:"uploads_enabled"`
	MaxFileBytes          int64                 `json:"max_file_bytes"`
	MaxFiles              int                   `json:"max_files"`
	BrowserRunLimitMode   string                `json:"browser_run_limit_mode,omitempty"`
	BrowserMaxModelCalls  int                   `json:"browser_max_model_calls,omitempty"`
	BrowserMaxToolCalls   int                   `json:"browser_max_tool_calls,omitempty"`
}
type WorkbenchChatModel struct {
	Protocol                   workbenchProtocol `json:"protocol,omitempty"`
	NativeResponsesProvider    string            `json:"native_responses_provider,omitempty"`
	ID                         string            `json:"id"`
	DisplayName                string            `json:"display_name"`
	SupportsTools              bool              `json:"supports_tools"`
	SupportsVision             bool              `json:"supports_vision"`
	ReasoningEfforts           []string          `json:"reasoning_efforts"`
	DefaultReasoningEffort     string            `json:"default_reasoning_effort,omitempty"`
	ContextWindow              *int              `json:"context_window,omitempty"`
	MaxInputTokens             *int              `json:"max_input_tokens,omitempty"`
	MaxOutputTokens            *int              `json:"max_output_tokens,omitempty"`
	DefaultMaxOutputTokens     int               `json:"default_max_output_tokens,omitempty"`
	profileModel               string
	profileDefaultOutputTokens int
	replayToolReasoning        bool
	nativeResponses            bool
	useProviderReasoning       bool
}

type WorkbenchAdminChatModel struct {
	WorkbenchChatModel
	ProfileID    string `json:"profile_id,omitempty"`
	ProfileMatch string `json:"profile_match,omitempty"`
}

type WorkbenchChatModelCatalog struct {
	Models               []WorkbenchChatModel `json:"models"`
	DefaultModel         string               `json:"default_model,omitempty"`
	agentGroup           *Group
	agentConfigRevision  string
	profileCatalogDigest string
}

func (s *OfficeAgentService) BindResourcePin(pin func(context.Context, int64, string) error) {
	s.pinInputs = pin
}

// LegacyExecutionEnabled keeps persisted server-side runs readable while the
// configured HaHaCode workbench uses the browser-native execution path.
func (s *OfficeAgentService) LegacyExecutionEnabled(context.Context) bool {
	return s.settings == nil && s.Enabled()
}

func (s *OfficeAgentService) ChatStatus(ctx context.Context) (WorkbenchChatStatus, error) {
	result := WorkbenchChatStatus{MaxFileBytes: 24 << 20, MaxFiles: 8}
	if s.settings == nil {
		return result, nil
	}
	cfg, e := s.settings.GetWorkbenchConfig(ctx)
	if e != nil {
		return result, e
	}
	result.BrowserNativeEnabled = cfg.ChatEnabled && cfg.BrowserNativeEnabled && cfg.AgentGroupID > 0
	result.Enabled = false
	result.BrowserRunLimitMode = cfg.browserRunLimitMode()
	result.BrowserMaxModelCalls, result.BrowserMaxToolCalls = cfg.browserRunLimits()
	if result.BrowserNativeEnabled {
		result.AgentGroupID = cfg.AgentGroupID
	}
	result.BrowserDriven = result.Enabled
	result.OfficeEnabled = (result.Enabled || result.BrowserNativeEnabled) && cfg.OfficeEnabled
	if result.OfficeEnabled {
		if result.BrowserNativeEnabled {
			result.OfficeFileExtensions = []string{".docx", ".xlsx", ".pptx", ".zip", ".md", ".txt", ".csv", ".json", ".png", ".jpg", ".jpeg", ".html", ".htm"}
		} else {
			result.OfficeFileExtensions = []string{".docx", ".md", ".txt", ".csv", ".json", ".py", ".drawio", ".html", ".htm"}
			if s.remoteOfficeConfigured(ctx) {
				result.OfficeFileExtensions = append(result.OfficeFileExtensions, ".xlsx", ".pptx", ".zip")
			}
		}
	}
	result.SearchAllowed = (result.Enabled || result.BrowserNativeEnabled) && cfg.SearchEnabled
	if result.SearchAllowed {
		if s.search != nil {
			search, err := s.search.Status(ctx)
			if err == nil && search.Ready {
				result.SearchEnabled = true
				result.SearchPricePer1000USD = search.PriceUSD * 1000
			}
		}
	}
	result.FilesEnabled = cfg.FilesEnabled
	if result.BrowserNativeEnabled && cfg.ImageEnabled && len(cfg.ImageModels) > 0 {
		if group, groupErr := s.workbenchAgentGroup(ctx, cfg.AgentGroupID); groupErr == nil && GroupAllowsImageGeneration(group) {
			if routes, routeErr := s.workbenchImageRoutes(ctx, group); routeErr == nil {
				profiles := workbenchBuiltinImageProfiles()
				available := make([]WorkbenchImageModel, 0, len(cfg.ImageModels))
				for _, item := range cfg.ImageModels {
					if _, routable := routes[item.ID]; !routable || !isWorkbenchImageModelID(item.ID) {
						continue
					}
					resolved, _, _ := resolveWorkbenchImageModel(item, profiles)
					available = append(available, resolved)
				}
				if len(available) > 0 {
					result.ImageEnabled = true
					result.ImageModels = available
					result.DefaultImageModel = cfg.DefaultImageModelID
					if result.DefaultImageModel == "" || !slices.ContainsFunc(available, func(m WorkbenchImageModel) bool {
						return m.ID == result.DefaultImageModel
					}) {
						result.DefaultImageModel = available[0].ID
					}
				}
			}
		}
	}
	if cfg.FilesEnabled && s.resources != nil {
		_, err := s.resources.settings.PrivateOfficeStorageConfig(ctx)
		result.UploadsEnabled = err == nil
	}
	return result, nil
}
func (s *OfficeAgentService) ChatModels(ctx context.Context) (*WorkbenchChatModelCatalog, error) {
	if s.settings == nil {
		return nil, ErrOfficeDisabled
	}
	cfg, rawCatalog, err := s.settings.readWorkbenchPolicy(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.ChatEnabled || !cfg.BrowserNativeEnabled || cfg.AgentGroupID <= 0 {
		return nil, ErrOfficeDisabled
	}
	g, err := s.workbenchAgentGroup(ctx, cfg.AgentGroupID)
	if err != nil {
		return nil, err
	}
	catalog := s.settings.cachedWorkbenchProfileCatalog(rawCatalog)
	result := &WorkbenchChatModelCatalog{
		Models:               make([]WorkbenchChatModel, 0, len(cfg.Models)),
		agentGroup:           g,
		agentConfigRevision:  cfg.revision,
		profileCatalogDigest: catalog.digest,
	}
	if len(cfg.Models) == 0 {
		return result, nil
	}
	routes, err := s.workbenchChatRoutes(ctx, g)
	if err != nil {
		return nil, err
	}
	outputLimit := cfg.browserOutputLimit(s.cfg.MaxOutputTokens)
	for _, agentModel := range cfg.Models {
		id := agentModel.ID
		route, routable := routes[id]
		if !routable || !isWorkbenchChatModelID(id) {
			continue
		}
		m, _ := workbenchChatModelInfo(agentModel, route, catalog.profiles)
		if slices.Contains(m.ReasoningEfforts, agentModel.DefaultReasoning) {
			m.DefaultReasoningEffort = agentModel.DefaultReasoning
		} else if m.Protocol == workbenchProtocolGemini {
			effort := workbenchGeminiDefaultReasoningEffort(m.profileModel)
			if effort != "" && slices.Contains(m.ReasoningEfforts, effort) {
				m.DefaultReasoningEffort = effort
			}
		}
		m.DefaultMaxOutputTokens = m.requestOutputLimit(outputLimit, agentModel)
		m.cloneLimits()
		result.Models = append(result.Models, m)
		if id == cfg.DefaultModelID {
			result.DefaultModel = id
		}
	}
	return result, nil
}

func (s *OfficeAgentService) AdminChatModelOptions(ctx context.Context, groupID int64) ([]WorkbenchAdminChatModel, error) {
	routes, err := s.adminWorkbenchModelRoutes(ctx, groupID)
	if err != nil {
		return nil, err
	}
	var cfg *WorkbenchConfig
	catalog := workbenchProfileCatalog{profiles: workbenchBuiltinProfiles()}
	if s.settings != nil {
		cfg, catalog, err = s.settings.workbenchPolicy(ctx)
		if err != nil {
			return nil, err
		}
	}
	maxOutput := cfg.browserOutputLimit(s.cfg.MaxOutputTokens)
	ids := make([]string, 0, len(routes))
	for id := range routes {
		if isWorkbenchChatModelID(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	models := make([]WorkbenchAdminChatModel, 0, len(ids))
	for _, id := range ids {
		model, match := workbenchChatModelInfo(WorkbenchAgentModel{ID: id}, routes[id], catalog.profiles)
		model.DefaultMaxOutputTokens = model.requestOutputLimit(maxOutput, WorkbenchAgentModel{})
		models = append(models, WorkbenchAdminChatModel{
			WorkbenchChatModel: model, ProfileID: model.profileModel, ProfileMatch: match,
		})
	}
	return models, nil
}

func (s *OfficeAgentService) adminWorkbenchModelRoutes(ctx context.Context, groupID int64) (map[string]workbenchModelRoute, error) {
	_, routes, err := s.adminWorkbenchGroupAndRoutes(ctx, groupID)
	return routes, err
}

func (s *OfficeAgentService) adminWorkbenchGroupAndRoutes(ctx context.Context, groupID int64) (*Group, map[string]workbenchModelRoute, error) {
	if groupID <= 0 {
		return nil, nil, ErrWorkbenchInvalid
	}
	if s.groups == nil || s.catalog == nil {
		return nil, nil, ErrOfficeDisabled
	}
	group, err := s.groups.GetByID(ctx, groupID)
	if err != nil {
		return nil, nil, err
	}
	if !managedAgentGroupEligible(group, groupID) {
		return nil, nil, ErrWorkbenchInvalid
	}
	routes, err := s.workbenchChatRoutes(ctx, group)
	if err != nil {
		return nil, nil, err
	}
	return group, routes, nil
}

// AdminImageModelOptions 查询指定工作台分组内全部可用的生图模型及官方能力档案。
func (s *OfficeAgentService) AdminImageModelOptions(ctx context.Context, groupID int64) (WorkbenchAdminImageModelOptions, error) {
	group, routes, err := s.adminWorkbenchImageGroupAndRoutes(ctx, groupID)
	if err != nil {
		return WorkbenchAdminImageModelOptions{}, err
	}
	profiles := workbenchBuiltinImageProfiles()
	ids := make([]string, 0, len(routes))
	for id := range routes {
		if isWorkbenchImageModelID(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	models := make([]WorkbenchAdminImageModel, 0, len(ids))
	for _, id := range ids {
		resolved, profileID, match := resolveWorkbenchImageModel(WorkbenchImageModelConfig{ID: id}, profiles)
		models = append(models, WorkbenchAdminImageModel{
			WorkbenchImageModel: resolved,
			ProfileID:           profileID,
			ProfileMatch:        match,
		})
	}
	return WorkbenchAdminImageModelOptions{
		GroupAllowsImageGeneration: GroupAllowsImageGeneration(group),
		Models:                     models,
		Profiles:                   profiles,
	}, nil
}

func (s *OfficeAgentService) workbenchChatRoutes(ctx context.Context, group *Group) (map[string]workbenchModelRoute, error) {
	if catalog, ok := s.catalog.(*workbenchChatModelCatalog); ok {
		return catalog.modelRoutes(ctx, group)
	}
	ids, err := s.catalog.ModelsForGroup(ctx, group)
	if err != nil {
		return nil, err
	}
	routes := make(map[string]workbenchModelRoute, len(ids))
	for _, id := range ids {
		routes[id] = workbenchModelRoute{}
	}
	return routes, nil
}

// workbenchImageRoutes 获取指定分组的原生生图模型可用路由；若 catalog 为测试桩则回退到 ModelsForGroup。
func (s *OfficeAgentService) workbenchImageRoutes(ctx context.Context, group *Group) (map[string]workbenchModelRoute, error) {
	if catalog, ok := s.catalog.(*workbenchChatModelCatalog); ok {
		return catalog.imageRoutes(ctx, group)
	}
	return s.workbenchChatRoutes(ctx, group)
}

func (s *OfficeAgentService) adminWorkbenchImageGroupAndRoutes(ctx context.Context, groupID int64) (*Group, map[string]workbenchModelRoute, error) {
	if groupID <= 0 {
		return nil, nil, ErrWorkbenchInvalid
	}
	if s.groups == nil || s.catalog == nil {
		return nil, nil, ErrOfficeDisabled
	}
	group, err := s.groups.GetByID(ctx, groupID)
	if err != nil {
		return nil, nil, err
	}
	if !managedAgentGroupEligible(group, groupID) {
		return nil, nil, ErrWorkbenchInvalid
	}
	routes, err := s.workbenchImageRoutes(ctx, group)
	if err != nil {
		return nil, nil, err
	}
	return group, routes, nil
}

func isWorkbenchChatModelID(id string) bool {
	return !isOpenAIImageGenerationModel(id) && !isGeminiCompatibleImageModel(id)
}

func workbenchChatModelInfo(selection WorkbenchAgentModel, route workbenchModelRoute, profiles []WorkbenchModelProfile) (WorkbenchChatModel, string) {
	model := WorkbenchChatModel{
		ID: selection.ID, Protocol: route.protocol, DisplayName: selection.ID, ReasoningEfforts: []string{},
		NativeResponsesProvider: route.nativeResponsesProvider, nativeResponses: route.nativeResponses,
	}
	if selection.DisplayName != "" && validWorkbenchLabel(selection.DisplayName, 128) {
		model.DisplayName = selection.DisplayName
	}
	profile, match := resolveWorkbenchModelProfile(selection, route, profiles)
	if profile != nil {
		model.profileModel = profile.ID
		model.profileDefaultOutputTokens = profile.Model.DefaultMaxOutputTokens
		model.ContextWindow = profile.OfficialContextWindow
		model.MaxInputTokens = profile.MaxInputTokens
		model.MaxOutputTokens = profile.OfficialMaxOutputTokens
		model.ReasoningEfforts = workbenchReasoningEfforts(model.Protocol, profile)
		model.SupportsTools = profile.Model.SupportsToolCall != nil && *profile.Model.SupportsToolCall
		model.SupportsVision = profile.Model.Input != nil && profile.Model.Input.Image != nil && *profile.Model.Input.Image
		model.replayToolReasoning = profile.Source == "official_deepseek"
		applyWorkbenchProfileOverrides(&model, selection.ProfileOverrides)
	}
	return model, match
}

func (m *WorkbenchChatModel) cloneLimits() {
	if m.ContextWindow != nil {
		m.ContextWindow = workbenchProfileTokenLimit(*m.ContextWindow)
	}
	if m.MaxInputTokens != nil {
		m.MaxInputTokens = workbenchProfileTokenLimit(*m.MaxInputTokens)
	}
	if m.MaxOutputTokens != nil {
		m.MaxOutputTokens = workbenchProfileTokenLimit(*m.MaxOutputTokens)
	}
}

func (s *OfficeAgentService) loadWorkbenchAgentGroup(ctx context.Context) (*WorkbenchConfig, *Group, error) {
	cfg, err := s.settings.GetWorkbenchConfig(ctx)
	if err != nil {
		return nil, nil, err
	}
	group, err := s.workbenchAgentGroup(ctx, cfg.AgentGroupID)
	if err != nil {
		return nil, nil, err
	}
	return cfg, group, nil
}

func (s *OfficeAgentService) workbenchAgentGroup(ctx context.Context, groupID int64) (*Group, error) {
	if groupID <= 0 || s.groups == nil {
		return nil, ErrOfficeRouteChanged
	}
	group, err := s.groups.GetByID(ctx, groupID)
	if err != nil || !managedAgentGroupEligible(group, groupID) {
		return nil, ErrOfficeRouteChanged
	}
	return group, nil
}

type WorkbenchChatSubmit struct {
	TargetResourceVersionID string   `json:"target_resource_version_id,omitempty"`
	RunID                   string   `json:"run_id"`
	Model                   string   `json:"model"`
	Content                 string   `json:"content"`
	TaskMode                bool     `json:"task_mode"`
	WebSearch               bool     `json:"web_search"`
	SearchPricePer1000USD   float64  `json:"search_price_per_1000_usd,omitempty"`
	ReasoningEffort         string   `json:"reasoning_effort,omitempty"`
	ResourceVersionIDs      []string `json:"resource_version_ids,omitempty"`
	RegenerateRunID         string   `json:"regenerate_run_id,omitempty"`
}

func (s *OfficeAgentService) SubmitChat(ctx context.Context, user int64, conversation string, in WorkbenchChatSubmit) (*OfficeRun, error) {
	status, e := s.ChatStatus(ctx)
	if e != nil {
		return nil, e
	}
	if !status.Enabled {
		return nil, ErrOfficeDisabled
	}
	if in.WebSearch && !status.SearchEnabled {
		return nil, ErrOfficeSearchUnavailable
	}
	if in.WebSearch && in.SearchPricePer1000USD != status.SearchPricePer1000USD {
		return nil, ErrHaHaSearchPriceChanged
	}
	if user <= 0 || uuid.Validate(conversation) != nil || uuid.Validate(in.RunID) != nil || !officeModelID(in.Model) || strings.TrimSpace(in.Content) == "" || len(in.Content) > 32<<10 || !utf8.ValidString(in.Content) || len(in.ResourceVersionIDs) > 8 {
		return nil, ErrOfficeInvalid
	}
	if len(in.ResourceVersionIDs) > 0 && !status.FilesEnabled {
		return nil, ErrOfficeDisabled
	}
	if _, e = s.repo.GetConversation(ctx, user, conversation); e != nil {
		return nil, e
	}
	catalog, e := s.ChatModels(ctx)
	if e != nil {
		return nil, e
	}
	var model *WorkbenchChatModel
	for i := range catalog.Models {
		if catalog.Models[i].ID == in.Model {
			model = &catalog.Models[i]
			break
		}
	}
	if model == nil {
		return nil, ErrOfficeRouteChanged
	}
	if in.WebSearch && !model.SupportsTools {
		return nil, ErrOfficeSearchModelUnsupported
	}
	if in.ReasoningEffort != "" && !slices.Contains(model.ReasoningEfforts, in.ReasoningEffort) {
		return nil, ErrOfficeRouteChanged
	}
	key, e := s.workbenchKey(ctx, user, catalog.agentGroup)
	if e != nil {
		return nil, e
	}
	var boundary int64
	if in.RegenerateRunID != "" {
		repo, e := s.ChatRepository()
		if e != nil {
			return nil, e
		}
		old, question, e := repo.RegenerationSource(ctx, user, conversation, in.RegenerateRunID)
		if e != nil {
			return nil, e
		}
		in.RegenerateRunID = old.ID
		boundary = old.ContextBoundary
		var oldParams struct {
			OutputParent struct {
				VersionID string `json:"version_id"`
			} `json:"output_parent"`
		}
		if json.Unmarshal(old.Parameters, &oldParams) == nil && oldParams.OutputParent.VersionID != "" {
			in.TargetResourceVersionID = oldParams.OutputParent.VersionID
		}
		in.Content, e = officeMessageText(question.Content)
		if e != nil {
			return nil, e
		}
		in.ResourceVersionIDs = nil
		for _, ref := range old.InputResources {
			in.ResourceVersionIDs = append(in.ResourceVersionIDs, ref.VersionID)
		}
	}
	limits := s.workbenchTurnLimits(model.DefaultMaxOutputTokens)
	if model.Protocol == "" {
		model.Protocol = workbenchProtocolChatCompletions
	}
	parameters := map[string]any{
		"supports_vision": model.SupportsVision, "protocol": model.Protocol, "profile_model": model.profileModel,
		"office_tools":        status.OfficeEnabled && status.FilesEnabled && model.SupportsTools,
		"remote_office_tools": s.remoteOfficeConfigured(ctx),
		"history_version":     workbenchReplayHistoryVersion,
	}
	if isWorkbenchGPTResponses(model.Protocol, model.profileModel, in.Model) {
		parameters["agent_loop_version"] = workbenchGPTLoopVersion
	}
	if reserve := model.outputContextReserve(); reserve > 0 {
		parameters["output_context_reserve"] = reserve
	}
	if model.Protocol == workbenchProtocolGemini {
		parameters["constrain_gemini_thinking_budget"] = true
		if model.useProviderReasoning {
			parameters["use_provider_default_reasoning"] = true
		}
	}
	if model.replayToolReasoning {
		parameters["replay_tool_reasoning"] = true
	}
	if model.nativeResponses {
		parameters["native_responses"] = true
	}
	if in.WebSearch && in.SearchPricePer1000USD > 0 {
		parameters["search_price_per_1000_usd"] = in.SearchPricePer1000USD
	}
	effort := in.ReasoningEffort
	if effort == "" {
		effort = model.DefaultReasoningEffort
	}
	if effort != "" {
		parameters["reasoning_effort"] = effort
	}
	if model.ContextWindow != nil {
		parameters["context_window"] = *model.ContextWindow
	}
	if model.MaxInputTokens != nil {
		parameters["max_input_tokens"] = *model.MaxInputTokens
	}
	if in.TargetResourceVersionID != "" {
		if !status.OfficeEnabled || !status.FilesEnabled || !model.SupportsTools || s.resources == nil {
			return nil, ErrOfficeInvalid
		}
		parent, e := s.resources.repo.GetResourceVersion(ctx, user, in.TargetResourceVersionID, true)
		if e != nil {
			return nil, e
		}
		if !workbenchOfficeExtension(parent.Name, s.remoteOfficeConfigured(ctx)) {
			return nil, ErrOfficeInvalid
		}
		parameters["output_parent"] = map[string]string{"resource_id": parent.ID, "version_id": parent.VersionID, "path": "output/" + parent.Name}
		if !slices.Contains(in.ResourceVersionIDs, parent.VersionID) {
			in.ResourceVersionIDs = append(in.ResourceVersionIDs, parent.VersionID)
		}
	}
	params, _ := json.Marshal(parameters)
	encoded, _ := json.Marshal(in)
	refs := []OfficeResourceVersion{}
	if len(in.ResourceVersionIDs) > 0 {
		if s.resources == nil {
			return nil, ErrOfficeDisabled
		}
		refs, e = s.resources.ResolveVersions(ctx, user, in.ResourceVersionIDs)
		if e != nil {
			return nil, e
		}
	}
	artifacts := make([]map[string]string, 0, len(refs))
	for _, ref := range refs {
		resource, e := s.resources.repo.GetResourceVersion(ctx, user, ref.VersionID, true)
		if e != nil {
			return nil, e
		}
		switch {
		case model.SupportsVision && strings.HasPrefix(resource.MIME, "image/"):
		case status.OfficeEnabled && model.SupportsTools && workbenchOfficeExtension(resource.Name, s.remoteOfficeConfigured(ctx)):
		default:
			return nil, ErrOfficeResourceType
		}
		attachment := map[string]string{"resource_id": ref.ResourceID, "version_id": ref.VersionID, "id": ref.ResourceID, "name": resource.Name, "mime": resource.MIME}
		if strings.HasPrefix(resource.MIME, "image/") && strings.HasPrefix(resource.PreviewMIME, "image/") && resource.PreviewKey != "" && resource.PreviewSHA256 != "" {
			attachment["model_image_preview_sha256"] = resource.PreviewSHA256
		}
		artifacts = append(artifacts, attachment)
	}
	content, _ := json.Marshal(map[string]any{"text": in.Content, "artifacts": artifacts})
	run, _, e := s.repo.AdmitRun(ctx, OfficeRunAdmission{
		BrowserDriven: true, UserID: user, ConversationID: conversation, RunID: in.RunID,
		IdempotencyKey: in.RunID, RequestHash: officeDigest(encoded), APIKeyID: key, GroupID: catalog.agentGroup.ID,
		Model: in.Model, UserContent: content, InputResources: refs, Mode: "chat", SearchEnabled: in.WebSearch,
		Parameters: params, ContextBoundary: boundary, RegenerationOf: in.RegenerateRunID, Limits: limits,
		AgentConfigRevision: catalog.agentConfigRevision, ProfileCatalogDigest: catalog.profileCatalogDigest,
	})
	return run, e
}

func (s *OfficeAgentService) EnsureLegacyChatExecution(ctx context.Context) error {
	if !s.LegacyExecutionEnabled(ctx) {
		return ErrOfficeDisabled
	}
	return nil
}

// The gateway owns user RPM, concurrency and billing for each model call.
func (s *OfficeAgentService) workbenchTurnLimits(maxOutput int) OfficeRunLimits {
	return OfficeRunLimits{MaxModelCalls: s.cfg.MaxModelCalls, MaxToolCalls: s.cfg.MaxToolCalls,
		MaxOutputTokens: maxOutput, MaxRunSeconds: s.cfg.MaxRunSeconds}
}

func (s *OfficeAgentService) ChatRepository() (OfficeChatRepository, error) {
	r, ok := s.repo.(OfficeChatRepository)
	if !ok {
		return nil, errors.New("workbench repository unavailable")
	}
	return r, nil
}
func (s *OfficeAgentService) Conversations(ctx context.Context, user int64, cursor string) ([]OfficeConversation, string, error) {
	r, e := s.ChatRepository()
	if e != nil {
		return nil, "", e
	}
	return r.ListConversationPage(ctx, user, cursor, 30)
}
func (s *OfficeAgentService) CreateConversation(ctx context.Context, user int64, id, title string) (*OfficeConversation, error) {
	status, e := s.ChatStatus(ctx)
	if e != nil {
		return nil, e
	}
	if !status.Enabled {
		return nil, ErrOfficeDisabled
	}
	if id == "" {
		id = uuid.NewString()
	}
	if title == "" {
		title = "新对话"
	}
	return s.repo.CreateConversation(ctx, user, id, title)
}
func (s *OfficeAgentService) ConversationMessages(ctx context.Context, user int64, id string, after int64) ([]OfficeMessage, []OfficeRun, error) {
	rows, e := s.repo.ListMessages(ctx, user, id, after, 100)
	if e != nil {
		return nil, nil, e
	}
	runs, e := s.repo.ListRuns(ctx, user, id, 100)
	return rows, runs, e
}

// History stays readable when new-run admission is disabled.
func (s *OfficeAgentService) PublicRun(ctx context.Context, user int64, id string) (*OfficeRun, error) {
	return s.repo.GetRun(ctx, user, id)
}
func (s *OfficeAgentService) PublicCancel(ctx context.Context, user int64, id string) (*OfficeRun, error) {
	run, err := s.repo.CancelRun(ctx, user, id)
	if err == nil {
		go func() {
			call, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			s.cancelRemoteOfficeTools(call, run)
		}()
	}
	return run, err
}
func (s *OfficeAgentService) PublicEventSnapshot(ctx context.Context, user int64, id string, after int64) (string, []OfficeRunEvent, error) {
	if repo, ok := s.repo.(OfficeEventSnapshotRepository); ok {
		return repo.EventSnapshot(ctx, user, id, after, 100)
	}
	run, err := s.repo.GetRun(ctx, user, id)
	if err != nil {
		return "", nil, err
	}
	events, err := s.repo.ListEvents(ctx, user, id, after, 100)
	return run.Status, events, err
}

func (s *OfficeAgentService) StructuredProgress(ctx context.Context, lease OfficeRunLease, id, kind string, payload json.RawMessage) (*OfficeRunEvent, error) {
	if !officeIdentifier(id, 128) || len(payload) > 32<<10 || !json.Valid(payload) {
		return nil, ErrOfficeInvalid
	}
	// Decode into typed projections: internal callbacks and arbitrary tool logs
	// cannot become public events simply by choosing a plausible event name.
	var safe any
	switch kind {
	case "progress":
		var v struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(payload, &v) != nil || len(v.Message) > 2000 {
			return nil, ErrOfficeInvalid
		}
		safe = v
	case "tool.started", "tool.completed":
		var v struct {
			OperationID string `json:"operation_id"`
			ToolName    string `json:"tool_name"`
			Title       string `json:"title"`
			Status      string `json:"status,omitempty"`
			Message     string `json:"message,omitempty"`
		}
		if json.Unmarshal(payload, &v) != nil || !officeIdentifier(v.OperationID, 128) || !officeApprovedTool(v.ToolName) || len(v.Title) > 300 || len(v.Message) > 2000 {
			return nil, ErrOfficeInvalid
		}
		safe = v
	case "task.updated":
		var v struct {
			Tasks []struct {
				ID     string `json:"id"`
				Title  string `json:"title"`
				Status string `json:"status"`
			} `json:"tasks"`
		}
		if json.Unmarshal(payload, &v) != nil || len(v.Tasks) > 64 {
			return nil, ErrOfficeInvalid
		}
		for _, t := range v.Tasks {
			if len(t.Title) > 500 || len(t.ID) > 128 || !slices.Contains([]string{"pending", "in_progress", "completed", "failed", "cancelled"}, t.Status) {
				return nil, ErrOfficeInvalid
			}
		}
		safe = v
	case "artifact.published": // Resource ownership is checked by publication, not supplied IDs in progress.
		return nil, ErrOfficeInvalid
	case "clarification.requested": // Waiting state must be committed together with its event.
		return nil, ErrOfficeInvalid
	default:
		return nil, ErrOfficeInvalid
	}
	encoded, e := json.Marshal(safe)
	if e != nil {
		return nil, e
	}
	return s.repo.AppendEvent(ctx, lease, id, kind, encoded)
}

func ProvideOfficeAgentService(repo OfficeAgentRepository, cfg *config.Config, settings *SettingService, groups *GroupService, keys *APIKeyService, accounts AccountRepository, routes CompositeModelRouteRepository, channels *ChannelService, resources *OfficeResourcesService, search *HaHaSearchService, encryptor SecretEncryptor, timingWheel *TimingWheelService) *OfficeAgentService {
	s := NewOfficeAgentService(repo, cfg, settings, groups, keys, accounts, routes, channels)
	s.resources = resources
	s.search = search
	s.officeNodeEncryptor = encryptor
	if timingWheel != nil {
		timingWheel.ScheduleRecurring("workbench-payload-retention", time.Minute, s.sweepWorkbenchPayloads)
		timingWheel.ScheduleRecurring("workbench-office-dispatch-cleanup", time.Hour, s.cleanOfficeDispatches)
	}
	if resources != nil {
		s.BindResourcePin(func(ctx context.Context, user int64, id string) error {
			run, e := repo.GetRun(ctx, user, id)
			if e != nil {
				return e
			}
			return resources.PinRunInputs(ctx, *run)
		})
	}
	return s
}

// officeMessageText accepts historic string messages and the resource-aware
// message projection. File bytes and signed URLs never enter history.
func officeMessageText(raw json.RawMessage) (string, error) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil
	}
	var value struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &value) != nil || value.Text == "" {
		return "", ErrOfficeInvalid
	}
	return value.Text, nil
}
