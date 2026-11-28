package service

import (
	"context"
	"encoding/json"
	"errors"
)

const SettingKeyWorkbenchConfig = "hahacode_workbench_v1"

type WorkbenchConfig struct {
	ChatEnabled    bool                  `json:"chat_enabled"`
	OfficeEnabled  bool                  `json:"office_enabled"`
	SearchEnabled  bool                  `json:"search_enabled"`
	FilesEnabled   bool                  `json:"files_enabled"`
	AgentGroupID   int64                 `json:"agent_group_id"`
	DefaultModelID string                `json:"default_model_id"`
	Models         []WorkbenchAgentModel `json:"models"`
	revision       string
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
	SaveWorkbenchConfig(ctx context.Context, value string, groupID int64) ([]string, error)
}

func (s *SettingService) UpdateWorkbenchConfig(ctx context.Context, cfg WorkbenchConfig) ([]string, error) {
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	repo, ok := s.settingRepo.(workbenchConfigRepository)
	if !ok {
		return nil, errors.New("workbench configuration repository is not configured")
	}
	groupID := cfg.AgentGroupID
	if !cfg.ChatEnabled {
		groupID = 0
	}
	cacheKeys, err := repo.SaveWorkbenchConfig(ctx, string(encoded), groupID)
	if err != nil {
		return nil, err
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
	return cacheKeys, nil
}
