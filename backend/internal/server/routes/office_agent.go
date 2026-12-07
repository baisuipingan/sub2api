package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func registerOfficeChatRoutes(authenticated *gin.RouterGroup, h *handler.Handlers) {
	if h.OfficeAgent == nil {
		return
	}
	c := authenticated.Group("/workbench/chat", h.OfficeAgent.Protect)
	if h.OfficeResources != nil {
		c.GET("/resources", h.OfficeResources.List)
		c.POST("/resources", h.OfficeResources.Upload)
		c.GET("/resources/:version_id/access", h.OfficeResources.Access)
		c.GET("/resources/:version_id/versions", h.OfficeResources.ListVersions)
		c.PATCH("/resources/:version_id/library", h.OfficeResources.SetLibraryMembership)
		c.DELETE("/resources/:resource_id", h.OfficeResources.Delete)
	}
	c.GET("/status", h.OfficeAgent.ChatStatus)
	c.GET("/models", h.OfficeAgent.ChatModels)
	c.GET("/extensions", h.OfficeAgent.WorkbenchExtensions)
}

func registerWorkbenchAdminRoutes(group *gin.RouterGroup, h *handler.Handlers, stepUpAuth middleware.StepUpAuthMiddleware, limiter *middleware.PanelRateLimiter) {
	if h.Admin.Workbench == nil || h.OfficeAgent == nil {
		return
	}
	workbench := group.Group("/workbench")
	verify := gin.HandlerFunc(stepUpAuth)
	workbench.GET("/config", h.Admin.Workbench.GetConfig)
	workbench.PUT("/config", verify, h.Admin.Workbench.UpdateConfig)
	workbench.GET("/extensions", h.Admin.Workbench.GetExtensions)
	workbench.PUT("/extensions", verify, h.Admin.Workbench.UpdateExtensions)
	workbench.GET("/models", limiter.Heavy(), h.OfficeAgent.AdminChatModelOptions)
	workbench.GET("/image-models", limiter.Heavy(), h.OfficeAgent.AdminImageModelOptions)
	workbench.GET("/model-profiles", h.Admin.Workbench.ModelProfiles)
	workbench.GET("/model-profiles/catalog", h.Admin.Workbench.ExportModelProfileCatalog)
	workbench.PUT("/model-profiles/catalog", limiter.Heavy(), verify, h.Admin.Workbench.ImportModelProfileCatalog)
	workbench.DELETE("/model-profiles/catalog", limiter.Heavy(), verify, h.Admin.Workbench.ResetModelProfileCatalog)
	workbench.GET("/office-storage", h.Admin.Workbench.GetStorage)
	workbench.PUT("/office-storage", verify, h.Admin.Workbench.UpdateStorage)
	workbench.POST("/office-storage/test", limiter.Heavy(), verify, h.Admin.Workbench.TestStorage)
	workbench.GET("/storage-usage", limiter.Heavy(), h.OfficeAgent.AdminStorageUsage)
	workbench.GET("/stats", limiter.Heavy(), h.OfficeAgent.AdminWorkbenchStats)

	chat := workbench.Group("/chat")
	if h.NativeConversationSync != nil {
		chat.GET("/conversations", limiter.Heavy(), verify, h.NativeConversationSync.AdminList)
		chat.GET("/conversations/:id", limiter.Heavy(), verify, h.NativeConversationSync.AdminDetail)
	}
	chat.GET("/resources", limiter.Heavy(), h.OfficeAgent.AdminResources)
	chat.POST("/resources/:version_id/access", limiter.Heavy(), verify, h.OfficeAgent.AdminResourceAccess)
}
