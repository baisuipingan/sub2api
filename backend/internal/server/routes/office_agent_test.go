package routes

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchExposesFileAndModelCatalogRoutesWithoutLegacyConversations(t *testing.T) {
	router := gin.New()
	handlers := &handler.Handlers{
		Admin:                  &handler.AdminHandlers{Workbench: &admin.WorkbenchHandler{}},
		OfficeAgent:            &handler.OfficeAgentHandler{},
		OfficeResources:        &handler.OfficeResourcesHandler{},
		NativeConversationSync: &handler.NativeConversationSyncHandler{},
	}
	registerOfficeChatRoutes(router.Group("/api/v1"), handlers)
	registerWorkbenchAdminRoutes(router.Group("/api/v1/admin"), handlers, func(c *gin.Context) { c.Next() }, nil)

	registered := make(map[string]bool)
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = true
		for _, retired := range []string{
			"/api/v1/workbench/chat/conversations", "/api/v1/workbench/chat/runs",
			"/api/v1/admin/workbench/chat/runs", "/api/v1/admin/workbench/chat/overview",
			"/api/v1/workbench/chat/resources/:version_id/print-preview",
		} {
			require.False(t, strings.HasPrefix(route.Path, retired), "%s %s is still registered", route.Method, route.Path)
		}
	}
	for _, route := range []string{
		http.MethodGet + " /api/v1/workbench/chat/status",
		http.MethodGet + " /api/v1/workbench/chat/models",
		http.MethodGet + " /api/v1/workbench/chat/resources",
		http.MethodPost + " /api/v1/workbench/chat/resources",
		http.MethodGet + " /api/v1/workbench/chat/resources/:version_id/access",
		http.MethodDelete + " /api/v1/workbench/chat/resources/:resource_id",
		http.MethodGet + " /api/v1/admin/workbench/storage-usage",
		http.MethodGet + " /api/v1/admin/workbench/stats",
		http.MethodGet + " /api/v1/admin/workbench/chat/resources",
		http.MethodGet + " /api/v1/admin/workbench/chat/conversations",
		http.MethodGet + " /api/v1/admin/workbench/chat/conversations/:id",
		http.MethodPost + " /api/v1/admin/workbench/chat/resources/:version_id/access",
	} {
		require.True(t, registered[route], "%s is missing", route)
	}
}
