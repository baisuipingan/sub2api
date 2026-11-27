package service

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var ErrWorkbenchInvalid = infraerrors.BadRequest("WORKBENCH_INVALID", "invalid workbench configuration")

type WorkbenchAdminService struct {
	settings *SettingService
	groups   GroupRepository
}

func NewWorkbenchAdminService(settings *SettingService, groups GroupRepository) *WorkbenchAdminService {
	return &WorkbenchAdminService{settings: settings, groups: groups}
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
		group, err := s.groups.GetByID(ctx, cfg.AgentGroupID)
		if err != nil {
			return nil, err
		}
		if !managedAgentGroupEligible(group, cfg.AgentGroupID) {
			return nil, ErrWorkbenchInvalid
		}
	}
	if cfg.Models == nil {
		cfg.Models = []WorkbenchAgentModel{}
	}
	if err := s.settings.UpdateWorkbenchConfig(ctx, cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func validWorkbenchLabel(value string, maxLen int) bool {
	return len(value) <= maxLen && utf8.ValidString(value) &&
		strings.TrimSpace(value) == value && strings.IndexFunc(value, unicode.IsControl) < 0
}
