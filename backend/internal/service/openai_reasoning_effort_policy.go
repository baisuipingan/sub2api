package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	maxReasoningEffortMappings = 64
	maxReasoningEffortValueLen = 64
	maxReasoningEffortModelLen = 200

	// ReasoningEffortOverLimitDowngrade rewrites values above the ceiling.
	ReasoningEffortOverLimitDowngrade = "downgrade"
	// ReasoningEffortOverLimitDeny rejects the request when the ceiling is exceeded.
	ReasoningEffortOverLimitDeny = "deny"
	// ReasoningEffortMappingDeny is a mapping target that rejects the request
	// when the matching source reasoning effort is present.
	ReasoningEffortMappingDeny = "deny"
	// ReasoningEffortUnspecified is a group mapping source and requested-usage
	// label. It is never a model-facing effort value.
	ReasoningEffortUnspecified = "unspecified"
	OpenAIResponsesEffortPath  = "reasoning.effort"
	OpenAIChatEffortPath       = "reasoning_effort"
)

var openAIReasoningEffortValues = []string{"minimal", "low", "medium", "high", "xhigh", "max"}
var anthropicReasoningEffortValues = []string{"low", "medium", "high", "xhigh", "max"}

func normalizeReasoningEffortMappingSource(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "none") {
		return "none"
	}
	return NormalizeMaxReasoningEffort(raw)
}

func normalizeConfiguredEffortSource(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), ReasoningEffortUnspecified) {
		return ReasoningEffortUnspecified
	}
	return normalizeReasoningEffortMappingSource(raw)
}

func normalizeReasoningEffortMappingTarget(raw string) string {
	if isReasoningEffortMappingDeny(raw) {
		return ReasoningEffortMappingDeny
	}
	return NormalizeMaxReasoningEffort(raw)
}

func isReasoningEffortMappingDeny(raw string) bool {
	return strings.EqualFold(strings.TrimSpace(raw), ReasoningEffortMappingDeny)
}

type openAIReasoningEffortPolicyContextKey struct{}
type requestedReasoningEffortContextKey struct{}

type openAIReasoningEffortPolicy struct {
	maxEffort string
	overLimit string
	mappings  []ReasoningEffortMapping
}

// ReasoningEffortOverLimitError is returned when the effort after mapping
// exceeds the group's ceiling and the group denies over-limit requests.
type ReasoningEffortOverLimitError struct {
	Requested string
	Max       string
}

func (e *ReasoningEffortOverLimitError) Error() string {
	if e == nil {
		return "reasoning effort exceeds this group's limit"
	}
	requested := strings.TrimSpace(e.Requested)
	max := strings.TrimSpace(e.Max)
	if requested == "" && max == "" {
		return "reasoning effort exceeds this group's limit"
	}
	if requested == "" {
		return fmt.Sprintf("reasoning effort exceeds this group's limit of %q", max)
	}
	if max == "" {
		return fmt.Sprintf("reasoning effort %q exceeds this group's limit", requested)
	}
	return fmt.Sprintf("reasoning effort %q exceeds this group's limit of %q", requested, max)
}

// ReasoningEffortMappingDeniedError is returned when a matching group mapping
// has deny as its target.
type ReasoningEffortMappingDeniedError struct {
	Requested string
}

func (e *ReasoningEffortMappingDeniedError) Error() string {
	if e == nil {
		return "reasoning effort is denied by this group's mapping policy"
	}
	requested := strings.TrimSpace(e.Requested)
	if requested == "" {
		return "reasoning effort is denied by this group's mapping policy"
	}
	return fmt.Sprintf("reasoning effort %q is denied by this group's mapping policy", requested)
}

// IsReasoningEffortPolicyDenied reports whether err is a local reasoning-effort
// policy rejection (ceiling deny or mapping deny).
func IsReasoningEffortPolicyDenied(err error) bool {
	if err == nil {
		return false
	}
	var overLimit *ReasoningEffortOverLimitError
	if errors.As(err, &overLimit) {
		return true
	}
	var mappingDenied *ReasoningEffortMappingDeniedError
	return errors.As(err, &mappingDenied)
}

var reasoningEffortSeparatorRemover = strings.NewReplacer("-", "", "_", "", " ", "")

// NormalizeMaxReasoningEffort validates and canonicalizes a group policy value.
// Empty means that the group does not impose a ceiling.
func NormalizeMaxReasoningEffort(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = reasoningEffortSeparatorRemover.Replace(value)
	switch value {
	case "":
		return ""
	case "minimal":
		return "minimal"
	case "low":
		return "low"
	case "medium":
		return "medium"
	case "high":
		return "high"
	case "xhigh", "extrahigh":
		return "xhigh"
	case "max":
		return "max"
	default:
		return ""
	}
}

func reasoningEffortValuesForPlatform(platform string) []string {
	switch platform {
	case PlatformOpenAI, PlatformComposite:
		return openAIReasoningEffortValues
	case PlatformAnthropic:
		return anthropicReasoningEffortValues
	default:
		return nil
	}
}

func normalizeMaxReasoningEffortForPlatform(platform, raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}

	allowedValues := reasoningEffortValuesForPlatform(platform)
	if len(allowedValues) == 0 {
		return "", fmt.Errorf(
			"reasoning effort policy is only supported for platforms %q, %q, and %q",
			PlatformAnthropic,
			PlatformOpenAI,
			PlatformComposite,
		)
	}

	value := NormalizeMaxReasoningEffort(raw)
	for _, allowed := range allowedValues {
		if value == allowed {
			return value, nil
		}
	}
	return "", fmt.Errorf(
		"reasoning effort %q is not supported for platform %q; allowed values: %s",
		raw,
		platform,
		strings.Join(allowedValues, ", "),
	)
}

// NormalizeMaxReasoningEffortOverLimit canonicalizes the over-limit action.
// Empty means the historical default: automatically downgrade to the ceiling.
func NormalizeMaxReasoningEffortOverLimit(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ReasoningEffortOverLimitDowngrade:
		return ReasoningEffortOverLimitDowngrade
	case ReasoningEffortOverLimitDeny:
		return ReasoningEffortOverLimitDeny
	default:
		return ""
	}
}

func normalizeMaxReasoningEffortOverLimitForPlatform(platform, raw string) (string, error) {
	value := NormalizeMaxReasoningEffortOverLimit(raw)
	if value == "" {
		return "", fmt.Errorf(
			"reasoning effort over-limit action %q is not supported; allowed values: %s, %s",
			raw,
			ReasoningEffortOverLimitDowngrade,
			ReasoningEffortOverLimitDeny,
		)
	}
	if value == ReasoningEffortOverLimitDowngrade {
		return value, nil
	}
	if len(reasoningEffortValuesForPlatform(platform)) == 0 {
		return "", fmt.Errorf(
			"reasoning effort policy is only supported for platforms %q, %q, and %q",
			PlatformAnthropic,
			PlatformOpenAI,
			PlatformComposite,
		)
	}
	return value, nil
}

func reasoningEffortRank(raw string) (int, bool) {
	switch NormalizeMaxReasoningEffort(raw) {
	case "minimal":
		return 1, true
	case "low":
		return 2, true
	case "medium":
		return 3, true
	case "high":
		return 4, true
	case "xhigh":
		return 5, true
	case "max":
		return 6, true
	default:
		return 0, false
	}
}

func normalizeReasoningEffortMatchType(matchType, model string) (string, error) {
	model = strings.TrimSpace(model)
	matchType = strings.ToLower(strings.TrimSpace(matchType))
	if model == "" {
		return "", nil
	}
	switch matchType {
	case "", domain.ReasoningEffortMatchExact:
		return domain.ReasoningEffortMatchExact, nil
	case domain.ReasoningEffortMatchPrefix:
		return domain.ReasoningEffortMatchPrefix, nil
	case domain.ReasoningEffortMatchSuffix:
		return domain.ReasoningEffortMatchSuffix, nil
	default:
		return "", fmt.Errorf("invalid match_type %q", matchType)
	}
}

func reasoningEffortMappingDuplicateKey(from, matchType, model string) string {
	return from + "\x00" + matchType + "\x00" + strings.ToLower(strings.TrimSpace(model))
}

func requestModelMatchesReasoningEffortMapping(requestModel, matchType, mappingModel string) bool {
	scope := strings.ToLower(strings.TrimSpace(mappingModel))
	req := strings.ToLower(strings.TrimSpace(requestModel))
	switch matchType {
	case "":
		return true
	case domain.ReasoningEffortMatchExact:
		return scope != "" && scope == req
	case domain.ReasoningEffortMatchPrefix:
		return scope != "" && req != "" && strings.HasPrefix(req, scope)
	case domain.ReasoningEffortMatchSuffix:
		return scope != "" && req != "" && strings.HasSuffix(req, scope)
	default:
		return false
	}
}

func selectReasoningEffortMapping(mappings []ReasoningEffortMapping, from, requestModel string) (ReasoningEffortMapping, bool) {
	type candidate struct {
		mapping       ReasoningEffortMapping
		matchStrength int
		patternLen    int
		index         int
	}
	candidates := make([]candidate, 0, len(mappings))
	for i, mapping := range mappings {
		if normalizeConfiguredEffortSource(mapping.From) != from {
			continue
		}
		model := strings.TrimSpace(mapping.Model)
		matchType, err := normalizeReasoningEffortMatchType(mapping.MatchType, model)
		if err != nil {
			continue
		}
		if !requestModelMatchesReasoningEffortMapping(requestModel, matchType, model) {
			continue
		}
		strength := 1
		patternLen := 0
		switch matchType {
		case domain.ReasoningEffortMatchExact:
			strength = 3
		case domain.ReasoningEffortMatchPrefix, domain.ReasoningEffortMatchSuffix:
			strength = 2
			patternLen = len(strings.ToLower(model))
		}
		candidates = append(candidates, candidate{
			mapping:       mapping,
			matchStrength: strength,
			patternLen:    patternLen,
			index:         i,
		})
	}
	if len(candidates) == 0 {
		return ReasoningEffortMapping{}, false
	}
	best := candidates[0]
	for _, item := range candidates[1:] {
		if item.matchStrength != best.matchStrength {
			if item.matchStrength > best.matchStrength {
				best = item
			}
			continue
		}
		if item.patternLen != best.patternLen {
			if item.patternLen > best.patternLen {
				best = item
			}
			continue
		}
		if item.index < best.index {
			best = item
		}
	}
	return best.mapping, true
}

// NormalizeReasoningEffortMappings validates group mapping rules against the
// fixed effort values supported by the selected platform. Optional model scopes are
// canonicalized to exact/prefix/suffix match; empty type and model keep the
// global all-models rule.
func NormalizeReasoningEffortMappings(platform string, raw []ReasoningEffortMapping) ([]ReasoningEffortMapping, error) {
	if len(raw) > maxReasoningEffortMappings {
		return nil, fmt.Errorf("reasoning effort mappings cannot exceed %d entries", maxReasoningEffortMappings)
	}

	normalized := make([]ReasoningEffortMapping, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for i, mapping := range raw {
		from := normalizeConfiguredEffortSource(mapping.From)
		to := normalizeReasoningEffortMappingTarget(mapping.To)
		if from == "" || to == "" {
			return nil, fmt.Errorf("reasoning effort mapping %d contains an empty or unknown value", i+1)
		}
		if len(from) > maxReasoningEffortValueLen || len(to) > maxReasoningEffortValueLen {
			return nil, fmt.Errorf("reasoning effort mapping %d values cannot exceed %d characters", i+1, maxReasoningEffortValueLen)
		}
		if from == ReasoningEffortUnspecified {
			if platform != PlatformOpenAI && platform != PlatformComposite {
				return nil, fmt.Errorf("reasoning effort mapping %d: unspecified source requires an OpenAI or Composite group", i+1)
			}
		} else if from != "none" {
			if _, err := normalizeMaxReasoningEffortForPlatform(platform, from); err != nil {
				return nil, fmt.Errorf("reasoning effort mapping %d source: %w", i+1, err)
			}
		} else if len(reasoningEffortValuesForPlatform(platform)) == 0 {
			return nil, fmt.Errorf(
				"reasoning effort mapping %d source: reasoning effort policy is only supported for platforms %q and %q",
				i+1, PlatformOpenAI, PlatformComposite,
			)
		}
		if to != ReasoningEffortMappingDeny {
			if _, err := normalizeMaxReasoningEffortForPlatform(platform, to); err != nil {
				return nil, fmt.Errorf("reasoning effort mapping %d target: %w", i+1, err)
			}
		} else if len(reasoningEffortValuesForPlatform(platform)) == 0 {
			return nil, fmt.Errorf(
				"reasoning effort mapping %d target: reasoning effort policy is only supported for platforms %q, %q, and %q",
				i+1,
				PlatformAnthropic,
				PlatformOpenAI,
				PlatformComposite,
			)
		}
		model := strings.TrimSpace(mapping.Model)
		if len(model) > maxReasoningEffortModelLen {
			return nil, fmt.Errorf("reasoning effort mapping %d model cannot exceed %d characters", i+1, maxReasoningEffortModelLen)
		}
		matchType, err := normalizeReasoningEffortMatchType(mapping.MatchType, model)
		if err != nil {
			return nil, fmt.Errorf("reasoning effort mapping %d: %w", i+1, err)
		}
		key := reasoningEffortMappingDuplicateKey(from, matchType, model)
		if _, exists := seen[key]; exists {
			if model == "" {
				return nil, fmt.Errorf("duplicate reasoning effort mapping source %q", from)
			}
			return nil, fmt.Errorf("duplicate reasoning effort mapping source %q for %s model %q", from, matchType, strings.ToLower(model))
		}
		seen[key] = struct{}{}
		normalized = append(normalized, ReasoningEffortMapping{
			From:      from,
			To:        to,
			MatchType: matchType,
			Model:     model,
		})
	}
	return normalized, nil
}

// WithRequestedReasoningEffort stores the client-requested effort captured from
// the inbound body before group policy or model-family remapping.
func WithRequestedReasoningEffort(ctx context.Context, effort string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	effort = strings.TrimSpace(effort)
	if effort == "" {
		return ctx
	}
	return context.WithValue(ctx, requestedReasoningEffortContextKey{}, effort)
}

// RequestedReasoningEffortFromContext returns the inbound requested effort bound
// to ctx, or nil when none was captured.
func RequestedReasoningEffortFromContext(ctx context.Context) *string {
	if ctx == nil {
		return nil
	}
	value, ok := ctx.Value(requestedReasoningEffortContextKey{}).(string)
	if !ok {
		return nil
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}

// WithOpenAIReasoningEffortPolicy binds a group policy to a request after its
// concrete target platform has been resolved to OpenAI. The policy is copied so
// retries and asynchronous forwarding cannot observe later slice mutations.
func WithOpenAIReasoningEffortPolicy(ctx context.Context, maxEffort string, mappings []ReasoningEffortMapping, overLimit string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	policy := openAIReasoningEffortPolicy{
		maxEffort: maxEffort,
		overLimit: overLimit,
		mappings:  append([]ReasoningEffortMapping(nil), mappings...),
	}
	return context.WithValue(ctx, openAIReasoningEffortPolicyContextKey{}, policy)
}

// WithOpenAIReasoningEffortPolicyForMessages preserves ordinary bridge defaults,
// but retains ceilings and none mappings for explicitly disabled thinking.
func WithOpenAIReasoningEffortPolicyForMessages(ctx context.Context, body []byte, maxEffort string, mappings []ReasoningEffortMapping, overLimit string) context.Context {
	effort := gjson.GetBytes(body, "output_config.effort")
	if effort.Type != gjson.String || strings.TrimSpace(effort.String()) == "" {
		if gjson.GetBytes(body, "thinking.type").String() != "disabled" {
			maxEffort = ""
		}
		noneMappings := make([]ReasoningEffortMapping, 0, len(mappings))
		for _, mapping := range mappings {
			if normalizeReasoningEffortMappingSource(mapping.From) == "none" {
				noneMappings = append(noneMappings, mapping)
			}
		}
		mappings = noneMappings
	}
	return WithOpenAIReasoningEffortPolicy(ctx, maxEffort, mappings, overLimit)
}

// ApplyOpenAIReasoningEffortPolicyFromContext applies a policy previously bound
// to the request. An unbound request is returned byte-for-byte unchanged.
func ApplyOpenAIReasoningEffortPolicyFromContext(ctx context.Context, body []byte) ([]byte, bool, error) {
	if ctx == nil {
		return body, false, nil
	}
	policy, ok := ctx.Value(openAIReasoningEffortPolicyContextKey{}).(openAIReasoningEffortPolicy)
	if !ok {
		return body, false, nil
	}
	return ApplyOpenAIReasoningEffortPolicy(body, policy.maxEffort, policy.mappings, policy.overLimit)
}

func mapReasoningEffort(raw string, mappings []ReasoningEffortMapping, requestModel string) (string, bool) {
	value := strings.TrimSpace(raw)
	canonical := normalizeReasoningEffortMappingSource(value)
	if canonical == "" {
		return value, false
	}
	mapping, ok := selectReasoningEffortMapping(mappings, canonical, requestModel)
	if !ok {
		return value, false
	}
	return strings.TrimSpace(mapping.To), true
}

func sanitizeGroupReasoningEffortPolicy(group *Group) {
	if group == nil {
		return
	}
	maxEffort, maxErr := normalizeMaxReasoningEffortForPlatform(group.Platform, group.MaxReasoningEffort)
	mappings, mappingsErr := NormalizeReasoningEffortMappings(group.Platform, group.ReasoningEffortMappings)
	overLimit := NormalizeMaxReasoningEffortOverLimit(group.MaxReasoningEffortOverLimit)
	if maxErr != nil {
		maxEffort = ""
	}
	if mappingsErr != nil {
		mappings = []ReasoningEffortMapping{}
	}
	if overLimit == "" || (group.Platform != PlatformAnthropic && group.Platform != PlatformOpenAI && group.Platform != PlatformComposite) {
		overLimit = ReasoningEffortOverLimitDowngrade
	}
	group.MaxReasoningEffort = maxEffort
	group.MaxReasoningEffortOverLimit = overLimit
	group.ReasoningEffortMappings = mappings
}

// ApplyReasoningEffortPolicy applies one mapping (optionally scoped to
// the request model by exact name, prefix, or suffix) and then either caps
// known effort levels or rejects the request when the group is configured to
// deny values above the ceiling. A mapping whose target is deny rejects the
// request when that source value is present. Omitted values remain untouched
// so upstream defaults stay in control. It understands both OpenAI and
// Anthropic request field shapes, including Responses input[] configuration_update
// items used by Codex CLI for mid-session reasoning effort updates.
func ApplyReasoningEffortPolicy(body []byte, maxEffort string, mappings []ReasoningEffortMapping, overLimit string) ([]byte, bool, error) {
	result, changed, _, err := applyReasoningEffortPolicy(body, maxEffort, mappings, overLimit, "", "", false)
	return result, changed, err
}

// ApplyOpenAIReasoningEffortPolicyForFormat also applies an explicitly configured
// default. defaulted reports that the gateway supplied a previously absent effort.
func ApplyOpenAIReasoningEffortPolicyForFormat(body []byte, maxEffort string, mappings []ReasoningEffortMapping, overLimit, effortPath string) (updated []byte, changed, defaulted bool, err error) {
	return applyReasoningEffortPolicy(body, maxEffort, mappings, overLimit, effortPath, "", false)
}

func applyReasoningEffortPolicy(body []byte, maxEffort string, mappings []ReasoningEffortMapping, overLimit, effortPath, modelOverride string, gpt63PersistentOnly bool) ([]byte, bool, bool, error) {
	maxRank, hasMax := reasoningEffortRank(maxEffort)
	if len(body) == 0 || (!hasMax && len(mappings) == 0) {
		return body, false, false, nil
	}
	requestModel := strings.TrimSpace(modelOverride)
	if requestModel == "" {
		requestModel = strings.TrimSpace(gjson.GetBytes(body, "model").String())
	}
	deny := hasMax && NormalizeMaxReasoningEffortOverLimit(overLimit) == ReasoningEffortOverLimitDeny
	canonicalMax := NormalizeMaxReasoningEffort(maxEffort)
	limit := func(effective string) (string, error) {
		rank, recognized := reasoningEffortRank(effective)
		if !recognized {
			return effective, nil
		}
		effective = NormalizeMaxReasoningEffort(effective)
		if !hasMax || rank <= maxRank {
			return effective, nil
		}
		if deny {
			return "", &ReasoningEffortOverLimitError{Requested: effective, Max: canonicalMax}
		}
		return canonicalMax, nil
	}

	evaluateEffort := func(original string) (string, error) {
		if isGPT63PersistentEffort(requestModel, original) && hasMax {
			if deny {
				return "", &ReasoningEffortOverLimitError{Requested: "disabled", Max: canonicalMax}
			}
			return canonicalMax, nil
		}
		if gpt63PersistentOnly {
			return original, nil
		}
		effective, mapped := mapReasoningEffort(original, mappings, requestModel)
		if mapped && isReasoningEffortMappingDeny(effective) {
			requested := normalizeReasoningEffortMappingSource(original)
			if requested == "" {
				requested = original
			}
			return "", &ReasoningEffortMappingDeniedError{Requested: requested}
		}
		return limit(effective)
	}

	result := body
	changed := false
	unspecified := effortPath == OpenAIResponsesEffortPath || effortPath == OpenAIChatEffortPath
	for _, path := range []string{OpenAIResponsesEffortPath, OpenAIChatEffortPath, "output_config.effort"} {
		field := gjson.GetBytes(result, path)
		if field.Type == gjson.Null {
			continue
		}
		if field.Type != gjson.String {
			unspecified = false
			continue
		}
		original := strings.TrimSpace(field.String())
		if original == "" {
			continue
		}
		unspecified = false

		effective, err := evaluateEffort(original)
		if err != nil {
			return body, false, false, err
		}
		if effective == original {
			continue
		}

		updated, err := sjson.SetBytes(result, path, effective)
		if err != nil {
			continue
		}
		result = updated
		changed = true
	}

	// 公开 Responses API 用独立的持久推理配置，降档时不能同时保留该配置和固定档位。
	const persistentPath = "reasoning.experimental.persistent"
	persistent := gjson.GetBytes(result, persistentPath).IsObject()
	if persistent {
		unspecified = false
	}
	if persistent && hasMax && openai.GPT63ModelID(requestModel) != "" {
		if deny {
			return body, false, false, &ReasoningEffortOverLimitError{Requested: "persistent", Max: canonicalMax}
		}
		updated, err := sjson.DeleteBytes(result, persistentPath)
		if err != nil {
			return body, false, false, err
		}
		if len(gjson.GetBytes(updated, "reasoning.experimental").Map()) == 0 {
			updated, err = sjson.DeleteBytes(updated, "reasoning.experimental")
			if err != nil {
				return body, false, false, err
			}
		}
		result, err = sjson.SetBytes(updated, "reasoning.effort", canonicalMax)
		if err != nil {
			return body, false, false, err
		}
		changed = true
	}

	if bytes.Contains(result, []byte(responsesConfigurationUpdate)) || JSONMayEscapePlainASCII(result) {
		input := parseRawJSONView(result).Get("input")
		if input.IsArray() {
			// Codex CLI durably appends configuration_update items to input[] across
			// turns without removing prior updates until compaction. Evaluate only the
			// latest recognized update so superseded historical entries neither lock
			// out a compliant turn under deny nor mutate prompt-cache prefixes under
			// downgrade, while trailing empty/unrecognized strings cannot shadow an
			// active disallowed effort.
			lastIdx := -1
			lastEffort := ""
			idx := 0
			input.ForEach(func(_, item gjson.Result) bool {
				curIdx := idx
				idx++
				if item.Get("type").Str != responsesConfigurationUpdate {
					return true
				}
				field := item.Get("reasoning.effort")
				if !field.Exists() || field.Type != gjson.String {
					return true
				}
				original := strings.TrimSpace(field.String())
				if original == "" {
					return true
				}
				unspecified = false
				if normalizeReasoningEffortMappingSource(original) != "" || isGPT63PersistentEffort(requestModel, original) {
					lastIdx = curIdx
					lastEffort = original
				}
				return true
			})
			if lastIdx >= 0 {
				effective, err := evaluateEffort(lastEffort)
				if err != nil {
					return body, false, false, err
				}
				if effective != lastEffort {
					updated, err := sjson.SetBytes(result, fmt.Sprintf("input.%d.reasoning.effort", lastIdx), effective)
					if err == nil {
						result = updated
						changed = true
					}
				}
			}
		}
	}

	if !unspecified || len(mappings) == 0 {
		return result, changed, false, nil
	}
	rule, ok := selectReasoningEffortMapping(mappings, ReasoningEffortUnspecified, requestModel)
	if !ok || deriveOpenAIReasoningEffortFromModel(requestModel) != "" {
		return result, changed, false, nil
	}
	if effortPath == OpenAIChatEffortPath && isResponsesShapedChatRequest(body) {
		effortPath = OpenAIResponsesEffortPath
	}
	if effortPath == OpenAIResponsesEffortPath {
		reasoning := gjson.GetBytes(body, "reasoning")
		if reasoning.Type != gjson.Null && !reasoning.IsObject() {
			return result, changed, false, nil
		}
		// Earlier OpenAI models use pro mode as an explicit request for max.
		if strings.EqualFold(strings.TrimSpace(reasoning.Get("mode").Str), "pro") && !isOpenAIGPT6Model(requestModel) {
			return result, changed, false, nil
		}
	}
	if isReasoningEffortMappingDeny(rule.To) {
		return body, false, false, &ReasoningEffortMappingDeniedError{Requested: ReasoningEffortUnspecified}
	}
	effective, err := limit(rule.To)
	if err != nil {
		return body, false, false, err
	}
	updated, err := sjson.SetBytes(result, effortPath, effective)
	if err != nil {
		return body, false, false, err
	}
	return updated, true, true, nil
}

func applyOpenAIWSReasoningEffortPolicy(payload []byte, hooks *OpenAIWSIngressHooks, fallbackModel string) ([]byte, *string, error) {
	model := strings.TrimSpace(gjson.GetBytes(payload, "model").String())
	if model == "" {
		model = fallbackModel
	}
	requested := CanonicalRequestedReasoningEffort(payload, model)
	if hooks == nil || (hooks.MaxReasoningEffort == "" && len(hooks.ReasoningEffortMappings) == 0) {
		return payload, requested, nil
	}
	frameType := gjson.GetBytes(payload, "type").String()
	if frameType != "" && frameType != "response.create" {
		return payload, requested, nil
	}
	capped, _, defaulted, err := applyReasoningEffortPolicy(payload, hooks.MaxReasoningEffort, hooks.ReasoningEffortMappings, hooks.MaxReasoningEffortOverLimit, OpenAIResponsesEffortPath, model, false)
	if err != nil {
		return payload, requested, err
	}
	if defaulted {
		requested = optionalTrimmedStringPtr(ReasoningEffortUnspecified)
	}
	return capped, requested, nil
}

// enforceOpenAIWSGPT63PersistentCeiling enforces max_reasoning_effort on GPT-6.3
// Persistent mode ("disabled") once the frame's effective model is resolved
// (after session-model inheritance or channel/account model_mapping).
func enforceOpenAIWSGPT63PersistentCeiling(payload []byte, model string, hooks *OpenAIWSIngressHooks) ([]byte, error) {
	normalized, err := normalizeGPT63ResponsesRequest(payload, model)
	if err != nil {
		return payload, err
	}
	payload = normalized
	if hooks == nil || strings.TrimSpace(hooks.MaxReasoningEffort) == "" || openai.GPT63ModelID(model) == "" {
		return payload, nil
	}
	capped, changed, _, err := applyReasoningEffortPolicy(payload, hooks.MaxReasoningEffort, nil, hooks.MaxReasoningEffortOverLimit, "", model, true)
	if err != nil {
		return payload, err
	}
	if changed {
		return capped, nil
	}
	return payload, nil
}

// enforceOpenAIGPT63PersistentCeilingFromContext enforces the group's
// max_reasoning_effort ceiling on GPT-6.3 Persistent mode ("disabled") once
// upstreamModel is resolved (after channel/account model_mapping), without
// re-applying ReasoningEffortMappings.
func enforceOpenAIGPT63PersistentCeilingFromContext(ctx context.Context, account *Account, upstreamModel string, body []byte) ([]byte, bool, error) {
	if account == nil || account.Platform != PlatformOpenAI || openai.GPT63ModelID(upstreamModel) == "" {
		return body, false, nil
	}
	maxEffort, overLimit := "", ""
	if ctx != nil {
		if policy, ok := ctx.Value(openAIReasoningEffortPolicyContextKey{}).(openAIReasoningEffortPolicy); ok {
			maxEffort, overLimit = policy.maxEffort, policy.overLimit
		} else if group, _ := ctx.Value(ctxkey.Group).(*Group); IsGroupContextValid(group) &&
			(group.Platform == PlatformOpenAI || group.Platform == PlatformComposite || group.Platform == PlatformAnthropic) {
			maxEffort, overLimit = group.MaxReasoningEffort, group.MaxReasoningEffortOverLimit
		}
	}
	if strings.TrimSpace(maxEffort) == "" {
		return body, false, nil
	}
	result, changed, _, err := applyReasoningEffortPolicy(body, maxEffort, nil, overLimit, "", upstreamModel, true)
	return result, changed, err
}

// ApplyOpenAIReasoningEffortPolicy is retained for OpenAI forwarding callers.
func ApplyOpenAIReasoningEffortPolicy(body []byte, maxEffort string, mappings []ReasoningEffortMapping, overLimit string) ([]byte, bool, error) {
	return ApplyReasoningEffortPolicy(body, maxEffort, mappings, overLimit)
}

// isGPT63PersistentEffort reports Codex CLI's wire value ("disabled") for
// GPT-6.3 Persistent mode, which runs beyond fixed reasoning ceilings.
func isGPT63PersistentEffort(model, effort string) bool {
	return openai.GPT63ModelID(model) != "" && strings.EqualFold(strings.TrimSpace(effort), "disabled")
}
