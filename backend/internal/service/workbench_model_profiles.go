package service

import (
	"context"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

const workbenchModelTokenLimit = 2_000_000

type WorkbenchAdminModelProfile struct {
	WorkbenchModelProfile
	ReasoningEffortsByProtocol map[workbenchProtocol][]string `json:"reasoning_efforts_by_protocol"`
}

type WorkbenchAdminModelProfiles struct {
	Profiles                     []WorkbenchAdminModelProfile  `json:"profiles"`
	Catalog                      WorkbenchProfileCatalogStatus `json:"catalog"`
	DeploymentMaxOutputTokens    int                           `json:"deployment_max_output_tokens"`
	DeploymentMaxOutputTokensMin int                           `json:"deployment_max_output_tokens_min"`
	DeploymentMaxOutputTokensMax int                           `json:"deployment_max_output_tokens_max"`
}

func (s *WorkbenchAdminService) ModelProfiles(ctx context.Context) (WorkbenchAdminModelProfiles, error) {
	cfg, catalog, err := s.settings.workbenchPolicy(ctx)
	if err != nil {
		return WorkbenchAdminModelProfiles{}, err
	}
	return s.modelProfiles(cfg, catalog), nil
}

func (s *WorkbenchAdminService) modelProfiles(cfg *WorkbenchConfig, catalog workbenchProfileCatalog) WorkbenchAdminModelProfiles {
	result := WorkbenchAdminModelProfiles{
		Profiles:                     make([]WorkbenchAdminModelProfile, 0, len(catalog.profiles)),
		Catalog:                      catalog.status(),
		DeploymentMaxOutputTokens:    cfg.outputLimit(s.agent.cfg.MaxOutputTokens),
		DeploymentMaxOutputTokensMin: config.OfficeAgentMinOutputTokens,
		DeploymentMaxOutputTokensMax: config.OfficeAgentMaxOutputTokens,
	}
	for _, profile := range catalog.profiles {
		options := make(map[workbenchProtocol][]string, 4)
		for _, protocol := range []workbenchProtocol{workbenchProtocolChatCompletions, workbenchProtocolResponses, workbenchProtocolAnthropic, workbenchProtocolGemini} {
			options[protocol] = workbenchReasoningEfforts(protocol, &profile)
		}
		result.Profiles = append(result.Profiles, WorkbenchAdminModelProfile{
			WorkbenchModelProfile: profile, ReasoningEffortsByProtocol: options,
		})
	}
	return result
}

func workbenchModelProfile(id string, profiles []WorkbenchModelProfile) *WorkbenchModelProfile {
	if id == "" {
		return nil
	}
	for i := range profiles {
		profile := &profiles[i]
		if profile.ID == id || slices.Contains(profile.Aliases, id) {
			return profile
		}
	}
	return nil
}

func workbenchProfileByID(id string, profiles []WorkbenchModelProfile) *WorkbenchModelProfile {
	if id == "" {
		return nil
	}
	for i := range profiles {
		if profiles[i].ID == id {
			return &profiles[i]
		}
	}
	return nil
}

func resolveWorkbenchModelProfile(model WorkbenchAgentModel, route workbenchModelRoute, profiles []WorkbenchModelProfile) (profile *WorkbenchModelProfile, match string) {
	if profile = workbenchModelProfile(model.ID, profiles); profile != nil {
		return profile, "public"
	}
	if profile = workbenchProfileByID(model.ProfileID, profiles); profile != nil {
		return profile, "manual"
	}
	if profile = workbenchModelProfile(route.upstreamModel, profiles); profile != nil {
		return profile, "upstream"
	}
	return nil, ""
}

func workbenchReasoningEfforts(protocol workbenchProtocol, profile *WorkbenchModelProfile) []string {
	levels := append([]string{}, profile.OfficialReasoningLevels...)
	switch protocol {
	case workbenchProtocolAnthropic:
		return slices.DeleteFunc(levels, func(effort string) bool {
			return !workbenchAnthropicAcceptsEffort(effort)
		})
	case workbenchProtocolGemini:
		return slices.DeleteFunc(levels, func(effort string) bool {
			return !workbenchGeminiAcceptsEffort(profile.ID, effort)
		})
	default:
		return levels
	}
}

// Keep saved restrictions inside the current profile when a route or official
// limit changes. The profile's published values themselves are immutable.
func applyWorkbenchProfileOverrides(model *WorkbenchChatModel, restrictions *WorkbenchProfileOverrides) {
	if restrictions == nil {
		return
	}
	model.ContextWindow = workbenchNarrowTokenLimit(model.ContextWindow, restrictions.ContextWindow)
	model.MaxInputTokens = workbenchNarrowTokenLimit(model.MaxInputTokens, restrictions.MaxInputTokens)
	model.MaxOutputTokens = workbenchNarrowTokenLimit(model.MaxOutputTokens, restrictions.MaxOutputTokens)
	if restrictions.SupportsTools != nil && !*restrictions.SupportsTools {
		model.SupportsTools = false
	}
	if restrictions.SupportsVision != nil && !*restrictions.SupportsVision {
		model.SupportsVision = false
	}
	if restrictions.ReasoningEfforts != nil {
		model.useProviderReasoning = true
		model.ReasoningEfforts = slices.DeleteFunc(model.ReasoningEfforts, func(effort string) bool {
			return !slices.Contains(*restrictions.ReasoningEfforts, effort)
		})
	}
}

func workbenchNarrowTokenLimit(official, other *int) *int {
	if other != nil && *other > 0 && (official == nil || *other < *official) {
		return other
	}
	return official
}

func workbenchOutputLimit(deployment int, modelLimit *int, configured int) int {
	if modelLimit != nil && *modelLimit > 0 {
		deployment = min(deployment, *modelLimit)
	}
	if configured > 0 {
		deployment = min(deployment, configured)
	}
	return deployment
}
