package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchConversationSessionHash(t *testing.T) {
	const conversation = "48c99aee-75b7-40d7-aa8b-ecc84a4fe6e7"
	const model = "model-alias"
	for _, platform := range []string{service.PlatformGemini, service.PlatformAnthropic} {
		t.Run(platform, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader("first turn"))
			c.Request.Header.Set("session_id", conversation)
			require.Empty(t, workbenchConversationSessionHash(c, 42, platform, model))

			ctx := context.WithValue(c.Request.Context(), ctxkey.WorkbenchGroupID, int64(1))
			c.Request = c.Request.WithContext(ctx)
			first := workbenchConversationSessionHash(c, 42, platform, model)
			require.NotEmpty(t, first)

			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader("history compacted")).WithContext(ctx)
			c.Request.Header.Set("session_id", conversation)
			require.Equal(t, first, workbenchConversationSessionHash(c, 42, platform, model))
			require.NotEqual(t, first, workbenchConversationSessionHash(c, 43, platform, model))
			require.NotEqual(t, first, workbenchConversationSessionHash(c, 42, platform, "different-model"))

			c.Request.Header.Set("session_id", "815525ab-834b-456c-9371-04fb44610c54")
			require.NotEqual(t, first, workbenchConversationSessionHash(c, 42, platform, model))
			c.Request.Header.Set("session_id", "not-a-uuid")
			require.Empty(t, workbenchConversationSessionHash(c, 42, platform, model))
		})
	}
}

func TestWorkbenchGeminiRejectsChangedPlatformBeforeForwarding(t *testing.T) {
	for _, test := range []struct {
		name      string
		workbench bool
		status    int
	}{
		{name: "ordinary API request", status: http.StatusBadRequest},
		{name: "workbench dispatch", workbench: true, status: http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-3-pro:streamGenerateContent", nil)
			c.Request.Header.Set("session_id", "48c99aee-75b7-40d7-aa8b-ecc84a4fe6e7")
			if test.workbench {
				c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.WorkbenchGroupID, int64(1)))
			}
			c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Group: &service.Group{Platform: service.PlatformOpenAI}})
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})

			(&GatewayHandler{}).GeminiV1BetaModels(c)

			require.Equal(t, test.status, rec.Code)
			if !test.workbench {
				require.JSONEq(t, `{"error":{"code":400,"message":"API key group platform is not gemini","status":"INVALID_ARGUMENT"}}`, rec.Body.String())
			}
		})
	}
}
