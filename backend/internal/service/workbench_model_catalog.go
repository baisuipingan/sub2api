package service

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// WorkbenchModelCatalog reads configured public IDs only. It never discovers
// upstream models, creates credentials, or infers executable model capabilities.
type WorkbenchModelCatalog interface {
	ModelsForGroup(context.Context, *Group) ([]string, error)
}

type workbenchModelChannelReader interface {
	GetChannelForGroup(context.Context, int64) (*Channel, error)
}

type workbenchConfiguredModelCatalog struct {
	accounts AccountRepository
	routes   CompositeModelRouteRepository
	channels workbenchModelChannelReader
}

type workbenchChatModelCatalog struct {
	base *workbenchConfiguredModelCatalog
}

type workbenchModelRoute struct {
	protocol                workbenchProtocol
	nativeResponses         bool
	nativeResponsesProvider string
	upstreamModel           string
}

func NewWorkbenchChatModelCatalog(accounts AccountRepository, routes CompositeModelRouteRepository, channels *ChannelService) WorkbenchModelCatalog {
	base := &workbenchConfiguredModelCatalog{accounts: accounts, routes: routes}
	if channels != nil {
		base.channels = channels
	}
	return &workbenchChatModelCatalog{base: base}
}

func (s *workbenchChatModelCatalog) ModelsForGroup(ctx context.Context, group *Group) ([]string, error) {
	routes, err := s.modelRoutes(ctx, group)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(routes))
	for id := range routes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func (s *workbenchChatModelCatalog) modelRoutes(ctx context.Context, group *Group) (map[string]workbenchModelRoute, error) {
	out := make(map[string]workbenchModelRoute)
	preference := []workbenchModelRoute{
		{protocol: workbenchProtocolResponses},
		{protocol: workbenchProtocolChatCompletions},
		{protocol: workbenchProtocolResponses, nativeResponses: true},
		{protocol: workbenchProtocolAnthropic},
		{protocol: workbenchProtocolGemini},
	}
	for _, route := range preference {
		models, err := s.base.workbenchEndpointRoutes(ctx, group, workbenchProtocolEndpoint(route.protocol), route.nativeResponses)
		if err != nil {
			return nil, err
		}
		for id, target := range models {
			target.protocol = route.protocol
			out[id] = target
		}
	}
	return out, nil
}

func workbenchProtocolEndpoint(protocol workbenchProtocol) string {
	switch protocol {
	case workbenchProtocolChatCompletions:
		return CompositeRouteEndpointChatCompletions
	case workbenchProtocolResponses:
		return CompositeRouteEndpointResponses
	case workbenchProtocolAnthropic:
		return CompositeRouteEndpointMessages
	case workbenchProtocolGemini:
		return CompositeRouteEndpointGemini
	default:
		return ""
	}
}

// WorkbenchNativeResponsesCapability is shared by the model directory and
// gateway so new turns only admit the native Responses upstreams they advertise.
func WorkbenchNativeResponsesCapability(platform string) OpenAIEndpointCapability {
	switch platform {
	case PlatformOpenAI:
		return OpenAIEndpointCapabilityResponses
	case PlatformDeepseek:
		return OpenAIEndpointCapabilityWorkbenchDeepSeekResponses
	default:
		return ""
	}
}

func (s *workbenchConfiguredModelCatalog) workbenchEndpointModels(ctx context.Context, group *Group, endpoint string, requireNativeResponses bool) ([]string, error) {
	routes, err := s.workbenchEndpointRoutes(ctx, group, endpoint, requireNativeResponses)
	if err != nil {
		return nil, err
	}
	models := make([]string, 0, len(routes))
	for model := range routes {
		models = append(models, model)
	}
	sort.Strings(models)
	return models, nil
}

func (s *workbenchConfiguredModelCatalog) workbenchEndpointRoutes(ctx context.Context, group *Group, endpoint string, requireNativeResponses bool) (map[string]workbenchModelRoute, error) {
	if s == nil || s.accounts == nil || group == nil || group.ID <= 0 {
		return nil, errors.New("workbench model catalog unavailable")
	}
	platforms := []string{PlatformOpenAI}
	if endpoint == CompositeRouteEndpointChatCompletions {
		platforms = []string{group.Platform}
	}
	if group.Platform == PlatformComposite {
		platforms = domain.ConcretePlatformIDs()
	} else if endpoint == CompositeRouteEndpointGemini {
		if group.Platform != PlatformGemini {
			return nil, nil
		}
		platforms = []string{PlatformGemini}
	} else {
		switch endpoint {
		case CompositeRouteEndpointResponses:
			if group.Platform != PlatformOpenAI {
				return nil, nil
			}
		case CompositeRouteEndpointMessages:
			if group.Platform != PlatformAnthropic {
				return nil, nil
			}
			platforms = []string{PlatformAnthropic}
		}
	}
	// 配置目录不能随限流、过载等临时健康状态变动，也不能查询失败后补全平台默认列表。
	accounts, err := s.accounts.ListModelAvailabilityCandidates(ctx, &group.ID, platforms, false)
	if err != nil {
		return nil, err
	}
	var routes []CompositeModelRoute
	if group.Platform == PlatformComposite {
		if s.routes == nil {
			return nil, errors.New("workbench composite model catalog unavailable")
		}
		routes, err = s.routes.ListByGroup(ctx, group.ID, false)
		if err != nil {
			return nil, err
		}
		enabled := make([]CompositeModelRoute, 0, len(routes))
		for _, route := range routes {
			if route.Enabled && route.GroupID == group.ID {
				enabled = append(enabled, route)
			}
		}
		routes = enabled
	}
	// Read channel configuration once and propagate reported read errors instead
	// of using mapping helpers that intentionally fail open. Existing channel
	// cache semantics still apply to this configuration snapshot.
	var channel *Channel
	var channelSnapshot *channelCache
	if s.channels != nil {
		channel, err = s.channels.GetChannelForGroup(ctx, group.ID)
		if err != nil {
			return nil, err
		}
		if channel != nil {
			channelSnapshot = populateChannelCache([]Channel{*channel}, map[int64]string{group.ID: group.Platform})
			channel = channelSnapshot.channelByGroupID[group.ID]
		}
	}
	candidates := make(map[string]struct{})
	add := func(model string) {
		if validWorkbenchLabel(model, 128) && !strings.ContainsAny(model, " *?\\") {
			candidates[model] = struct{}{}
		}
	}
	if channel != nil {
		for _, platform := range matchingPlatforms(group.Platform) {
			for public, target := range channel.ModelMapping[platform] {
				if strings.TrimSpace(target) != "" {
					add(public)
				}
			}
		}
	}
	for i := range accounts {
		account := &accounts[i]
		if group.Platform != PlatformComposite && account.Platform != group.Platform {
			continue
		}
		for public, target := range stringMappingFromRaw(account.Credentials["model_mapping"]) {
			if strings.TrimSpace(target) != "" {
				add(public)
			}
		}
		// 已持久快照只提供有限候选；其上游映射目标仍须通过下面的公开请求路由校验。
		if snapshot := account.GetUpstreamModelMetadataSnapshot(); snapshot != nil {
			for model := range snapshot.Models {
				add(model)
			}
		}
	}
	for _, route := range routes {
		if route.Enabled && normalizeCompositeRouteMatchType(route.MatchType) == CompositeRouteMatchExact &&
			(normalizeCompositeRouteEndpoint(route.Endpoint) == endpoint || normalizeCompositeRouteEndpoint(route.Endpoint) == CompositeRouteEndpointAny) {
			add(route.PublicModel)
		}
	}
	// 通配规则不是具体 ID；显式白名单可提供具体名称，但不能绕过实际账号/路由校验。
	if group.ModelAllowlistEnabled() {
		for _, model := range group.ModelAllowlist.Models {
			add(model)
		}
	}
	models := make([]string, 0, len(candidates))
	modelRoutes := make(map[string]workbenchModelRoute, len(candidates))
	// These scheduler predicates inspect only persistent account/model policy;
	// using them does not select an account or issue an upstream request.
	modelSupport := &GatewayService{}
	for model := range candidates {
		platform, target := group.Platform, model
		requestCtx := ctx
		if group.Platform == PlatformComposite {
			decision := publicCompositeModelTarget(model, accounts, routes, endpoint)
			if !decision.Matched || decision.TargetPlatform == PlatformTypeSafe {
				continue
			}
			platform, target = decision.TargetPlatform, decision.UpstreamModel
			requestCtx = WithCompositeRouteDecision(ctx, decision)
		}
		var capability OpenAIEndpointCapability
		if endpoint == CompositeRouteEndpointResponses && requireNativeResponses {
			capability = WorkbenchNativeResponsesCapability(platform)
			if capability == "" {
				continue
			}
		}
		if endpoint == CompositeRouteEndpointGemini && (platform != PlatformGemini || !IsSafeGeminiModelPathSegment(model)) ||
			endpoint == CompositeRouteEndpointMessages && (platform != PlatformAnthropic || group.ClaudeCodeOnly) ||
			endpoint == CompositeRouteEndpointResponses && !requireNativeResponses && platform != PlatformOpenAI {
			continue
		}
		if isCodexDedicatedMediaModel(target) {
			continue
		}
		forwardTarget := target
		var channelPolicy *channelLookup
		if channel != nil {
			channelPolicy = &channelLookup{cache: channelSnapshot, channel: channel, platform: channelLookupPlatform(requestCtx, group.Platform)}
			mapping := resolveMapping(channelPolicy, group.ID, target)
			forwardTarget = mapping.MappedModel
		}
		if strings.TrimSpace(forwardTarget) == "" || isCodexDedicatedMediaModel(forwardTarget) {
			continue
		}
		// OpenAI-compatible Responses handlers select against the channel-mapped
		// model. Native handlers select first, then apply the channel to the body.
		usesOpenAIGateway := domain.UsesOpenAIGateway(platform)
		if usesOpenAIGateway {
			target = forwardTarget
		}
		if channelPolicy != nil {
			// Match the actual scheduler's precheck input. OpenAI handlers have
			// already rewritten the request before entering that scheduler.
			mapping := resolveMapping(channelPolicy, group.ID, target)
			billingModel := billingModelForRestriction(mapping.BillingModelSource, target, mapping.MappedModel)
			if billingModel != "" && checkRestricted(channelPolicy, group.ID, billingModel) {
				continue
			}
		}
		useMixed := platform == PlatformAnthropic || platform == PlatformGemini
		for i := range accounts {
			account := &accounts[i]
			if endpoint == CompositeRouteEndpointMessages && !supportsWorkbenchAnthropicMessages(account) {
				continue
			}
			if capability != "" && !account.SupportsOpenAIEndpointCapability(capability) {
				continue
			}
			if !modelSupport.isAccountAllowedForPlatform(account, platform, useMixed) ||
				(group.RequirePrivacySet && !account.IsPrivacySet()) ||
				!modelSupport.isModelSupportedByAccountWithContext(requestCtx, account, target) {
				continue
			}
			mapped := resolveAccountUpstreamModel(account, forwardTarget)
			pricingTarget := resolveAccountUpstreamModel(account, target)
			if usesOpenAIGateway {
				mapped = resolveOpenAIAccountUpstreamModelForRequest(account, forwardTarget, false)
				pricingTarget = mapped
			}
			if strings.TrimSpace(mapped) == "" || isCodexDedicatedMediaModel(mapped) {
				continue
			}
			if channelPolicy != nil && channel.BillingModelSource == BillingModelSourceUpstream && checkRestricted(channelPolicy, group.ID, pricingTarget) {
				continue
			}
			previous, seen := modelRoutes[model]
			if !seen {
				models = append(models, model)
				previous = workbenchModelRoute{nativeResponses: requireNativeResponses, upstreamModel: mapped}
				if capability == OpenAIEndpointCapabilityWorkbenchDeepSeekResponses {
					previous.nativeResponsesProvider = PlatformDeepseek
				}
			} else if previous.upstreamModel != mapped {
				previous.upstreamModel = ""
			}
			modelRoutes[model] = previous
		}
	}
	sort.Strings(models)
	validIDs := make(map[string]struct{}, len(models))
	for _, model := range models {
		validIDs[model] = struct{}{}
	}
	filtered := FilterCodexModelIDsForGroup(models, group)
	result := make(map[string]workbenchModelRoute, len(filtered))
	for _, listed := range filtered {
		// 通用白名单输出沿用条目的大小写，但映射和聚合路由区分大小写。
		// 目录只返回已经验证可路由的原始 ID，避免将可调用别名改成另一个请求。
		if _, ok := validIDs[listed]; ok {
			result[listed] = modelRoutes[listed]
			continue
		}
		for _, model := range models {
			if strings.EqualFold(listed, model) {
				result[model] = modelRoutes[model]
				break
			}
		}
	}
	return result, nil
}

// imageRoutes 专门用于工作台收集当前分组可路由的原生生图模型（不走 Codex 对话模型的媒体剔除过滤）。
func (s *workbenchChatModelCatalog) imageRoutes(ctx context.Context, group *Group) (map[string]workbenchModelRoute, error) {
	if s == nil || s.base == nil || s.base.accounts == nil || group == nil || group.ID <= 0 {
		return nil, errors.New("workbench image model catalog unavailable")
	}
	platforms := []string{group.Platform}
	if group.Platform == PlatformComposite {
		platforms = domain.ConcretePlatformIDs()
	}
	accounts, err := s.base.accounts.ListModelAvailabilityCandidates(ctx, &group.ID, platforms, false)
	if err != nil {
		return nil, err
	}
	var routes []CompositeModelRoute
	if group.Platform == PlatformComposite {
		if s.base.routes == nil {
			return nil, errors.New("workbench composite model catalog unavailable")
		}
		allRoutes, err := s.base.routes.ListByGroup(ctx, group.ID, false)
		if err != nil {
			return nil, err
		}
		for _, route := range allRoutes {
			if route.Enabled && route.GroupID == group.ID {
				routes = append(routes, route)
			}
		}
	}
	var channel *Channel
	var channelSnapshot *channelCache
	if s.base.channels != nil {
		channel, err = s.base.channels.GetChannelForGroup(ctx, group.ID)
		if err != nil {
			return nil, err
		}
		if channel != nil {
			channelSnapshot = populateChannelCache([]Channel{*channel}, map[int64]string{group.ID: group.Platform})
			channel = channelSnapshot.channelByGroupID[group.ID]
		}
	}

	candidates := make(map[string]struct{})
	add := func(model string) {
		trimmed := strings.TrimSpace(model)
		if validWorkbenchLabel(trimmed, 128) && !strings.ContainsAny(trimmed, " *?\\") && isWorkbenchImageModelID(trimmed) {
			candidates[trimmed] = struct{}{}
		}
	}
	if channel != nil {
		for _, platform := range matchingPlatforms(group.Platform) {
			for public, target := range channel.ModelMapping[platform] {
				if strings.TrimSpace(target) != "" {
					add(public)
				}
			}
		}
	}
	for i := range accounts {
		account := &accounts[i]
		if group.Platform != PlatformComposite && account.Platform != group.Platform {
			continue
		}
		for public, target := range stringMappingFromRaw(account.Credentials["model_mapping"]) {
			if strings.TrimSpace(target) != "" {
				add(public)
			}
		}
		if snapshot := account.GetUpstreamModelMetadataSnapshot(); snapshot != nil {
			for model := range snapshot.Models {
				add(model)
			}
		}
	}
	for _, route := range routes {
		if route.Enabled && normalizeCompositeRouteMatchType(route.MatchType) == CompositeRouteMatchExact {
			add(route.PublicModel)
		}
	}
	if group.ModelAllowlistEnabled() {
		for _, model := range group.ModelAllowlist.Models {
			add(model)
		}
	}

	modelSupport := &GatewayService{}
	out := make(map[string]workbenchModelRoute)
	var validModels []string
	for model := range candidates {
		platform, target := group.Platform, model
		requestCtx := ctx
		if group.Platform == PlatformComposite {
			decision := publicCompositeModelTarget(model, accounts, routes, CompositeRouteEndpointAny)
			if !decision.Matched || decision.TargetPlatform == PlatformTypeSafe {
				continue
			}
			platform, target = decision.TargetPlatform, decision.UpstreamModel
			requestCtx = WithCompositeRouteDecision(ctx, decision)
		}
		forwardTarget := target
		var channelPolicy *channelLookup
		if channel != nil {
			channelPolicy = &channelLookup{cache: channelSnapshot, channel: channel, platform: channelLookupPlatform(requestCtx, group.Platform)}
			mapping := resolveMapping(channelPolicy, group.ID, target)
			forwardTarget = mapping.MappedModel
		}
		if strings.TrimSpace(forwardTarget) == "" {
			continue
		}
		if domain.UsesOpenAIGateway(platform) {
			target = forwardTarget
		}
		if channelPolicy != nil {
			mapping := resolveMapping(channelPolicy, group.ID, target)
			billingModel := billingModelForRestriction(mapping.BillingModelSource, target, mapping.MappedModel)
			if billingModel != "" && checkRestricted(channelPolicy, group.ID, billingModel) {
				continue
			}
		}
		for i := range accounts {
			account := &accounts[i]
			if !modelSupport.isAccountAllowedForPlatform(account, platform, false) ||
				(group.RequirePrivacySet && !account.IsPrivacySet()) ||
				!modelSupport.isModelSupportedByAccountWithContext(requestCtx, account, target) {
				continue
			}
			mapped := resolveAccountUpstreamModel(account, forwardTarget)
			if domain.UsesOpenAIGateway(platform) {
				mapped = resolveOpenAIAccountUpstreamModelForRequest(account, forwardTarget, false)
			}
			if strings.TrimSpace(mapped) == "" {
				continue
			}
			if channelPolicy != nil && channel.BillingModelSource == BillingModelSourceUpstream && checkRestricted(channelPolicy, group.ID, mapped) {
				continue
			}
			if _, exists := out[model]; !exists {
				validModels = append(validModels, model)
				out[model] = workbenchModelRoute{upstreamModel: mapped}
			}
		}
	}
	if group.ModelAllowlistEnabled() {
		allowedSet := make(map[string]struct{})
		for _, listed := range group.ModelAllowlist.FilterForListing(validModels) {
			allowedSet[listed] = struct{}{}
		}
		filtered := make(map[string]workbenchModelRoute, len(allowedSet))
		for k, v := range out {
			if _, ok := allowedSet[k]; ok {
				filtered[k] = v
			}
		}
		return filtered, nil
	}
	return out, nil
}

// 与CompositeRouteResolver一致：请求端点的显式路由优先，其次持久化精确映射
// 的唯一平台归属，最后才允许内置检测器；不将运行时补齐的默认映射当成归属声明。
func publicCompositeModelTarget(model string, accounts []Account, routes []CompositeModelRoute, endpoint string) CompositeRouteDecision {
	decision := CompositeRouteDecision{PublicModel: model, UpstreamModel: model, Endpoint: endpoint}
	if route, matched := matchCompositeRoute(routes, model, endpoint); matched {
		decision.UpstreamModel = strings.TrimSpace(route.UpstreamModel)
		if decision.UpstreamModel == "" {
			decision.UpstreamModel = model
		}
		decision.TargetPlatform, decision.Source, decision.Matched = route.TargetPlatform, CompositeRouteSourceExplicit, true
		return decision
	}
	claims := make(map[string]struct{})
	for _, account := range accounts {
		if isConcreteRequestPlatform(account.Platform) && explicitModelMappingClaims(account, model) {
			claims[account.Platform] = struct{}{}
		}
	}
	if len(claims) > 1 {
		return decision
	}
	for platform := range claims {
		decision.TargetPlatform, decision.Source, decision.Matched = platform, CompositeRouteSourceAccount, true
		return decision
	}
	decision.TargetPlatform, decision.Matched = DetectModelPlatform(model)
	decision.Source = CompositeRouteSourceDetector
	return decision
}
