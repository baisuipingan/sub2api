package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchRouterRegistersBrowserAgentWithoutLegacyWorkerRoutes(t *testing.T) {
	router := gin.New()
	cfg := &config.Config{
		OfficeAgent: config.OfficeAgentConfig{Enabled: true, WorkerToken: strings.Repeat("x", 32)},
	}
	handlers := &handler.Handlers{
		Admin:                  &handler.AdminHandlers{Workbench: &admin.WorkbenchHandler{}},
		MCPOAuth:               handler.NewMCPOAuthHandler(nil, nil, nil, nil, cfg),
		OfficeAgent:            &handler.OfficeAgentHandler{},
		OfficeResources:        &handler.OfficeResourcesHandler{},
		BrowserModel:           &handler.BrowserModelOperationHandler{},
		NativeConversationSync: &handler.NativeConversationSyncHandler{},
	}
	next := func(c *gin.Context) { c.Next() }
	registerRoutes(router, handlers, next, next, next, next, next, next, nil, nil, nil, nil, nil, cfg, nil)

	registered := make(map[string]bool)
	for _, route := range router.Routes() {
		require.False(t, strings.HasPrefix(route.Path, "/internal/office-agent/"), "%s %s", route.Method, route.Path)
		registered[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{
		"POST /v1/responses",
		"GET /api/v1/workbench/chat/status",
		"GET /api/v1/workbench/chat/models",
		"GET /api/v1/workbench/chat/resources/:version_id/access",
		"GET /api/v1/admin/workbench/chat/resources",
		"POST /api/v1/workbench/model-operations/:operation_id",
		"GET /api/v1/workbench/model-operations/:operation_id/events",
		"GET /api/v1/workbench/native-conversations",
	} {
		require.True(t, registered[route], "%s is missing", route)
	}
	for _, retired := range []struct{ method, path string }{
		{http.MethodGet, "/internal/office-agent/v1/runs/old-id/workspace"},
		{http.MethodPost, "/api/v1/workbench/chat/resources/old-id/print-preview"},
		{http.MethodGet, "/api/v1/admin/workbench/office-nodes"},
		{http.MethodPost, "/api/v1/admin/workbench/office-nodes"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(retired.method, retired.path, nil))
		require.Equal(t, http.StatusNotFound, response.Code, retired.path)
	}
}
