//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestNormalizeOpenAICompatChatCompletionsURL(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "仅域名默认补全 v1/chat/completions",
			input: "https://api.example.com",
			want:  "https://api.example.com/v1/chat/completions",
		},
		{
			name:  "带斜杠的域名",
			input: "https://api.example.com/",
			want:  "https://api.example.com/v1/chat/completions",
		},
		{
			name:  "已包含 /v1 时补全 /chat/completions",
			input: "https://api.example.com/custom/v1/",
			want:  "https://api.example.com/custom/v1/chat/completions",
		},
		{
			name:  "已完整填写 /chat/completions 时保持不变",
			input: "https://api.example.com/v1/chat/completions",
			want:  "https://api.example.com/v1/chat/completions",
		},
		{
			name:    "空地址报错",
			input:   "   ",
			wantErr: true,
		},
		{
			name:    "非法协议报错",
			input:   "ftp://api.example.com",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeOpenAICompatChatCompletionsURL(tc.input)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestSettingService_AdminAITranslateConfigKeepAndClearKey(t *testing.T) {
	repo := newStubSettingRepo()
	svc := NewSettingService(repo, &config.Config{})
	ctx := context.Background()

	// 初始应返回未启用且密钥未配置
	pub, err := svc.GetAdminAITranslateConfig(ctx)
	require.NoError(t, err)
	require.False(t, pub.Enabled)
	require.False(t, pub.APIKeyConfigured)

	// 保存带 API Key 的配置，GET 必须脱敏返回
	pub, err = svc.UpdateAdminAITranslateConfig(ctx, UpdateAdminAITranslateConfigInput{
		Enabled: true,
		BaseURL: "https://gateway.example.com",
		APIKey:  "sk-secret-translate-123",
		Model:   "gpt-4o-mini",
	})
	require.NoError(t, err)
	require.True(t, pub.Enabled)
	require.True(t, pub.APIKeyConfigured)
	require.Equal(t, "gpt-4o-mini", pub.Model)

	// 留空 api_key 更新其他字段时，必须保留原有密钥
	pub, err = svc.UpdateAdminAITranslateConfig(ctx, UpdateAdminAITranslateConfigInput{
		Enabled: true,
		BaseURL: "https://gateway2.example.com/v1",
		APIKey:  "",
		Model:   "claude-sonnet-4",
	})
	require.NoError(t, err)
	require.True(t, pub.APIKeyConfigured)
	raw, err := svc.getAdminAITranslateConfigRaw(ctx)
	require.NoError(t, err)
	require.Equal(t, "sk-secret-translate-123", raw.APIKey)

	// 显式 clear_api_key 时应清空密钥
	pub, err = svc.UpdateAdminAITranslateConfig(ctx, UpdateAdminAITranslateConfigInput{
		Enabled:     false,
		BaseURL:     "https://gateway2.example.com/v1",
		ClearAPIKey: true,
		Model:       "claude-sonnet-4",
	})
	require.NoError(t, err)
	require.False(t, pub.APIKeyConfigured)
	raw, err = svc.getAdminAITranslateConfigRaw(ctx)
	require.NoError(t, err)
	require.Empty(t, raw.APIKey)
}

func TestSettingService_TranslateAdminContent(t *testing.T) {
	var capturedAuth string
	var capturedPath string
	var capturedModel string
	var capturedUserText string
	var capturedSysPrompt string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedAuth = r.Header.Get("Authorization")
		capturedPath = r.URL.Path
		var payload struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		capturedModel = payload.Model
		for _, m := range payload.Messages {
			if m.Role == "system" {
				capturedSysPrompt = m.Content
			}
			if m.Role == "user" {
				capturedUserText = m.Content
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Ultra Fast Claude Route"}}]}`))
	}))
	defer srv.Close()

	repo := newStubSettingRepo()
	// 故意将 AI 翻译 base_url 留空，验证可自动回退到 SettingKeyAPIBaseURL
	require.NoError(t, repo.Set(context.Background(), SettingKeyAPIBaseURL, srv.URL))
	svc := NewSettingService(repo, &config.Config{})
	ctx := context.Background()

	// 未启用时应拦截并报错
	_, err := svc.TranslateAdminContent(ctx, AdminAITranslateRequest{
		Text:         "极速 Claude 渠道",
		TargetLocale: "en",
		Context:      "group_name",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "未启用")

	// 启用并配置密钥与模型后成功翻译
	_, err = svc.UpdateAdminAITranslateConfig(ctx, UpdateAdminAITranslateConfigInput{
		Enabled: true,
		BaseURL: "",
		APIKey:  "sk-demo-key",
		Model:   "gpt-4o-mini",
	})
	require.NoError(t, err)

	res, err := svc.TranslateAdminContent(ctx, AdminAITranslateRequest{
		Text:         "极速 Claude 渠道",
		TargetLocale: "en-US",
		Context:      "group_name",
	})
	require.NoError(t, err)
	require.Equal(t, "Ultra Fast Claude Route", res.TranslatedText)
	require.Equal(t, "Bearer sk-demo-key", capturedAuth)
	require.Equal(t, "/v1/chat/completions", capturedPath)
	require.Equal(t, "gpt-4o-mini", capturedModel)
	require.Equal(t, "极速 Claude 渠道", capturedUserText)
	require.True(t, strings.Contains(capturedSysPrompt, "English"))
}

func TestSettingService_TranslateAdminContentUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer srv.Close()

	repo := newStubSettingRepo()
	svc := NewSettingService(repo, &config.Config{})
	ctx := context.Background()

	_, err := svc.UpdateAdminAITranslateConfig(ctx, UpdateAdminAITranslateConfigInput{
		Enabled: true,
		BaseURL: srv.URL + "/v1",
		APIKey:  "sk-bad",
		Model:   "gpt-4o-mini",
	})
	require.NoError(t, err)

	_, err = svc.TranslateAdminContent(ctx, AdminAITranslateRequest{
		Text:         "测试文本",
		TargetLocale: "en",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "401")
}

// notFoundSettingRepo 模拟真实数据库仓储：未写入的 key 会返回 ErrSettingNotFound
type notFoundSettingRepo struct {
	*stubSettingRepo
}

func (r *notFoundSettingRepo) GetValue(ctx context.Context, key string) (string, error) {
	r.mu.Lock()
	val, ok := r.values[key]
	r.mu.Unlock()
	if !ok {
		return "", ErrSettingNotFound
	}
	return val, nil
}

func TestSettingService_AdminAITranslateConfigHandlesNotFound(t *testing.T) {
	repo := &notFoundSettingRepo{stubSettingRepo: newStubSettingRepo()}
	svc := NewSettingService(repo, &config.Config{})
	ctx := context.Background()

	// 首次尚未保存任何配置时，Get 与 Update 都不应报错 setting not found
	pub, err := svc.GetAdminAITranslateConfig(ctx)
	require.NoError(t, err)
	require.False(t, pub.Enabled)
	require.False(t, pub.APIKeyConfigured)

	pub, err = svc.UpdateAdminAITranslateConfig(ctx, UpdateAdminAITranslateConfigInput{
		Enabled: true,
		BaseURL: "https://api.example.com/v1",
		APIKey:  "sk-first-time",
		Model:   "gpt-4o-mini",
	})
	require.NoError(t, err)
	require.True(t, pub.Enabled)
	require.True(t, pub.APIKeyConfigured)
}

func TestNormalizeOpenAICompatModelsURL(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "仅域名默认补全 /v1/models",
			input: "https://api.example.com/",
			want:  "https://api.example.com/v1/models",
		},
		{
			name:  "已包含 /v1 时补全 /models",
			input: "https://api.example.com/custom/v1/",
			want:  "https://api.example.com/custom/v1/models",
		},
		{
			name:  "误填完整 chat/completions 地址时自动转为 /models",
			input: "https://api.example.com/v1/chat/completions",
			want:  "https://api.example.com/v1/models",
		},
		{
			name:  "已包含 /models 时保持不变",
			input: "https://api.example.com/v1/models",
			want:  "https://api.example.com/v1/models",
		},
		{
			name:    "空地址报错",
			input:   "",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeOpenAICompatModelsURL(tc.input)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestSettingService_ListAdminAITranslateModels(t *testing.T) {
	var capturedAuth string
	var capturedPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedAuth = r.Header.Get("Authorization")
		capturedPath = r.URL.Path
		if capturedAuth == "Bearer sk-unauthorized" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid key"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-6.2-sol"},{"id":"gpt-4o-mini"},{"id":"gpt-6.2-sol"},{"id":"  "}]}`))
	}))
	defer srv.Close()

	repo := &notFoundSettingRepo{stubSettingRepo: newStubSettingRepo()}
	require.NoError(t, repo.Set(context.Background(), SettingKeyAPIBaseURL, srv.URL))
	svc := NewSettingService(repo, &config.Config{})
	ctx := context.Background()

	// 场景 1：尚未保存配置前，直接传入表单里的临时 api_key 并回退复用站点 api_base_url
	res, err := svc.ListAdminAITranslateModels(ctx, AdminAITranslateModelsRequest{
		APIKey: "sk-form-temp",
	})
	require.NoError(t, err)
	require.Equal(t, "Bearer sk-form-temp", capturedAuth)
	require.Equal(t, "/v1/models", capturedPath)
	require.Equal(t, []string{"gpt-4o-mini", "gpt-6.2-sol"}, res.Models)

	// 场景 2：保存配置后，请求留空 api_key 可自动复用已保存密钥
	_, err = svc.UpdateAdminAITranslateConfig(ctx, UpdateAdminAITranslateConfigInput{
		Enabled: true,
		BaseURL: srv.URL + "/v1",
		APIKey:  "sk-saved-key",
		Model:   "gpt-4o-mini",
	})
	require.NoError(t, err)

	res, err = svc.ListAdminAITranslateModels(ctx, AdminAITranslateModelsRequest{})
	require.NoError(t, err)
	require.Equal(t, "Bearer sk-saved-key", capturedAuth)
	require.Equal(t, []string{"gpt-4o-mini", "gpt-6.2-sol"}, res.Models)

	// 场景 3：上游返回 401 时抛出带状态码的错误
	_, err = svc.ListAdminAITranslateModels(ctx, AdminAITranslateModelsRequest{
		APIKey: "sk-unauthorized",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "401")
}
