package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	adminAITranslateHTTPTimeout       = 30 * time.Second
	adminAITranslateModelsHTTPTimeout = 15 * time.Second
	adminAITranslateMaxInputRune      = 20000
	adminAITranslateMaxErrBytes       = 512
)

// AdminAITranslateConfig 管理后台 AI 翻译助手持久化配置（含密钥，禁止直接返回前端）
type AdminAITranslateConfig struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	Model   string `json:"model"`
}

// AdminAITranslatePublicConfig 管理后台 AI 翻译助手脱敏展示配置
type AdminAITranslatePublicConfig struct {
	Enabled          bool   `json:"enabled"`
	BaseURL          string `json:"base_url"`
	Model            string `json:"model"`
	APIKeyConfigured bool   `json:"api_key_configured"`
}

// UpdateAdminAITranslateConfigInput 更新 AI 翻译助手配置的入参
type UpdateAdminAITranslateConfigInput struct {
	Enabled     bool   `json:"enabled"`
	BaseURL     string `json:"base_url"`
	APIKey      string `json:"api_key"`
	ClearAPIKey bool   `json:"clear_api_key"`
	Model       string `json:"model"`
}

// AdminAITranslateRequest 管理后台一键翻译请求
type AdminAITranslateRequest struct {
	Text         string `json:"text"`
	TargetLocale string `json:"target_locale"`
	Context      string `json:"context"`
}

// AdminAITranslateResult 管理后台一键翻译结果
type AdminAITranslateResult struct {
	TranslatedText string `json:"translated_text"`
}

// AdminAITranslateModelsRequest 拉取 AI 翻译可用模型列表的请求（支持未保存时直接传表单中的临时地址和密钥）
type AdminAITranslateModelsRequest struct {
	BaseURL     string `json:"base_url"`
	APIKey      string `json:"api_key"`
	ClearAPIKey bool   `json:"clear_api_key"`
}

// AdminAITranslateModelsResult AI 翻译可用模型列表结果
type AdminAITranslateModelsResult struct {
	Models []string `json:"models"`
}

// toPublic 将内部配置转换为脱敏配置对象
func (c AdminAITranslateConfig) toPublic() *AdminAITranslatePublicConfig {
	return &AdminAITranslatePublicConfig{
		Enabled:          c.Enabled,
		BaseURL:          strings.TrimSpace(c.BaseURL),
		Model:            strings.TrimSpace(c.Model),
		APIKeyConfigured: strings.TrimSpace(c.APIKey) != "",
	}
}

// getAdminAITranslateConfigRaw 读取原始 AI 翻译配置（未配置或反序列化失败时返回默认零值）
func (s *SettingService) getAdminAITranslateConfigRaw(ctx context.Context) (AdminAITranslateConfig, error) {
	if s == nil || s.settingRepo == nil {
		return AdminAITranslateConfig{}, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyAdminAITranslateConfig)
	if err != nil {
		// 首次尚未保存任何翻译配置时，底层仓储会返回 ErrSettingNotFound，应视为默认空配置而非系统异常
		if errors.Is(err, ErrSettingNotFound) {
			return AdminAITranslateConfig{}, nil
		}
		return AdminAITranslateConfig{}, err
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return AdminAITranslateConfig{}, nil
	}
	var cfg AdminAITranslateConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return AdminAITranslateConfig{}, fmt.Errorf("parse admin_ai_translate_config: %w", err)
	}
	return cfg, nil
}

// GetAdminAITranslateConfig 获取脱敏后的 AI 翻译助手配置
func (s *SettingService) GetAdminAITranslateConfig(ctx context.Context) (*AdminAITranslatePublicConfig, error) {
	cfg, err := s.getAdminAITranslateConfigRaw(ctx)
	if err != nil {
		return nil, err
	}
	return cfg.toPublic(), nil
}

// UpdateAdminAITranslateConfig 更新并持久化 AI 翻译助手配置，留空 api_key 时保留旧密钥
func (s *SettingService) UpdateAdminAITranslateConfig(
	ctx context.Context,
	input UpdateAdminAITranslateConfigInput,
) (*AdminAITranslatePublicConfig, error) {
	if s == nil || s.settingRepo == nil {
		return nil, infraerrors.InternalServer("SETTING_SERVICE_UNAVAILABLE", "系统设置服务未就绪")
	}

	baseURL := strings.TrimSpace(input.BaseURL)
	if baseURL != "" {
		if _, err := normalizeOpenAICompatChatCompletionsURL(baseURL); err != nil {
			return nil, err
		}
	}

	existing, err := s.getAdminAITranslateConfigRaw(ctx)
	if err != nil {
		return nil, err
	}

	next := AdminAITranslateConfig{
		Enabled: input.Enabled,
		BaseURL: baseURL,
		Model:   strings.TrimSpace(input.Model),
		APIKey:  existing.APIKey,
	}
	if input.ClearAPIKey {
		next.APIKey = ""
	} else if trimmedKey := strings.TrimSpace(input.APIKey); trimmedKey != "" {
		next.APIKey = trimmedKey
	}

	payload, err := json.Marshal(next)
	if err != nil {
		return nil, fmt.Errorf("marshal admin_ai_translate_config: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyAdminAITranslateConfig, string(payload)); err != nil {
		return nil, err
	}
	return next.toPublic(), nil
}

// TranslateAdminContent 调用已配置的 OpenAI 兼容模型将管理端站内文案翻译到目标语言
func (s *SettingService) TranslateAdminContent(
	ctx context.Context,
	req AdminAITranslateRequest,
) (*AdminAITranslateResult, error) {
	if s == nil || s.settingRepo == nil {
		return nil, infraerrors.InternalServer("SETTING_SERVICE_UNAVAILABLE", "系统设置服务未就绪")
	}

	sourceText := strings.TrimSpace(req.Text)
	if sourceText == "" {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_TEXT_REQUIRED", "待翻译文本不能为空")
	}
	if len([]rune(sourceText)) > adminAITranslateMaxInputRune {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_TEXT_TOO_LONG", "待翻译文本过长，请分段处理")
	}

	cfg, err := s.getAdminAITranslateConfigRaw(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_DISABLED", "未启用 AI 翻译助手，请先在系统设置中开启并配置")
	}

	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		// 若未单独指定 Base URL，则回退复用站点配置的 API 端点地址
		if fallbackURL, fallbackErr := s.settingRepo.GetValue(ctx, SettingKeyAPIBaseURL); fallbackErr == nil {
			baseURL = strings.TrimSpace(fallbackURL)
		}
	}
	endpoint, err := normalizeOpenAICompatChatCompletionsURL(baseURL)
	if err != nil {
		return nil, err
	}

	apiKey := strings.TrimSpace(cfg.APIKey)
	if apiKey == "" {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_API_KEY_REQUIRED", "请先配置 AI 翻译助手的 API Key")
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_MODEL_REQUIRED", "请先配置 AI 翻译助手使用的模型名称")
	}

	canonical := domain.CanonicalLocale(req.TargetLocale)
	targetLocale := ""
	switch {
	case canonical == "zh" || strings.HasPrefix(strings.ToLower(canonical), "zh-"):
		targetLocale = "zh"
	case canonical == "en" || strings.HasPrefix(strings.ToLower(canonical), "en-"):
		targetLocale = "en"
	}
	if targetLocale == "" {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_LOCALE_INVALID", "仅支持翻译为中文（zh）或英文（en）")
	}

	systemPrompt := buildAdminAITranslateSystemPrompt(targetLocale, req.Context)
	reqBody := struct {
		Model       string              `json:"model"`
		Temperature float64             `json:"temperature"`
		Messages    []map[string]string `json:"messages"`
	}{
		Model:       model,
		Temperature: 0.2,
		Messages: []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": sourceText},
		},
	}

	rawReqBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal chat completions payload: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReqBody))
	if err != nil {
		return nil, fmt.Errorf("create ai translate request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: adminAITranslateHTTPTimeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "AI_TRANSLATE_UPSTREAM_FAILED", "请求 AI 翻译服务失败: "+err.Error())
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "AI_TRANSLATE_READ_FAILED", "读取 AI 翻译响应失败: "+err.Error())
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(bodyBytes))
		if len(snippet) > adminAITranslateMaxErrBytes {
			snippet = snippet[:adminAITranslateMaxErrBytes] + "..."
		}
		return nil, infraerrors.New(
			http.StatusBadGateway,
			"AI_TRANSLATE_UPSTREAM_ERROR",
			fmt.Sprintf("AI 翻译上游返回错误 HTTP %d: %s", resp.StatusCode, snippet),
		)
	}

	translated, err := extractChatCompletionText(bodyBytes)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "AI_TRANSLATE_RESPONSE_INVALID", err.Error())
	}

	return &AdminAITranslateResult{TranslatedText: translated}, nil
}

// ListAdminAITranslateModels 调用 OpenAI 兼容 /models 接口拉取当前 API Key 可用的模型 ID 列表
func (s *SettingService) ListAdminAITranslateModels(
	ctx context.Context,
	req AdminAITranslateModelsRequest,
) (*AdminAITranslateModelsResult, error) {
	if s == nil || s.settingRepo == nil {
		return nil, infraerrors.InternalServer("SETTING_SERVICE_UNAVAILABLE", "系统设置服务未就绪")
	}

	existing, err := s.getAdminAITranslateConfigRaw(ctx)
	if err != nil {
		return nil, err
	}

	// Base URL 解析优先级：请求入参 > 已保存翻译配置 > 站点通用 API 端点地址
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(existing.BaseURL)
	}
	if baseURL == "" {
		if fallbackURL, fallbackErr := s.settingRepo.GetValue(ctx, SettingKeyAPIBaseURL); fallbackErr == nil {
			baseURL = strings.TrimSpace(fallbackURL)
		}
	}
	endpoint, err := normalizeOpenAICompatModelsURL(baseURL)
	if err != nil {
		return nil, err
	}

	// API Key 解析优先级：请求新填写的密钥 > 已持久化密钥（除非显式点击清除）
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" && !req.ClearAPIKey {
		apiKey = strings.TrimSpace(existing.APIKey)
	}
	if apiKey == "" {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_API_KEY_REQUIRED", "请先填写或保存 AI 翻译助手的 API Key")
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create list models request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: adminAITranslateModelsHTTPTimeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "AI_TRANSLATE_MODELS_UPSTREAM_FAILED", "拉取模型列表失败: "+err.Error())
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "AI_TRANSLATE_MODELS_READ_FAILED", "读取模型列表响应失败: "+err.Error())
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(bodyBytes))
		if len(snippet) > adminAITranslateMaxErrBytes {
			snippet = snippet[:adminAITranslateMaxErrBytes] + "..."
		}
		return nil, infraerrors.New(
			http.StatusBadGateway,
			"AI_TRANSLATE_MODELS_UPSTREAM_ERROR",
			fmt.Sprintf("拉取模型列表失败 HTTP %d: %s", resp.StatusCode, snippet),
		)
	}

	models, err := extractOpenAICompatModelIDs(bodyBytes)
	if err != nil {
		return nil, infraerrors.New(http.StatusBadGateway, "AI_TRANSLATE_MODELS_RESPONSE_INVALID", err.Error())
	}
	return &AdminAITranslateModelsResult{Models: models}, nil
}

// parseAndValidateHTTPBaseURL 校验并解析 http/https 基础地址
func parseAndValidateHTTPBaseURL(rawBaseURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawBaseURL)
	if trimmed == "" {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_BASE_URL_REQUIRED", "请先配置 AI 翻译助手 Base URL（或站点 API 端点地址）")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_BASE_URL_INVALID", "Base URL 格式无效，请填写完整的 http(s):// 地址")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, infraerrors.BadRequest("AI_TRANSLATE_BASE_URL_INVALID", "Base URL 仅支持 http 或 https 协议")
	}
	return parsed, nil
}

// normalizeOpenAICompatChatCompletionsURL 规范化 OpenAI 兼容网关地址为 /chat/completions 端点
func normalizeOpenAICompatChatCompletionsURL(rawBaseURL string) (string, error) {
	parsed, err := parseAndValidateHTTPBaseURL(rawBaseURL)
	if err != nil {
		return "", err
	}

	cleanPath := strings.TrimRight(parsed.Path, "/")
	switch {
	case strings.HasSuffix(cleanPath, "/chat/completions"):
		parsed.Path = cleanPath
	case strings.HasSuffix(cleanPath, "/v1"):
		parsed.Path = cleanPath + "/chat/completions"
	default:
		parsed.Path = cleanPath + "/v1/chat/completions"
	}
	return parsed.String(), nil
}

// normalizeOpenAICompatModelsURL 规范化 OpenAI 兼容网关地址为 /models 端点
func normalizeOpenAICompatModelsURL(rawBaseURL string) (string, error) {
	parsed, err := parseAndValidateHTTPBaseURL(rawBaseURL)
	if err != nil {
		return "", err
	}

	cleanPath := strings.TrimRight(parsed.Path, "/")
	switch {
	case strings.HasSuffix(cleanPath, "/chat/completions"):
		parsed.Path = strings.TrimSuffix(cleanPath, "/chat/completions") + "/models"
	case strings.HasSuffix(cleanPath, "/models"):
		parsed.Path = cleanPath
	case strings.HasSuffix(cleanPath, "/v1"):
		parsed.Path = cleanPath + "/models"
	default:
		parsed.Path = cleanPath + "/v1/models"
	}
	return parsed.String(), nil
}

// extractOpenAICompatModelIDs 从 OpenAI /models 响应体中提取去重并排序后的模型 ID 列表
func extractOpenAICompatModelIDs(rawBody []byte) ([]string, error) {
	var resp struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &resp); err != nil {
		return nil, fmt.Errorf("解析模型列表响应 JSON 失败: %w", err)
	}
	seen := make(map[string]struct{}, len(resp.Data))
	models := make([]string, 0, len(resp.Data))
	for _, item := range resp.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		models = append(models, id)
	}
	sort.Strings(models)
	return models, nil
}

// buildAdminAITranslateSystemPrompt 构造贴合 SaaS AI 网关站内文案的系统提示词
func buildAdminAITranslateSystemPrompt(targetLocale, fieldContext string) string {
	targetLangName := "English"
	if targetLocale == "zh" {
		targetLangName = "Simplified Chinese (简体中文)"
	}

	contextDesc := adminAITranslateContextLabel(fieldContext)
	var b strings.Builder
	_, _ = b.WriteString("You are a professional technical localization translator for a SaaS AI API Gateway platform. ")
	_, _ = b.WriteString("Translate the user's text naturally and concisely into ")
	_, _ = b.WriteString(targetLangName)
	_, _ = b.WriteString(". Context: ")
	_, _ = b.WriteString(contextDesc)
	_, _ = b.WriteString(". Strict rules: ")
	_, _ = b.WriteString("1) Preserve all Markdown formatting, headings, lists, links, inline code, HTML tags, line breaks, and `{variable}` / `{{variable}}` placeholders exactly. ")
	_, _ = b.WriteString("2) Never alter model IDs (e.g. gpt-*, claude-*, gemini-*, deepseek-*), API endpoints, or brand names unless standard localization applies. ")
	_, _ = b.WriteString("3) Output ONLY the translated text itself with no explanations, prefixes, or wrapping quotation marks.")
	return b.String()
}

// adminAITranslateContextLabel 将字段上下文标识映射为简明语义说明
func adminAITranslateContextLabel(raw string) string {
	switch strings.TrimSpace(raw) {
	case "group_name":
		return "AI gateway model routing group display name"
	case "group_description":
		return "AI gateway model routing group description shown to users"
	case "site_subtitle":
		return "Website header/homepage brand subtitle"
	case "contact_info":
		return "Customer support contact information"
	case "menu_label":
		return "Navigation sidebar custom menu label"
	case "media_label":
		return "Media bar link label"
	case "agreement_title":
		return "User terms / privacy policy document title"
	case "agreement_content":
		return "User terms / privacy policy Markdown document body"
	case "announcement_title":
		return "System announcement title"
	case "announcement_content":
		return "System announcement Markdown body"
	case "plan_name":
		return "Subscription plan title"
	case "plan_description":
		return "Subscription plan short description"
	case "plan_features":
		return "Subscription plan bullet feature list (one feature per line)"
	case "test":
		return "Admin AI translation connection test"
	default:
		return "Platform UI copy"
	}
}

// extractChatCompletionText 解析 OpenAI /chat/completions 响应中的译文文本
func extractChatCompletionText(rawBody []byte) (string, error) {
	var resp struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawBody, &resp); err != nil {
		return "", fmt.Errorf("解析 AI 翻译响应 JSON 失败: %w", err)
	}
	if len(resp.Choices) == 0 || len(resp.Choices[0].Message.Content) == 0 {
		return "", fmt.Errorf("AI 翻译响应中缺少有效 choices 内容")
	}

	rawContent := resp.Choices[0].Message.Content
	var text string
	if err := json.Unmarshal(rawContent, &text); err == nil {
		text = strings.TrimSpace(text)
		if text != "" {
			return text, nil
		}
	}

	// 兼容部分多模态/推理兼容接口返回 content parts 数组
	var parts []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(rawContent, &parts); err == nil && len(parts) > 0 {
		var buf strings.Builder
		for _, p := range parts {
			_, _ = buf.WriteString(p.Text)
		}
		text = strings.TrimSpace(buf.String())
		if text != "" {
			return text, nil
		}
	}

	return "", fmt.Errorf("AI 翻译返回文本为空")
}
