package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type stubWorkbenchImageSettings struct {
	cfg *service.WorkbenchConfig
	err error
}

func (s *stubWorkbenchImageSettings) GetWorkbenchConfig(context.Context) (*service.WorkbenchConfig, error) {
	return s.cfg, s.err
}

type stubWorkbenchImageKeys struct {
	key *service.APIKey
	err error
}

func (s *stubWorkbenchImageKeys) GetWorkbenchKey(context.Context, int64, int64) (*service.APIKey, error) {
	return s.key, s.err
}

func newWorkbenchImageTestRouter(h *BrowserModelOperationHandler, settings workbenchImageSettingsReader, keys workbenchWebToolKeyProvider, userID int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/v1/workbench/images", func(c *gin.Context) {
		if userID > 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
		}
		h.submitImageWithDeps(c, settings, keys)
	})
	return r
}

func TestWorkbenchImageHandlerRejectsUnconfiguredModel(t *testing.T) {
	groupID := int64(9)
	h := NewBrowserModelOperationHandler(nil, nil, nil, &config.Config{})
	h.BindGatewayRouter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("gateway router must not be called for disallowed model")
	}))
	settings := &stubWorkbenchImageSettings{
		cfg: &service.WorkbenchConfig{
			ChatEnabled:          true,
			BrowserNativeEnabled: true,
			ImageEnabled:         true,
			AgentGroupID:         groupID,
			DefaultImageModelID:  "gpt-image-2",
			ImageModels:          []service.WorkbenchImageModelConfig{{ID: "gpt-image-2"}},
		},
	}
	keys := &stubWorkbenchImageKeys{
		key: &service.APIKey{ID: 5, UserID: 42, Key: "sk-wb-test", Purpose: service.APIKeyPurposeWorkbench, GroupID: &groupID},
	}
	r := newWorkbenchImageTestRouter(h, settings, keys, 42)
	body := `{"operation_id":"op-img-12345678","prompt":"a cat","model":"gpt-image-2.6-sunburst"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/images", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestWorkbenchImageHandlerStreamsPartialAndCompletedSSE(t *testing.T) {
	groupID := int64(9)
	h := NewBrowserModelOperationHandler(nil, nil, nil, &config.Config{})
	h.BindGatewayRouter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/images/generations", r.URL.Path)
		require.Equal(t, "Bearer sk-wb-secret", r.Header.Get("Authorization"))
		require.Equal(t, groupID, r.Context().Value(ctxkey.WorkbenchGroupID))

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("event: image_generation.partial_image\ndata: {\"type\":\"image_generation.partial_image\",\"partial_image_index\":0,\"partial_image_b64\":\"cGFydA==\",\"output_format\":\"png\"}\n\n"))
		_, _ = w.Write([]byte("event: image_generation.completed\ndata: {\"type\":\"image_generation.completed\",\"b64_json\":\"ZmluYWw=\",\"output_format\":\"png\",\"size\":\"1024x1024\",\"revised_prompt\":\"polished prompt\"}\n\n"))
	}))
	settings := &stubWorkbenchImageSettings{
		cfg: &service.WorkbenchConfig{
			ChatEnabled:          true,
			BrowserNativeEnabled: true,
			ImageEnabled:         true,
			AgentGroupID:         groupID,
			DefaultImageModelID:  "gpt-image-2.6-sunburst",
			ImageModels:          []service.WorkbenchImageModelConfig{{ID: "gpt-image-2.6-sunburst"}},
		},
	}
	keys := &stubWorkbenchImageKeys{
		key: &service.APIKey{ID: 5, UserID: 42, Key: "sk-wb-secret", Purpose: service.APIKeyPurposeWorkbench, GroupID: &groupID},
	}
	r := newWorkbenchImageTestRouter(h, settings, keys, 42)
	body := `{"operation_id":"op-img-stream-001","prompt":"draw a pelican","stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/images", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	text := rec.Body.String()
	require.Contains(t, text, "event: partial")
	require.Contains(t, text, `"b64_json":"cGFydA=="`)
	require.Contains(t, text, "event: completed")
	require.Contains(t, text, `"b64_json":"ZmluYWw="`)
	require.Contains(t, text, `"revised_prompt":"polished prompt"`)
}

func TestWorkbenchImageHandlerNormalizesJSONEditAndUpstreamError(t *testing.T) {
	groupID := int64(9)
	h := NewBrowserModelOperationHandler(nil, nil, nil, &config.Config{})
	h.BindGatewayRouter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/images/edits", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output_format": "webp",
			"data": []map[string]any{
				{"b64_json": "ZWRpdGVk"},
			},
		})
	}))
	settings := &stubWorkbenchImageSettings{
		cfg: &service.WorkbenchConfig{
			ChatEnabled:          true,
			BrowserNativeEnabled: true,
			ImageEnabled:         true,
			AgentGroupID:         groupID,
			DefaultImageModelID:  "gpt-image-2",
			ImageModels:          []service.WorkbenchImageModelConfig{{ID: "gpt-image-2"}},
		},
	}
	keys := &stubWorkbenchImageKeys{
		key: &service.APIKey{ID: 5, UserID: 42, Key: "sk-wb-secret", Purpose: service.APIKeyPurposeWorkbench, GroupID: &groupID},
	}
	r := newWorkbenchImageTestRouter(h, settings, keys, 42)
	body := `{"operation_id":"op-img-edit-001","prompt":"sunset background","stream":true,"reference_images":["data:image/png;base64,AA=="]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/images", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "event: completed")
	require.Contains(t, rec.Body.String(), `"b64_json":"ZWRpdGVk"`)
	require.Contains(t, rec.Body.String(), `"output_format":"webp"`)

	// 上游返回 402 余额不足时直接透传状态码与错误详情
	hErr := NewBrowserModelOperationHandler(nil, nil, nil, &config.Config{})
	hErr.BindGatewayRouter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"error":{"message":"余额不足，请先充值","code":"INSUFFICIENT_BALANCE"}}`))
	}))
	rErr := newWorkbenchImageTestRouter(hErr, settings, keys, 42)
	reqErr := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/images", strings.NewReader(`{"operation_id":"op-img-err-001","prompt":"draw"}`))
	reqErr.Header.Set("Content-Type", "application/json")
	recErr := httptest.NewRecorder()
	rErr.ServeHTTP(recErr, reqErr)
	require.Equal(t, http.StatusPaymentRequired, recErr.Code)
	require.Contains(t, recErr.Body.String(), "余额不足，请先充值")
	require.Contains(t, recErr.Body.String(), `"retryable":false`)

	// 上游将通道瞬时故障返回为 400 + upstream_error 时标记 retryable:true，而版权合规拦截标记 retryable:false
	require.True(t, isRetryableWorkbenchImageError(http.StatusBadRequest, "upstream_error", "", "模型请求失败，请稍后重试或更换模型。"))
	require.True(t, isRetryableWorkbenchImageError(http.StatusBadGateway, "", "IMAGE_EMPTY_RESPONSE", "上游未返回有效的图像数据"))
	require.False(t, isRetryableWorkbenchImageError(http.StatusBadRequest, "invalid_request_error", "content_policy_violation", "违反防护限制"))
	require.False(t, isRetryableWorkbenchImageError(http.StatusPaymentRequired, "", "INSUFFICIENT_BALANCE", "余额不足"))
}

func TestWorkbenchImageHandlerNonStreamingKeepaliveAndFastError(t *testing.T) {
	groupID := int64(9)
	settings := &stubWorkbenchImageSettings{
		cfg: &service.WorkbenchConfig{
			ChatEnabled:          true,
			BrowserNativeEnabled: true,
			ImageEnabled:         true,
			AgentGroupID:         groupID,
			DefaultImageModelID:  "gpt-image-2.6-sunburst",
			ImageModels:          []service.WorkbenchImageModelConfig{{ID: "gpt-image-2.6-sunburst"}},
		},
	}
	keys := &stubWorkbenchImageKeys{
		key: &service.APIKey{ID: 5, UserID: 42, Key: "sk-wb-secret", Purpose: service.APIKeyPurposeWorkbench, GroupID: &groupID},
	}

	// 场景 1：Accept: text/event-stream 但请求非流式生图（stream: false）时，
	// 向上游严格发送非流式 JSON 请求，同时桥接层在等待期间下发 : keepalive 心跳，最终以 SSE completed 返回结果。
	h := NewBrowserModelOperationHandler(nil, nil, nil, &config.Config{})
	h.imageKeepaliveInterval = 20 * time.Millisecond
	h.BindGatewayRouter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, readErr := io.ReadAll(r.Body)
		require.NoError(t, readErr)
		require.Equal(t, "/v1/images/generations", r.URL.Path)
		require.False(t, gjson.GetBytes(raw, "stream").Exists(), "非流式请求不得向内部网关透传 stream:true")
		require.Equal(t, "gif", gjson.GetBytes(raw, "output_format").String())
		require.EqualValues(t, 9, gjson.GetBytes(raw, "frame_count").Int())
		require.EqualValues(t, 200, gjson.GetBytes(raw, "frame_duration_ms").Int())

		time.Sleep(70 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output_format": "gif",
			"data": []map[string]any{
				{"b64_json": "R0lGODlh"},
			},
		})
	}))

	r := newWorkbenchImageTestRouter(h, settings, keys, 42)
	body := `{"operation_id":"op-img-keepalive-1","prompt":"looping star","output_format":"gif","frame_count":9,"frame_duration_ms":200,"stream":false}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/images", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	text := rec.Body.String()
	require.Contains(t, text, ": keepalive\n\n")
	require.Contains(t, text, "event: completed")
	require.Contains(t, text, `"b64_json":"R0lGODlh"`)

	// 场景 2：即使带 Accept: text/event-stream，快速 402 错误在首跳前返回时，仍原样保留 HTTP 402 JSON 状态码。
	hFastErr := NewBrowserModelOperationHandler(nil, nil, nil, &config.Config{})
	hFastErr.imageKeepaliveInterval = 200 * time.Millisecond
	hFastErr.BindGatewayRouter(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"error":{"message":"余额不足","code":"INSUFFICIENT_BALANCE"}}`))
	}))
	rFastErr := newWorkbenchImageTestRouter(hFastErr, settings, keys, 42)
	reqFast := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/images", strings.NewReader(`{"operation_id":"op-img-fast-err","prompt":"draw"}`))
	reqFast.Header.Set("Content-Type", "application/json")
	reqFast.Header.Set("Accept", "text/event-stream")
	recFast := httptest.NewRecorder()
	rFastErr.ServeHTTP(recFast, reqFast)

	require.Equal(t, http.StatusPaymentRequired, recFast.Code)
	require.NotContains(t, recFast.Body.String(), ": keepalive")
	require.Contains(t, recFast.Body.String(), "余额不足")
}
