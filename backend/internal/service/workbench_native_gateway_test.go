package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestWorkbenchNativeGeminiGatewayPreservesParallelToolParts(t *testing.T) {
	const request = `{"contents":[{"role":"user","parts":[{"text":"find both"}]},{"role":"model","parts":[{"functionCall":{"name":"web_search","args":{"query":"one"},"id":"call_1"},"thoughtSignature":"provider-signature"},{"functionCall":{"name":"web_search","args":{"query":"two"},"id":"call_2"}}]},{"role":"user","parts":[{"functionResponse":{"name":"web_search","id":"call_1","response":{"result":"one"}}},{"functionResponse":{"name":"web_search","id":"call_2","response":{"result":"two"}}}]}]}`
	const path = "/v1beta/models/gemini-2.5-flash:generateContent"
	for _, platform := range []string{PlatformGemini, PlatformAntigravity} {
		for _, mode := range []string{"public API", "workbench"} {
			t.Run(platform+"/"+mode, func(t *testing.T) {
				ctx := context.Background()
				if mode == "workbench" {
					ctx = context.WithValue(ctx, ctxkey.WorkbenchGroupID, int64(1))
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(request)).WithContext(ctx)
				c.Request.Header.Set("session_id", "48c99aee-75b7-40d7-aa8b-ecc84a4fe6e7")
				cfg := &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}
				var body []byte
				switch platform {
				case PlatformGemini:
					upstream := &geminiCompatHTTPUpstreamStub{response: &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body: io.NopCloser(strings.NewReader(
							`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`,
						)),
					}}
					svc := &GeminiMessagesCompatService{cfg: cfg, httpUpstream: upstream}
					account := &Account{ID: 1, Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "test-key"}}
					_, err := svc.ForwardNative(ctx, c, account, "gemini-2.5-flash", "generateContent", false, []byte(request))
					require.NoError(t, err)
					require.NotNil(t, upstream.lastReq)
					body, err = io.ReadAll(upstream.lastReq.Body)
					require.NoError(t, err)
				case PlatformAntigravity:
					upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
						Body: io.NopCloser(strings.NewReader(
							`data: {"response":{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}}` + "\n\n",
						)),
					}}}
					svc := &AntigravityGatewayService{
						settingService: NewSettingService(&antigravitySettingRepoStub{}, cfg),
						tokenProvider:  &AntigravityTokenProvider{},
						httpUpstream:   upstream,
					}
					account := &Account{
						ID: 2, Platform: PlatformAntigravity, Type: AccountTypeOAuth, Status: StatusActive, Concurrency: 1,
						Credentials: map[string]any{"access_token": "test-token", "project_id": "test-project"},
					}
					_, err := svc.ForwardGemini(ctx, c, account, "gemini-2.5-flash", "generateContent", false, []byte(request), false)
					require.NoError(t, err)
					require.Len(t, upstream.requestBodies, 1)
					body = []byte(gjson.GetBytes(upstream.requestBodies[0], "request").Raw)
				}
				first := gjson.GetBytes(body, "contents.1.parts.0")
				second := gjson.GetBytes(body, "contents.1.parts.1")
				require.Equal(t, "provider-signature", first.Get("thoughtSignature").String())
				if mode == "workbench" {
					require.JSONEq(t, gjson.Get(request, "contents.1.parts").Raw, gjson.GetBytes(body, "contents.1.parts").Raw)
				} else {
					require.Equal(t, geminiDummyThoughtSignature, second.Get("thoughtSignature").String())
				}
			})
		}
	}
}

func TestWorkbenchNativeGatewayTerminalOutcomeControlsRetry(t *testing.T) {
	const firstFrame = "data: {\"type\":\"message_start\",\"message\":{\"role\":\"assistant\"}}\n\n" +
		"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
		"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"already delivered\"}}\n\n"
	for _, test := range []struct {
		name, code, output string
		status             int
		usage              *ForwardResult
		retry              bool
	}{
		{name: "credential rejection", status: http.StatusUnauthorized, code: "MODEL_UPSTREAM_ACCESS_DENIED"},
		{name: "upstream rate limit", status: http.StatusTooManyRequests, code: "MODEL_UPSTREAM_RATE_LIMITED", retry: true},
		{name: "upstream failure after native usage", status: http.StatusBadGateway, code: "MODEL_UPSTREAM_UNAVAILABLE", usage: &ForwardResult{Usage: ClaudeUsage{InputTokens: 5}}},
		{name: "upstream failure after visible output", status: http.StatusBadGateway, code: "MODEL_UPSTREAM_UNAVAILABLE", output: firstFrame},
		{name: "upstream failure with usage in final frame without separator", status: http.StatusBadGateway, code: "MODEL_UPSTREAM_UNAVAILABLE", output: `data: {"type":"message_start","message":{"role":"assistant","usage":{"input_tokens":5}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, repo := officeBridgeFixture(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, ": keepalive\n\n"+test.output)
				MarkWorkbenchGatewayNativeUsage(r.Context(), test.usage)
				MarkWorkbenchGatewayUpstreamFailure(r.Context(), test.status, false)
			}))
			repo.lease.Run.BrowserDriven = true
			const operation = "browser:model:0"
			reply, err := svc.invokeOfficeGateway(context.Background(), repo.lease, operation, "/v1/messages",
				[]byte(`{"model":"public-model","stream":true}`), "", workbenchProtocolAnthropic)
			require.NoError(t, err)
			require.Equal(t, test.code, reply.ErrorCode)
			require.Equal(t, test.retry, reply.Retryable)
			require.Equal(t, http.StatusOK, repo.ops[operation].Result.HTTPStatus)
		})
	}
}
