package service

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrWorkbenchInvalid          = infraerrors.BadRequest("WORKBENCH_INVALID", "invalid workbench configuration")
	ErrWorkbenchModelUnavailable = infraerrors.BadRequest("WORKBENCH_MODEL_UNAVAILABLE", "A configured workbench model or reasoning level is unavailable in this group")
)

type WorkbenchAdminService struct {
	settings *SettingService
	agent    *OfficeAgentService
	keys     *APIKeyService
}

func NewWorkbenchAdminService(settings *SettingService, agent *OfficeAgentService, keys *APIKeyService) *WorkbenchAdminService {
	return &WorkbenchAdminService{settings: settings, agent: agent, keys: keys}
}

func (s *WorkbenchAdminService) GetConfig(ctx context.Context) (*WorkbenchConfig, error) {
	return s.settings.GetWorkbenchConfig(ctx)
}

func (s *WorkbenchAdminService) UpdateConfig(ctx context.Context, cfg WorkbenchConfig) (*WorkbenchConfig, error) {
	if cfg.AgentGroupID < 0 || (cfg.OfficeEnabled && (!cfg.ChatEnabled || !cfg.FilesEnabled)) ||
		(cfg.SearchEnabled && !cfg.ChatEnabled) || len(cfg.Models) > 128 {
		return nil, ErrWorkbenchInvalid
	}
	seen := make(map[string]bool, len(cfg.Models))
	for _, model := range cfg.Models {
		if !officeModelID(model.ID) || seen[model.ID] ||
			(model.DisplayName != "" && !validWorkbenchLabel(model.DisplayName, 128)) ||
			(model.DefaultReasoning != "" && !validWorkbenchLabel(model.DefaultReasoning, 32)) ||
			model.DefaultMaxOutputTokens < 0 || model.DefaultMaxOutputTokens > 2_000_000 {
			return nil, ErrWorkbenchInvalid
		}
		seen[model.ID] = true
	}
	if cfg.DefaultModelID != "" && !seen[cfg.DefaultModelID] {
		return nil, ErrWorkbenchInvalid
	}
	if cfg.ChatEnabled {
		if cfg.AgentGroupID == 0 || len(cfg.Models) == 0 {
			return nil, ErrWorkbenchInvalid
		}
		options, err := s.agent.AdminChatModelOptions(ctx, cfg.AgentGroupID)
		if err != nil {
			return nil, err
		}
		available := make(map[string]WorkbenchChatModel, len(options))
		for _, model := range options {
			available[model.ID] = model
		}
		for _, model := range cfg.Models {
			resolved, routable := available[model.ID]
			if !routable || model.DefaultReasoning != "" && !slices.Contains(resolved.ReasoningEfforts, model.DefaultReasoning) {
				return nil, ErrWorkbenchModelUnavailable
			}
		}
	}
	if cfg.Models == nil {
		cfg.Models = []WorkbenchAgentModel{}
	}
	cacheKeys, err := s.settings.UpdateWorkbenchConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if s.keys != nil && len(cacheKeys) > 0 {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		for _, key := range cacheKeys {
			s.keys.deleteAuthCache(ctx, key)
		}
	}
	return &cfg, nil
}

func validWorkbenchLabel(value string, maxLen int) bool {
	return len(value) <= maxLen && utf8.ValidString(value) &&
		strings.TrimSpace(value) == value && strings.IndexFunc(value, unicode.IsControl) < 0
}
