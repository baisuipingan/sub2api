package middleware

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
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
		var requestedModel string
		if modelAction := c.Param("modelAction"); modelAction != "" {
			modelAction = strings.TrimPrefix(modelAction, "/")
			separator := strings.LastIndexByte(modelAction, ':')
			if separator < 0 {
				c.Next()
				return
			}
			model, action := modelAction[:separator], modelAction[separator+1:]
			if action != "generateContent" && action != "streamGenerateContent" {
				c.Next()
				return
			}
			requestedModel = model
		}
		ctx := request.Context()
		requestID, _ := ctx.Value(ctxkey.RequestID).(string)
		if requestID == "" {
			requestID, _ = ctx.Value(ctxkey.ClientRequestID).(string)
		}
		if request.Method == http.MethodGet {
			ctx = rawdata.SocketScope(ctx, *apiKey.GroupID, subject.UserID, requestID, apiKey.Key)
			defer rawdata.FinishSocketTurn(ctx)
		} else {
			ctx = manager.Begin(ctx, *apiKey.GroupID, subject.UserID, requestID, requestedModel, apiKey.Key)
			if !rawdata.Active(ctx) {
				c.Next()
				return
			}
			defer rawdata.Finish(ctx)
		}
		c.Request = request.WithContext(ctx)
		c.Next()
	}
}
