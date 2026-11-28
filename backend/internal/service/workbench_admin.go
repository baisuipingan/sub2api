package service

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrWorkbenchInvalid            = infraerrors.BadRequest("WORKBENCH_INVALID", "invalid workbench configuration")
	ErrWorkbenchModelUnavailable   = infraerrors.BadRequest("WORKBENCH_MODEL_UNAVAILABLE", "A configured workbench model or reasoning level is unavailable in this group")
	ErrWorkbenchProfileInvalid     = infraerrors.BadRequest("WORKBENCH_PROFILE_INVALID", "A configured capability profile or restriction is invalid")
	ErrWorkbenchOutputLimitInvalid = infraerrors.BadRequest("WORKBENCH_OUTPUT_LIMIT_INVALID", "The workbench output limit is outside the supported range")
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
	cfg, err := s.settings.GetWorkbenchConfig(ctx)
	if err != nil {
		return nil, err
	}
	limit := cfg.outputLimit(s.agent.cfg.MaxOutputTokens)
	cfg.MaxOutputTokens = &limit
	return cfg, nil
}

func (s *WorkbenchAdminService) UpdateConfig(ctx context.Context, cfg WorkbenchConfig) (*WorkbenchConfig, error) {
	if cfg.MaxOutputTokens != nil && !validWorkbenchOutputLimit(*cfg.MaxOutputTokens) {
		return nil, ErrWorkbenchOutputLimitInvalid
	}
	if cfg.AgentGroupID < 0 || (cfg.OfficeEnabled && (!cfg.ChatEnabled || !cfg.FilesEnabled)) ||
		(cfg.SearchEnabled && !cfg.ChatEnabled) || len(cfg.Models) > 128 {
		return nil, ErrWorkbenchInvalid
	}
	seen := make(map[string]bool, len(cfg.Models))
	for _, model := range cfg.Models {
		if !officeModelID(model.ID) || seen[model.ID] ||
			(model.DisplayName != "" && !validWorkbenchLabel(model.DisplayName, 128)) ||
			(model.DefaultReasoning != "" && !validWorkbenchLabel(model.DefaultReasoning, 32)) ||
			model.DefaultMaxOutputTokens < 0 || model.DefaultMaxOutputTokens > workbenchModelTokenLimit {
			return nil, ErrWorkbenchInvalid
		}
		seen[model.ID] = true
	}
	if cfg.DefaultModelID != "" && !seen[cfg.DefaultModelID] {
		return nil, ErrWorkbenchInvalid
	}
	var routes map[string]workbenchModelRoute
	if cfg.ChatEnabled {
		if cfg.AgentGroupID == 0 || len(cfg.Models) == 0 {
			return nil, ErrWorkbenchInvalid
		}
		var err error
		routes, err = s.agent.adminWorkbenchModelRoutes(ctx, cfg.AgentGroupID)
		if err != nil {
			return nil, err
		}
	}
	catalog, err := s.settings.workbenchProfileCatalog(ctx)
	if err != nil {
		return nil, err
	}
	profiles := catalog.profiles
	for _, model := range cfg.Models {
		route, routable := routes[model.ID]
		if cfg.ChatEnabled && (!routable || !isWorkbenchChatModelID(model.ID)) {
			return nil, ErrWorkbenchModelUnavailable
		}
		if err := validateWorkbenchProfileConfig(model, route, routable, profiles); err != nil {
			return nil, err
		}
		if cfg.ChatEnabled && model.DefaultReasoning != "" {
			resolved, _ := workbenchChatModelInfo(model, route, profiles)
			if !slices.Contains(resolved.ReasoningEfforts, model.DefaultReasoning) {
				return nil, ErrWorkbenchModelUnavailable
			}
		}
	}
	if cfg.Models == nil {
		cfg.Models = []WorkbenchAgentModel{}
	}
	saved, cacheKeys, err := s.settings.UpdateWorkbenchConfig(ctx, cfg, catalog.raw)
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
	limit := saved.outputLimit(s.agent.cfg.MaxOutputTokens)
	saved.MaxOutputTokens = &limit
	return saved, nil
}

func validateWorkbenchProfileConfig(model WorkbenchAgentModel, route workbenchModelRoute, routable bool, profiles []WorkbenchModelProfile) error {
	invalid := func(field string) error {
		return ErrWorkbenchProfileInvalid.WithMetadata(map[string]string{"model_id": model.ID, "field": field})
	}
	profile, match := resolveWorkbenchModelProfile(model, route, profiles)
	if model.ProfileID != "" && (profile == nil || profile.ID != model.ProfileID || match == "upstream") {
		return invalid("profile_id")
	}
	restrictions := model.ProfileOverrides
	if restrictions == nil {
		return nil
	}
	if routable && profile == nil {
		return invalid("profile_overrides")
	}
	var contextWindow, maxInput, maxOutput *int
	if profile != nil {
		contextWindow, maxInput, maxOutput = profile.OfficialContextWindow, profile.MaxInputTokens, profile.OfficialMaxOutputTokens
	}
	for _, limit := range []struct {
		field    string
		value    *int
		official *int
	}{
		{"context_window", restrictions.ContextWindow, contextWindow},
		{"max_input_tokens", restrictions.MaxInputTokens, maxInput},
		{"max_output_tokens", restrictions.MaxOutputTokens, maxOutput},
	} {
		if limit.value != nil && (*limit.value < 1 || *limit.value > workbenchModelTokenLimit ||
			limit.official != nil && *limit.value > *limit.official) {
			return invalid("profile_overrides." + limit.field)
		}
	}
	if restrictions.ContextWindow != nil {
		effective := workbenchOutputLimit(config.OfficeAgentMaxOutputTokens, workbenchNarrowTokenLimit(maxOutput, restrictions.MaxOutputTokens), model.DefaultMaxOutputTokens)
		if *restrictions.ContextWindow <= effective {
			return invalid("profile_overrides.context_window")
		}
	}
	if restrictions.SupportsTools != nil && *restrictions.SupportsTools {
		return invalid("profile_overrides.supports_tools")
	}
	if restrictions.SupportsVision != nil && *restrictions.SupportsVision {
		return invalid("profile_overrides.supports_vision")
	}
	if restrictions.ReasoningEfforts != nil {
		seen := make(map[string]bool)
		levels := []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}
		if profile != nil {
			levels = workbenchReasoningEfforts(route.protocol, profile)
		}
		for _, effort := range *restrictions.ReasoningEfforts {
			if seen[effort] || !slices.Contains(levels, effort) {
				return invalid("profile_overrides.reasoning_efforts")
			}
			seen[effort] = true
		}
	}
	return nil
}

func validWorkbenchLabel(value string, maxLen int) bool {
	return len(value) <= maxLen && utf8.ValidString(value) &&
		strings.TrimSpace(value) == value && strings.IndexFunc(value, unicode.IsControl) < 0
}
