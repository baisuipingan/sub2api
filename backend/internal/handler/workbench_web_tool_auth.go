package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const workbenchWebToolKeyContext = "workbench.web_tool_key"

type workbenchWebToolKeyProvider interface {
	GetWorkbenchKey(context.Context, int64, int64) (*service.APIKey, error)
}

func (h *APIKeyHandler) WorkbenchWebToolAuth(settings service.NativeWebReadSettings, unavailable error) gin.HandlerFunc {
	return workbenchWebToolAuth(settings, h.apiKeyService, unavailable)
}

func workbenchWebToolAuth(settings service.NativeWebReadSettings, keys workbenchWebToolKeyProvider, unavailable error) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "Authentication required")
			c.Abort()
			return
		}
		ctx := c.Request.Context()
		cfg, err := settings.GetWorkbenchConfig(ctx)
		if response.ErrorFrom(c, err) {
			c.Abort()
			return
		}
		if cfg == nil || !cfg.ChatEnabled || !cfg.BrowserNativeEnabled || !cfg.SearchEnabled || cfg.AgentGroupID <= 0 {
			response.ErrorFrom(c, unavailable)
			c.Abort()
			return
		}
		key, err := keys.GetWorkbenchKey(ctx, subject.UserID, cfg.AgentGroupID)
		if response.ErrorFrom(c, err) {
			c.Abort()
			return
		}
		if key == nil || key.ID <= 0 || key.UserID != subject.UserID || key.Purpose != service.APIKeyPurposeWorkbench ||
			key.GroupID == nil || *key.GroupID != cfg.AgentGroupID {
			response.ErrorFrom(c, service.ErrOfficeRouteChanged)
			c.Abort()
			return
		}
		c.Set(workbenchWebToolKeyContext, key)
		c.Next()
	}
}

func webToolRequestKey(c *gin.Context) (*service.APIKey, int64) {
	if value, ok := c.Get(workbenchWebToolKeyContext); ok {
		key, ok := value.(*service.APIKey)
		if !ok || key == nil || key.GroupID == nil {
			return nil, 0
		}
		return key, *key.GroupID
	}
	key, _ := middleware.GetAPIKeyFromContext(c)
	return key, 0
}
