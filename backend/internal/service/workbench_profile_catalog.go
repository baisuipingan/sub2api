package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/tidwall/gjson"
)

const (
	SettingKeyWorkbenchProfileCatalog    = "hahacode_workbench_profile_catalog_v1"
	WorkbenchProfileCatalogMaxBytes      = 2 << 20
	workbenchProfileCatalogSchemaVersion = 1
)

var (
	ErrWorkbenchProfileCatalogInvalid  = infraerrors.BadRequest("WORKBENCH_PROFILE_CATALOG_INVALID", "The capability profile catalog has an invalid document or field")
	ErrWorkbenchProfileCatalogConflict = infraerrors.Conflict("WORKBENCH_PROFILE_CATALOG_CONFLICT", "The update conflicts with a saved workbench model setting")
	ErrWorkbenchProfileCatalogChanged  = infraerrors.Conflict("WORKBENCH_PROFILE_CATALOG_CHANGED", "The workbench profile catalog or model settings changed during this operation. Reload and retry.")
)

type WorkbenchProfileCatalogDocument struct {
	SchemaVersion int                     `json:"schema_version"`
	Revision      string                  `json:"revision"`
	Profiles      []WorkbenchModelProfile `json:"profiles"`
}

type WorkbenchProfileCatalogStatus struct {
	Source               string `json:"source"`
	Revision             string `json:"revision"`
	ImportedAt           string `json:"imported_at,omitempty"`
	ProfileCount         int    `json:"profile_count"`
	ImportedProfileCount int    `json:"imported_profile_count"`
	InvalidImport        bool   `json:"invalid_import,omitempty"`
}

type workbenchProfileCatalogRecord struct {
	WorkbenchProfileCatalogDocument
	ImportedAt string `json:"imported_at"`
}

type workbenchProfileCatalog struct {
	profiles []WorkbenchModelProfile
	imported *workbenchProfileCatalogRecord
	raw      string
	digest   string
}

func (c workbenchProfileCatalog) status() WorkbenchProfileCatalogStatus {
	status := WorkbenchProfileCatalogStatus{Source: "builtin", Revision: "builtin", ProfileCount: len(c.profiles)}
	if c.imported != nil {
		status.Source = "imported"
		status.Revision = c.imported.Revision
		status.ImportedAt = c.imported.ImportedAt
		status.ImportedProfileCount = len(c.imported.Profiles)
	}
	status.InvalidImport = c.raw != "" && c.imported == nil
	return status
}

func (c workbenchProfileCatalog) document() WorkbenchProfileCatalogDocument {
	if c.imported != nil {
		return c.imported.WorkbenchProfileCatalogDocument
	}
	return WorkbenchProfileCatalogDocument{
		SchemaVersion: workbenchProfileCatalogSchemaVersion, Revision: "builtin", Profiles: c.profiles,
	}
}

func (s *SettingService) workbenchPolicy(ctx context.Context) (*WorkbenchConfig, workbenchProfileCatalog, error) {
	cfg, raw, err := s.readWorkbenchPolicy(ctx)
	if err != nil {
		return nil, workbenchProfileCatalog{}, err
	}
	return cfg, decodeWorkbenchProfileCatalogRecord(raw), nil
}

func (s *SettingService) readWorkbenchPolicy(ctx context.Context) (*WorkbenchConfig, string, error) {
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyWorkbenchConfig, SettingKeyWorkbenchProfileCatalog})
	if err != nil {
		return nil, "", err
	}
	cfg, err := decodeWorkbenchConfig(values[SettingKeyWorkbenchConfig])
	return cfg, values[SettingKeyWorkbenchProfileCatalog], err
}

func (s *SettingService) workbenchProfileCatalog(ctx context.Context) (workbenchProfileCatalog, error) {
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyWorkbenchProfileCatalog)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return workbenchProfileCatalog{}, err
	}
	return decodeWorkbenchProfileCatalogRecord(raw), nil
}

func (s *SettingService) cachedWorkbenchProfileCatalog(raw string) *workbenchProfileCatalog {
	if catalog := s.workbenchProfileCatalogCache.Load(); catalog != nil && catalog.raw == raw {
		return catalog
	}
	catalog := decodeWorkbenchProfileCatalogRecord(raw)
	s.workbenchProfileCatalogCache.Store(&catalog)
	return &catalog
}

func decodeWorkbenchProfileCatalogRecord(raw string) workbenchProfileCatalog {
	result := workbenchProfileCatalog{raw: raw, digest: officeDigest([]byte(raw))}
	fallback := func() workbenchProfileCatalog {
		result.profiles = workbenchBuiltinProfiles()
		return result
	}
	if raw == "" {
		return fallback()
	}
	var record workbenchProfileCatalogRecord
	if !decodeWorkbenchCatalogJSON([]byte(raw), &record) || validateWorkbenchProfileCatalogDocument(record.WorkbenchProfileCatalogDocument) != nil {
		return fallback()
	}
	if _, err := time.Parse(time.RFC3339, record.ImportedAt); err != nil {
		return fallback()
	}
	profiles, err := mergeWorkbenchProfileCatalog(record.Profiles)
	if err != nil {
		return fallback()
	}
	result.profiles = profiles
	result.imported = &record
	return result
}

func parseWorkbenchProfileCatalog(body []byte) (WorkbenchProfileCatalogDocument, error) {
	var document WorkbenchProfileCatalogDocument
	if !decodeWorkbenchCatalogJSON(body, &document) {
		return document, ErrWorkbenchProfileCatalogInvalid
	}
	return document, validateWorkbenchProfileCatalogDocument(document)
}

func decodeWorkbenchCatalogJSON(body []byte, document any) bool {
	if len(body) > WorkbenchProfileCatalogMaxBytes || !utf8.Valid(body) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(document) == nil && decoder.Decode(&struct{}{}) == io.EOF && canonicalWorkbenchCatalogFields(gjson.ParseBytes(body), 0)
}

func validateWorkbenchProfileCatalogDocument(document WorkbenchProfileCatalogDocument) error {
	if document.SchemaVersion != workbenchProfileCatalogSchemaVersion {
		return invalidWorkbenchCatalogField("schema_version")
	}
	if document.Revision == "" || !validWorkbenchLabel(document.Revision, 128) {
		return invalidWorkbenchCatalogField("revision")
	}
	if len(document.Profiles) == 0 || len(document.Profiles) > 1024 {
		return invalidWorkbenchCatalogField("profiles")
	}
	for i, profile := range document.Profiles {
		if field := invalidWorkbenchCatalogProfileField(profile); field != "" {
			return invalidWorkbenchCatalogField(fmt.Sprintf("profiles[%d].%s", i, field))
		}
	}
	return nil
}

func invalidWorkbenchCatalogField(field string) error {
	return ErrWorkbenchProfileCatalogInvalid.WithMetadata(map[string]string{"field": field})
}

// Typed decoding checks the schema, then canonical field spellings rule out
// ambiguous documents produced by case-insensitive or last-key-wins parsers.
func canonicalWorkbenchCatalogFields(value gjson.Result, depth int) bool {
	object := value.IsObject()
	if !object && !value.IsArray() {
		return true
	}
	if depth > 8 {
		return false
	}
	valid := true
	seen := make(map[string]struct{})
	value.ForEach(func(key, child gjson.Result) bool {
		if object {
			name := key.String()
			if _, duplicate := seen[name]; duplicate || strings.IndexFunc(name, func(ch rune) bool {
				return ch != '_' && (ch < 'a' || ch > 'z')
			}) >= 0 {
				valid = false
				return false
			}
			seen[name] = struct{}{}
		}
		valid = canonicalWorkbenchCatalogFields(child, depth+1)
		return valid
	})
	return valid
}

var workbenchProfileSourceHosts = map[string][]string{
	"official_openai":    {"developers.openai.com", "platform.openai.com"},
	"official_deepseek":  {"api-docs.deepseek.com"},
	"official_anthropic": {"platform.claude.com", "docs.anthropic.com"},
	"official_xai":       {"docs.x.ai"},
	"official_google":    {"ai.google.dev", "aistudio.google.com"},
}

func invalidWorkbenchCatalogProfileField(p WorkbenchModelProfile) string {
	if !validWorkbenchCatalogModelID(p.ID) {
		return "id"
	}
	if p.DisplayName == "" || !validWorkbenchLabel(p.DisplayName, 128) {
		return "display_name"
	}
	if p.Revision == "" || !validWorkbenchLabel(p.Revision, 128) {
		return "revision"
	}
	if _, err := time.Parse(time.DateOnly, p.ReviewedAt); err != nil {
		return "reviewed_at"
	}
	u, err := url.Parse(p.SourceURL)
	if !validWorkbenchLabel(p.SourceURL, 512) || err != nil || u.Scheme != "https" || u.User != nil || u.Path == "" ||
		u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || !slices.Contains(workbenchProfileSourceHosts[p.Source], u.Host) {
		return "source_url"
	}
	if len(p.Aliases) == 0 || len(p.Aliases) > 32 || !slices.Contains(p.Aliases, p.ID) {
		return "aliases"
	}
	for _, alias := range p.Aliases {
		if !validWorkbenchCatalogModelID(alias) {
			return "aliases"
		}
	}
	for _, limit := range []struct {
		name  string
		value *int
	}{{"official_context_window", p.OfficialContextWindow}, {"max_input_tokens", p.MaxInputTokens}, {"official_max_output_tokens", p.OfficialMaxOutputTokens}} {
		if limit.value != nil && (*limit.value <= 0 || *limit.value > workbenchModelTokenLimit) {
			return limit.name
		}
	}
	if p.OfficialContextWindow != nil && p.MaxInputTokens != nil && *p.MaxInputTokens > *p.OfficialContextWindow {
		return "max_input_tokens"
	}
	if len(p.Notes) > 32 {
		return "notes"
	}
	for _, note := range p.Notes {
		if note == "" || !validWorkbenchLabel(note, 128) {
			return "notes"
		}
	}
	if !validWorkbenchCatalogReasoning(p.OfficialReasoningLevels) {
		return "official_reasoning_levels"
	}
	if !validWorkbenchCatalogProfileModel(p) {
		return "model"
	}
	return ""
}

func validWorkbenchCatalogModelID(id string) bool {
	return officeModelID(id) && validWorkbenchLabel(id, 128) && !strings.ContainsAny(id, " *?\\<>") && isWorkbenchChatModelID(id)
}

func validWorkbenchCatalogReasoning(levels []string) bool {
	order := []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}
	previous := -1
	for _, level := range levels {
		index := slices.Index(order, level)
		if index <= previous {
			return false
		}
		previous = index
	}
	return true
}

func validWorkbenchCatalogProfileModel(p WorkbenchModelProfile) bool {
	m := p.Model
	contextWindow := p.OfficialContextWindow
	if contextWindow == nil {
		contextWindow = p.MaxInputTokens
	}
	if m.ID != p.ID || m.DisplayName != p.DisplayName || contextWindow == nil || m.ContextWindow != *contextWindow ||
		m.DefaultMaxOutputTokens <= 0 || m.DefaultMaxOutputTokens > m.ContextWindow || m.Input == nil || m.Output == nil {
		return false
	}
	switch m.OutputLimitKind {
	case "", "fixed":
		if p.OfficialMaxOutputTokens == nil || m.MaxOutputTokens != *p.OfficialMaxOutputTokens ||
			m.MaxOutputTokens > m.ContextWindow || m.DefaultMaxOutputTokens > m.MaxOutputTokens {
			return false
		}
	case "unlimited", "not_published":
		if p.OfficialMaxOutputTokens != nil || m.MaxOutputTokens != 0 {
			return false
		}
	default:
		return false
	}
	for _, flag := range []*bool{
		m.SupportsReasoning, m.SupportsStreaming, m.RequiresMFJSToolSchema, m.SupportsToolCall,
		m.SupportsJSONSchemaOutput, m.SupportsNativeWebSearch, m.SupportsMidConversationSystem,
		m.Input.Text, m.Input.Image, m.Input.Video, m.Input.Audio, m.Input.PDF, m.Output.Text,
	} {
		if flag == nil {
			return false
		}
	}
	if !*m.SupportsStreaming || !*m.Input.Text || !*m.Output.Text || !validWorkbenchCatalogReasoning(m.ReasoningLevels) ||
		!slices.Contains(m.ReasoningLevels, m.DefaultReasoning) || (!*m.SupportsReasoning && !slices.Equal(m.ReasoningLevels, []string{"none"})) {
		return false
	}
	for _, effort := range m.ReasoningLevels {
		if effort != "none" && !slices.Contains(p.OfficialReasoningLevels, effort) {
			return false
		}
	}
	return true
}

func mergeWorkbenchProfileCatalog(imported []WorkbenchModelProfile) ([]WorkbenchModelProfile, error) {
	builtins := workbenchBuiltinProfiles()
	indices := make(map[string]int, len(builtins))
	owners := make(map[string]string, len(builtins))
	for i, profile := range builtins {
		indices[profile.ID] = i
		for _, alias := range profile.Aliases {
			owners[alias] = profile.ID
		}
	}
	seen := make(map[string]bool, len(imported))
	for i, profile := range imported {
		if seen[profile.ID] {
			return nil, invalidWorkbenchCatalogField(fmt.Sprintf("profiles[%d].id", i))
		}
		seen[profile.ID] = true
		aliases := make(map[string]bool, len(profile.Aliases))
		for _, alias := range profile.Aliases {
			if owner := owners[alias]; aliases[alias] || owner != "" && owner != profile.ID {
				return nil, invalidWorkbenchCatalogField(fmt.Sprintf("profiles[%d].aliases", i))
			}
			aliases[alias] = true
			owners[alias] = profile.ID
		}
		if at, exists := indices[profile.ID]; exists {
			original := builtins[at]
			if original.Source != profile.Source {
				return nil, invalidWorkbenchCatalogField(fmt.Sprintf("profiles[%d].source", i))
			}
			profile.Aliases = slices.Clone(profile.Aliases)
			for _, alias := range original.Aliases {
				if !aliases[alias] {
					profile.Aliases = append(profile.Aliases, alias)
				}
			}
			builtins[at] = profile
		} else {
			builtins = append(builtins, profile)
		}
	}
	return builtins, nil
}

func (s *WorkbenchAdminService) ExportModelProfileCatalog(ctx context.Context) (WorkbenchProfileCatalogDocument, error) {
	catalog, err := s.settings.workbenchProfileCatalog(ctx)
	if err != nil {
		return WorkbenchProfileCatalogDocument{}, err
	}
	return catalog.document(), nil
}

func (s *WorkbenchAdminService) ImportModelProfileCatalog(ctx context.Context, body []byte) (WorkbenchAdminModelProfiles, error) {
	document, err := parseWorkbenchProfileCatalog(body)
	if err != nil {
		return WorkbenchAdminModelProfiles{}, err
	}
	profiles, err := mergeWorkbenchProfileCatalog(document.Profiles)
	if err != nil {
		return WorkbenchAdminModelProfiles{}, err
	}
	record := workbenchProfileCatalogRecord{WorkbenchProfileCatalogDocument: document, ImportedAt: time.Now().UTC().Format(time.RFC3339)}
	raw, err := json.Marshal(record)
	if err != nil || len(raw) > WorkbenchProfileCatalogMaxBytes {
		return WorkbenchAdminModelProfiles{}, ErrWorkbenchProfileCatalogInvalid
	}
	return s.saveModelProfileCatalog(ctx, workbenchProfileCatalog{profiles: profiles, imported: &record, raw: string(raw)})
}

func (s *WorkbenchAdminService) ResetModelProfileCatalog(ctx context.Context) (WorkbenchAdminModelProfiles, error) {
	return s.saveModelProfileCatalog(ctx, workbenchProfileCatalog{profiles: workbenchBuiltinProfiles()})
}

type workbenchProfileCatalogRepository interface {
	SaveWorkbenchProfileCatalog(ctx context.Context, previous, next, configRevision string) error
}

func (s *WorkbenchAdminService) saveModelProfileCatalog(ctx context.Context, next workbenchProfileCatalog) (WorkbenchAdminModelProfiles, error) {
	cfg, current, err := s.settings.workbenchPolicy(ctx)
	if err != nil {
		return WorkbenchAdminModelProfiles{}, err
	}
	if next.raw == "" && current.raw == "" {
		return s.modelProfiles(cfg, current), nil
	}
	var routes map[string]workbenchModelRoute
	if cfg.ChatEnabled {
		routes, err = s.agent.adminWorkbenchModelRoutes(ctx, cfg.AgentGroupID)
		if err != nil {
			return WorkbenchAdminModelProfiles{}, err
		}
	}
	for _, selection := range cfg.Models {
		route, routable := routes[selection.ID]
		before, _ := workbenchChatModelInfo(selection, route, current.profiles)
		after, _ := workbenchChatModelInfo(selection, route, next.profiles)
		var field string
		switch {
		case before.profileModel != "" && before.profileModel != after.profileModel:
			field = "profile_id"
		case slices.Contains(before.ReasoningEfforts, selection.DefaultReasoning) && !slices.Contains(after.ReasoningEfforts, selection.DefaultReasoning):
			field = "default_reasoning"
		case selection.ProfileOverrides != nil && selection.ProfileOverrides.ReasoningEfforts != nil && !slices.Equal(before.ReasoningEfforts, after.ReasoningEfforts):
			field = "profile_overrides.reasoning_efforts"
		}
		if field == "" && validateWorkbenchProfileConfig(selection, route, routable, current.profiles) == nil {
			if err := validateWorkbenchProfileConfig(selection, route, routable, next.profiles); err != nil {
				field = infraerrors.FromError(err).Metadata["field"]
			}
		}
		if field == "" && after.ContextWindow != nil {
			limit := cfg.outputLimit(s.agent.cfg.MaxOutputTokens)
			if *after.ContextWindow <= workbenchOutputLimit(limit, after.MaxOutputTokens, selection.DefaultMaxOutputTokens) &&
				(before.ContextWindow == nil || *before.ContextWindow > workbenchOutputLimit(limit, before.MaxOutputTokens, selection.DefaultMaxOutputTokens)) {
				field = "official_context_window"
			}
		}
		if field != "" {
			return WorkbenchAdminModelProfiles{}, ErrWorkbenchProfileCatalogConflict.WithMetadata(map[string]string{
				"model_id": selection.ID, "field": field,
			})
		}
	}
	repo, ok := s.settings.settingRepo.(workbenchProfileCatalogRepository)
	if !ok {
		return WorkbenchAdminModelProfiles{}, errors.New("workbench profile catalog repository is not configured")
	}
	if err := repo.SaveWorkbenchProfileCatalog(ctx, current.raw, next.raw, cfg.revision); err != nil {
		return WorkbenchAdminModelProfiles{}, err
	}
	return s.modelProfiles(cfg, next), nil
}
