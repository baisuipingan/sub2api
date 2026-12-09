package middleware

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// CaptureGatewayRawdata establishes an authenticated capture scope. Bodies are
// copied only by upstream transport adapters after model mapping.
func CaptureGatewayRawdata() gin.HandlerFunc {
	return func(c *gin.Context) {
		manager := rawdata.Default()
		if !manager.Enabled() {
			c.Next()
			return
		}
		request := c.Request
		if request == nil || c.Param("subpath") != "" && service.IsOpenAIResponsesInputTokensRequestPath(c) {
			c.Next()
			return
		}
		apiKey, ok := GetAPIKeyFromContext(c)
		subject, authenticated := GetAuthSubjectFromContext(c)
		if !ok || !authenticated || apiKey == nil || apiKey.GroupID == nil {
			c.Next()
			return
		}
		if modelAction := c.Param("modelAction"); modelAction != "" {
			modelAction = strings.TrimPrefix(modelAction, "/")
			separator := strings.LastIndexByte(modelAction, ':')
			if separator < 0 {
				c.Next()
				return
			}
			action := modelAction[separator+1:]
			if action != "generateContent" && action != "streamGenerateContent" {
				c.Next()
				return
			}
		}
		ctx := request.Context()
		requestID, _ := ctx.Value(ctxkey.RequestID).(string)
		if request.Method == http.MethodGet {
			ctx = rawdata.SocketScope(ctx, *apiKey.GroupID, subject.UserID, requestID)
			defer rawdata.FinishSocketTurn(ctx)
		} else {
			ctx = manager.Begin(ctx, *apiKey.GroupID, subject.UserID, requestID)
			if !rawdata.Active(ctx) {
				c.Next()
				return
			}
			sessionID := request.Header.Get("session-id")
			if strings.TrimSpace(sessionID) == "" {
				sessionID = request.Header.Get("session_id")
			}
			if body, ok := request.Body.(*httputil.PrereadBody); ok {
				rawdata.ObserveClientSession(ctx, body.Bytes(), sessionID)
			} else {
				rawdata.ObserveClientSession(ctx, nil, sessionID)
			}
			defer rawdata.Finish(ctx)
		}
		c.Request = request.WithContext(ctx)
		c.Next()
	}
}
