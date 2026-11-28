package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// RegisterOfficeAgentInternalRoutes authenticates the worker bootstrap and
// per-run lease in the handler; neither a browser JWT nor the bootstrap token
// authorizes an individual model invocation. Disabled workers return 404.
func RegisterOfficeAgentInternalRoutes(r *gin.Engine, h *handler.Handlers, modelBodyBudget *pkghttputil.BodyMemoryBudget) {
	if h.OfficeAgent == nil {
		return
	}
	internal := r.Group("/internal/office-agent/v1")
	// The forwarded model request keeps this same reservation through the
	// in-process gateway. Other office endpoints use their own small pool.
	internal.POST("/runs/:id/model/chat/completions", func(c *gin.Context) {
		ctx, release := pkghttputil.WithRequestBodyMemoryBudget(c.Request.Context(), modelBodyBudget)
		defer release()
		c.Request = c.Request.WithContext(ctx)
		h.OfficeAgent.Model(c)
	})
	internal.Use(h.OfficeAgent.Protect)
	internal.POST("/claim", h.OfficeAgent.Claim)
	runs := internal.Group("/runs/:id")
	runs.POST("/heartbeat", h.OfficeAgent.Heartbeat)
	runs.POST("/suspend", h.OfficeAgent.Suspend)
	runs.GET("/checkpoint", h.OfficeAgent.Checkpoint)
	runs.POST("/checkpoint", h.OfficeAgent.SaveCheckpoint)
	runs.POST("/context-summary", h.OfficeAgent.SaveContextSummary)
	runs.POST("/wait", h.OfficeAgent.Wait)
	if h.OfficeResources != nil {
		runs.GET("/workspace", h.OfficeResources.GetWorkspace)
		runs.POST("/workspace", h.OfficeResources.SaveWorkspace)
		runs.POST("/artifacts", h.OfficeResources.PublishArtifact)
	}
	runs.POST("/search", h.OfficeAgent.Search)
	runs.POST("/web-read", h.OfficeAgent.ReadWeb)
	runs.POST("/events", h.OfficeAgent.Progress)
	runs.POST("/finish", h.OfficeAgent.Finish)
	runs.POST("/tools/:operation/prepare", h.OfficeAgent.PrepareTool)
	runs.POST("/tools/:operation/result", h.OfficeAgent.CompleteTool)
}

func registerOfficeChatRoutes(authenticated *gin.RouterGroup, h *handler.Handlers) {
	if h.OfficeAgent == nil {
		return
	}
	c := authenticated.Group("/workbench/chat", h.OfficeAgent.Protect)
	if h.OfficeResources != nil {
		c.GET("/resources", h.OfficeResources.List)
		c.POST("/resources", h.OfficeResources.Upload)
		c.GET("/resources/:version_id/access", h.OfficeResources.Access)
		c.POST("/resources/:version_id/print-preview", h.OfficeResources.PrintPreview)
		c.DELETE("/resources/:resource_id", h.OfficeResources.Delete)
	}
	c.GET("/status", h.OfficeAgent.ChatStatus)
	c.GET("/models", h.OfficeAgent.ChatModels)
	c.GET("/conversations", h.OfficeAgent.Conversations)
	c.POST("/conversations", h.OfficeAgent.CreateConversation)
	c.PATCH("/conversations/:conversation", h.OfficeAgent.RenameConversation)
	c.DELETE("/conversations/:conversation", h.OfficeAgent.DeleteConversation)
	c.GET("/conversations/:conversation/messages", h.OfficeAgent.ConversationMessages)
	c.POST("/conversations/:conversation/runs", h.OfficeAgent.SubmitChat)
	c.GET("/runs/:id", h.OfficeAgent.ChatRun)
	c.POST("/runs/:id/advance", h.OfficeAgent.ChatAdvance)
	c.DELETE("/runs/:id", h.OfficeAgent.ChatCancel)
	c.GET("/runs/:id/events", h.OfficeAgent.Stream)
	c.GET("/runs/:id/operations", h.OfficeAgent.ChatOperations)
	c.GET("/runs/:id/tools", h.OfficeAgent.ChatToolSummaries)
	c.GET("/runs/:id/tools/:operation", h.OfficeAgent.ChatToolDetail)
	c.POST("/runs/:id/input", h.OfficeAgent.Input)
	c.POST("/runs/:id/select", h.OfficeAgent.SelectAnswer)
}

func registerWorkbenchAdminRoutes(group *gin.RouterGroup, h *handler.Handlers, stepUpAuth middleware.StepUpAuthMiddleware, limiter *middleware.PanelRateLimiter) {
	if h.Admin.Workbench == nil || h.OfficeAgent == nil {
		return
	}
	workbench := group.Group("/workbench")
	verify := gin.HandlerFunc(stepUpAuth)
	workbench.GET("/config", h.Admin.Workbench.GetConfig)
	workbench.PUT("/config", verify, h.Admin.Workbench.UpdateConfig)
	workbench.GET("/models", limiter.Heavy(), h.OfficeAgent.AdminChatModelOptions)
	workbench.GET("/model-profiles", h.Admin.Workbench.ModelProfiles)
	workbench.GET("/model-profiles/catalog", h.Admin.Workbench.ExportModelProfileCatalog)
	workbench.PUT("/model-profiles/catalog", limiter.Heavy(), verify, h.Admin.Workbench.ImportModelProfileCatalog)
	workbench.DELETE("/model-profiles/catalog", limiter.Heavy(), verify, h.Admin.Workbench.ResetModelProfileCatalog)
	workbench.GET("/office-storage", h.Admin.Workbench.GetStorage)
	workbench.PUT("/office-storage", verify, h.Admin.Workbench.UpdateStorage)
	workbench.POST("/office-storage/test", limiter.Heavy(), verify, h.Admin.Workbench.TestStorage)

	nodes := workbench.Group("/office-nodes")
	nodes.GET("", h.OfficeAgent.AdminListOfficeNodes)
	nodes.POST("", limiter.Heavy(), verify, h.OfficeAgent.AdminSaveOfficeNode)
	nodes.PUT("/:id", limiter.Heavy(), verify, h.OfficeAgent.AdminSaveOfficeNode)
	nodes.POST("/:id/check", limiter.Heavy(), verify, h.OfficeAgent.AdminCheckOfficeNode)
	nodes.DELETE("/:id", verify, h.OfficeAgent.AdminDeleteOfficeNode)

	chat := workbench.Group("/chat")
	chat.GET("/overview", limiter.Heavy(), h.OfficeAgent.AdminOverview)
	chat.GET("/runs", limiter.Heavy(), h.OfficeAgent.AdminRuns)
	chat.GET("/runs/:id", limiter.Heavy(), h.OfficeAgent.AdminRun)
	chat.GET("/runs/:id/messages", limiter.Heavy(), h.OfficeAgent.AdminRunMessages)
	chat.GET("/runs/:id/tools/:operation", limiter.Heavy(), h.OfficeAgent.AdminToolDetail)
	chat.GET("/resources", limiter.Heavy(), h.OfficeAgent.AdminResources)
	chat.POST("/resources/:version_id/access", limiter.Heavy(), verify, h.OfficeAgent.AdminResourceAccess)
}
