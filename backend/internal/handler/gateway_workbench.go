package handler

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func workbenchConversationSessionHash(c *gin.Context, apiKeyID int64, platform, model string) string {
	if !service.IsWorkbenchGatewayRequest(c.Request.Context()) || apiKeyID <= 0 {
		return ""
	}
	sessionID := c.GetHeader("session_id")
	if uuid.Validate(sessionID) != nil {
		return ""
	}
	return service.DeriveSessionHashFromSeed(platform + "-workbench:" + strconv.FormatInt(apiKeyID, 10) + ":" + model + ":" + sessionID)
}

func markWorkbenchGatewayResponse(c *gin.Context, status int, errType, code string) {
	if c.Request == nil {
		return
	}
	switch code {
	case gatewayQueueFullCode, gatewayConcurrencyLimitCode:
		service.MarkWorkbenchGatewayFailure(c.Request.Context(), status, code)
	default:
		if errType == "model_not_found" {
			service.MarkWorkbenchGatewayFailure(c.Request.Context(), status, errType)
		}
	}
}

func markWorkbenchTerminalUpstreamFailure(c *gin.Context, failure *service.UpstreamFailoverError) {
	if failure == nil || c.Request == nil || !service.IsWorkbenchGatewayRequest(c.Request.Context()) {
		return
	}
	ctx := c.Request.Context()
	if failure.IsOpenAICapacityShed() {
		markWorkbenchUpstreamUnavailable(c)
		return
	}
	if failure.StatusCode == http.StatusBadRequest && service.IsOpenAICompatibleModelNotFound400(failure.ResponseBody) {
		service.MarkWorkbenchGatewayFailure(ctx, http.StatusNotFound, "MODEL_NOT_FOUND")
		return
	}
	service.MarkWorkbenchGatewayUpstreamFailure(ctx, failure.StatusCode, failure.IsCredentialFailure())
}

func markWorkbenchUpstreamUnavailable(c *gin.Context) {
	if c.Request != nil {
		service.MarkWorkbenchGatewayFailure(c.Request.Context(), http.StatusServiceUnavailable, "MODEL_UPSTREAM_UNAVAILABLE")
	}
}
