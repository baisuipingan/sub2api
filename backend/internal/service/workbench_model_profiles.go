package service

import "slices"

func workbenchModelProfile(id string, profiles []WorkbenchModelProfile) *WorkbenchModelProfile {
	if id == "deepseek-v4.1-flash" {
		id = "deepseek-flash"
	}
	for i := range profiles {
		profile := &profiles[i]
		if profile.ID == id || slices.Contains(profile.Aliases, id) {
			return profile
		}
	}
	return nil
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
