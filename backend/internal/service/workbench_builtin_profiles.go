package service

import "slices"

type WorkbenchProfileInput struct {
	Text  *bool `json:"text"`
	Image *bool `json:"image"`
	Video *bool `json:"video"`
	Audio *bool `json:"audio"`
	PDF   *bool `json:"pdf"`
}
type WorkbenchProfileOutput struct {
	Text *bool `json:"text"`
}

// Pointer booleans distinguish an explicit false capability from an omitted one.
// Only fully validated policy is returned; no server-supplied executable maps.
type WorkbenchProfileModel struct {
	ID                            string                  `json:"id"`
	DisplayName                   string                  `json:"display_name"`
	ContextWindow                 int                     `json:"context_window"`
	MaxOutputTokens               int                     `json:"max_output_tokens"`
	OutputLimitKind               string                  `json:"output_limit_kind,omitempty"`
	DefaultMaxOutputTokens        int                     `json:"default_max_output_tokens"`
	ReasoningLevels               []string                `json:"reasoning_levels"`
	DefaultReasoning              string                  `json:"default_reasoning"`
	SupportsReasoning             *bool                   `json:"supports_reasoning"`
	SupportsStreaming             *bool                   `json:"supports_streaming"`
	RequiresMFJSToolSchema        *bool                   `json:"requires_mfjs_tool_schema"`
	Input                         *WorkbenchProfileInput  `json:"input"`
	Output                        *WorkbenchProfileOutput `json:"output"`
	SupportsToolCall              *bool                   `json:"supports_tool_call"`
	SupportsJSONSchemaOutput      *bool                   `json:"supports_json_schema_output"`
	SupportsNativeWebSearch       *bool                   `json:"supports_native_web_search"`
	SupportsMidConversationSystem *bool                   `json:"supports_mid_conversation_system"`
}

type WorkbenchModelProfile struct {
	ID                      string                `json:"id"`
	DisplayName             string                `json:"display_name"`
	Source                  string                `json:"source"`
	SourceURL               string                `json:"source_url"`
	ReviewedAt              string                `json:"reviewed_at"`
	Revision                string                `json:"revision"`
	Aliases                 []string              `json:"aliases"`
	OfficialContextWindow   *int                  `json:"official_context_window"`
	MaxInputTokens          *int                  `json:"max_input_tokens"`
	OfficialMaxOutputTokens *int                  `json:"official_max_output_tokens"`
	OfficialReasoningLevels []string              `json:"official_reasoning_levels"`
	Notes                   []string              `json:"notes"`
	Model                   WorkbenchProfileModel `json:"model"`
}

// Return fresh structures: neither a caller nor a settings draft may mutate the
// process-wide source of truth. Only exact official IDs/declared aliases match.
func workbenchBuiltinProfiles() []WorkbenchModelProfile {
	profiles := workbenchBuiltinOpenAIProfiles()
	profiles = append(profiles, workbenchBuiltinDeepSeekProfiles()...)
	profiles = append(profiles, workbenchBuiltinClaudeProfiles()...)
	profiles = append(profiles, workbenchBuiltinGrokProfiles()...)
	return append(profiles, workbenchBuiltinGeminiProfiles()...)
}

func workbenchBuiltinOpenAIProfiles() []WorkbenchModelProfile {
	type specification struct {
		id, name             string
		aliases              []string
		none, audio          bool
		maxInput             int
		reviewedAt, revision string
	}
	specs := []specification{
		{id: "gpt-6.3-astra", name: "GPT-6.3 Astra", audio: true, maxInput: 922000, reviewedAt: "2026-12-15", revision: "2026-12-15.1"},
		{id: "gpt-6.2-sol", name: "GPT-6.2 Sol", maxInput: 922000, reviewedAt: "2026-11-18", revision: "2026-11-18.1"},
		{id: "gpt-6.2-astra", name: "GPT-6.2 Astra", maxInput: 922000, reviewedAt: "2026-11-18", revision: "2026-11-18.1"},
		{id: "gpt-6.1-sol", name: "GPT-6.1 Sol"},
		{id: "gpt-6-astra", name: "GPT-6 Astra"},
		{id: "gpt-6-sol", name: "GPT-6 Sol", none: true},
		{id: "gpt-6-luna", name: "GPT-6 Luna", none: true},
		{id: "gpt-5.6-sol", name: "GPT-5.6 Sol", aliases: []string{"gpt-5.6"}, none: true},
		{id: "gpt-5.6-terra", name: "GPT-5.6 Terra", none: true},
		{id: "gpt-5.6-luna", name: "GPT-5.6 Luna", none: true},
	}
	profiles := make([]WorkbenchModelProfile, 0, len(specs))
	for _, spec := range specs {
		levels := []string{"low", "medium", "high", "xhigh", "max"}
		officialLevels := slices.Clone(levels)
		notes := []string{"official_shared_context", "native_web_search_unavailable"}
		if spec.none {
			officialLevels = append([]string{"none"}, officialLevels...)
			notes = append(notes, "reasoning_none_unavailable")
		}
		if spec.audio {
			notes = append(notes, "responses_audio_input")
		}
		aliases := append([]string{spec.id}, spec.aliases...)
		reviewedAt, revision := spec.reviewedAt, spec.revision
		if reviewedAt == "" {
			reviewedAt, revision = "2026-11-14", "2026-11-14.2"
		}
		profiles = append(profiles, WorkbenchModelProfile{
			ID: spec.id, DisplayName: spec.name, Source: "official_openai",
			SourceURL:  "https://developers.openai.com/api/docs/models/" + spec.id,
			ReviewedAt: reviewedAt, Revision: revision, Aliases: aliases,
			OfficialContextWindow: workbenchProfileTokenLimit(1050000), OfficialMaxOutputTokens: workbenchProfileTokenLimit(128000),
			MaxInputTokens:          workbenchProfileTokenLimit(spec.maxInput),
			OfficialReasoningLevels: officialLevels, Notes: notes,
			Model: WorkbenchProfileModel{
				ID: spec.id, DisplayName: spec.name,
				ContextWindow: 1050000, MaxOutputTokens: 128000, DefaultMaxOutputTokens: 16384,
				ReasoningLevels: levels, DefaultReasoning: "medium",
				SupportsReasoning: workbenchProfileBool(true), SupportsStreaming: workbenchProfileBool(true),
				RequiresMFJSToolSchema: workbenchProfileBool(false),
				Input:                  &WorkbenchProfileInput{Text: workbenchProfileBool(true), Image: workbenchProfileBool(true), Video: workbenchProfileBool(false), Audio: workbenchProfileBool(spec.audio), PDF: workbenchProfileBool(true)},
				Output:                 &WorkbenchProfileOutput{Text: workbenchProfileBool(true)},
				SupportsToolCall:       workbenchProfileBool(true), SupportsJSONSchemaOutput: workbenchProfileBool(true),
				SupportsNativeWebSearch: workbenchProfileBool(false), SupportsMidConversationSystem: workbenchProfileBool(true),
			},
		})
	}
	return profiles
}

func workbenchProfileBool(value bool) *bool { return &value }

// Zero is an internal sentinel for a limit the vendor does not publish
// separately. Preserve that distinction as JSON null, never as a derived cap.
func workbenchProfileTokenLimit(value int) *int {
	if value == 0 {
		return nil
	}
	return &value
}
