package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

const SettingKeyWorkbenchConfig = "hahacode_workbench_v1"

const (
	workbenchOutputProvider           = "provider"
	workbenchOutputCustom             = "custom"
	workbenchRunLimitUnlimited        = "unlimited"
	workbenchRunLimitCapped           = "capped"
	WorkbenchDefaultBrowserModelCalls = 64
	WorkbenchDefaultBrowserToolCalls  = 256
	WorkbenchMaxBrowserModelCalls     = 512
	WorkbenchMaxBrowserToolCalls      = 9999
)

type WorkbenchConfig struct {
	ChatEnabled          bool                        `json:"chat_enabled"`
	BrowserNativeEnabled bool                        `json:"browser_native_enabled"`
	OfficeEnabled        bool                        `json:"office_enabled"`
	SearchEnabled        bool                        `json:"search_enabled"`
	ImageEnabled         bool                        `json:"image_enabled"`
	FilesEnabled         bool                        `json:"files_enabled"`
	OutputLimitMode      string                      `json:"output_limit_mode,omitempty"`
	MaxOutputTokens      *int                        `json:"max_output_tokens,omitempty"`
	BrowserRunLimitMode  string                      `json:"browser_run_limit_mode,omitempty"`
	BrowserMaxModelCalls int                         `json:"browser_max_model_calls,omitempty"`
	BrowserMaxToolCalls  int                         `json:"browser_max_tool_calls,omitempty"`
	AgentGroupID         int64                       `json:"agent_group_id"`
	DefaultModelID       string                      `json:"default_model_id"`
	Models               []WorkbenchAgentModel       `json:"models"`
	DefaultImageModelID  string                      `json:"default_image_model_id,omitempty"`
	ImageModels          []WorkbenchImageModelConfig `json:"image_models,omitempty"`
	revision             string
}

// browserRunLimitMode 返回当前单轮预算模式：未显式配置或为 unlimited 时，默认采用 Codex 风格不限制调用次数。
func (c *WorkbenchConfig) browserRunLimitMode() string {
	if c != nil && c.BrowserRunLimitMode == workbenchRunLimitCapped {
		return workbenchRunLimitCapped
	}
	return workbenchRunLimitUnlimited
}

func (c *WorkbenchConfig) browserRunLimits() (int, int) {
	if c == nil {
		return WorkbenchDefaultBrowserModelCalls, WorkbenchDefaultBrowserToolCalls
	}
	modelCalls, toolCalls := c.BrowserMaxModelCalls, c.BrowserMaxToolCalls
	if modelCalls == 0 {
		modelCalls = WorkbenchDefaultBrowserModelCalls
	}
	if toolCalls == 0 {
		toolCalls = WorkbenchDefaultBrowserToolCalls
	}
	return modelCalls, toolCalls
}

func (c *WorkbenchConfig) workerOutputLimit(legacyValue int) int {
	if c != nil && c.MaxOutputTokens != nil && validWorkbenchOutputLimit(*c.MaxOutputTokens) {
		return *c.MaxOutputTokens
	}
	if validWorkbenchOutputLimit(legacyValue) {
		return legacyValue
	}
	return config.OfficeAgentDefaultMaxOutputTokens
}

func (c *WorkbenchConfig) browserOutputLimit(legacyValue int) int {
	if c != nil && c.OutputLimitMode == workbenchOutputProvider {
		return 0
	}
	limit := c.workerOutputLimit(legacyValue)
	if limit == config.OfficeAgentDefaultMaxOutputTokens && (c == nil || c.OutputLimitMode != workbenchOutputCustom) {
		// Older settings pages wrote the deployment default on every save.
		return 0
	}
	return limit
}

func (c *WorkbenchConfig) applyBrowserOutputLimit(legacyValue int) {
	limit := c.browserOutputLimit(legacyValue)
	c.OutputLimitMode = workbenchOutputProvider
	if limit > 0 {
		c.OutputLimitMode = workbenchOutputCustom
	}
	c.MaxOutputTokens = &limit
}

func validWorkbenchOutputLimit(tokens int) bool {
	return tokens >= config.OfficeAgentMinOutputTokens && tokens <= config.OfficeAgentMaxOutputTokens
}

type WorkbenchAgentModel struct {
	ID                     string                     `json:"id"`
	DisplayName            string                     `json:"display_name,omitempty"`
	DefaultReasoning       string                     `json:"default_reasoning,omitempty"`
	DefaultMaxOutputTokens int                        `json:"default_max_output_tokens,omitempty"`
	ProfileID              string                     `json:"profile_id,omitempty"`
	ProfileOverrides       *WorkbenchProfileOverrides `json:"profile_overrides,omitempty"`
}

// Overrides describe a route's narrower capabilities. A nil value inherits
// the profile. An explicitly empty reasoning list removes all selectable levels.
type WorkbenchProfileOverrides struct {
	ContextWindow    *int      `json:"context_window,omitempty"`
	MaxInputTokens   *int      `json:"max_input_tokens,omitempty"`
	MaxOutputTokens  *int      `json:"max_output_tokens,omitempty"`
	SupportsTools    *bool     `json:"supports_tools,omitempty"`
	SupportsVision   *bool     `json:"supports_vision,omitempty"`
	ReasoningEfforts *[]string `json:"reasoning_efforts,omitempty"`
}

func (s *SettingService) GetWorkbenchConfig(ctx context.Context) (*WorkbenchConfig, error) {
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyWorkbenchConfig)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return nil, err
	}
	return decodeWorkbenchConfig(raw)
}

func decodeWorkbenchConfig(raw string) (*WorkbenchConfig, error) {
	cfg := WorkbenchConfig{Models: []WorkbenchAgentModel{}}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, err
		}
		cfg.revision = officeDigest([]byte(raw))
	}
	return &cfg, nil
}

type workbenchConfigRepository interface {
	SaveWorkbenchConfig(ctx context.Context, value string, groupID int64, expectedCatalog string) (savedValue string, cacheKeys []string, err error)
}

func (s *SettingService) UpdateWorkbenchConfig(ctx context.Context, cfg WorkbenchConfig, expectedCatalog string) (*WorkbenchConfig, []string, error) {
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return nil, nil, err
	}
	repo, ok := s.settingRepo.(workbenchConfigRepository)
	if !ok {
		return nil, nil, errors.New("workbench configuration repository is not configured")
	}
	groupID := cfg.AgentGroupID
	if !cfg.ChatEnabled {
		groupID = 0
	}
	saved, cacheKeys, err := repo.SaveWorkbenchConfig(ctx, string(encoded), groupID, expectedCatalog)
	if err != nil {
		return nil, nil, err
	}
	var persisted WorkbenchConfig
	if err := json.Unmarshal([]byte(saved), &persisted); err != nil {
		return nil, nil, err
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
	return &persisted, cacheKeys, nil
}
