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
	ID                     string `json:"id"`
	DisplayName            string `json:"display_name,omitempty"`
	DefaultReasoning       string `json:"default_reasoning,omitempty"`
	DefaultMaxOutputTokens int    `json:"default_max_output_tokens,omitempty"`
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

func (s *SettingService) UpdateWorkbenchConfig(ctx context.Context, cfg WorkbenchConfig) error {
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyWorkbenchConfig, string(encoded)); err != nil {
		return err
	}
	if s.onUpdate != nil {
		s.onUpdate()
	}
	return nil
}
