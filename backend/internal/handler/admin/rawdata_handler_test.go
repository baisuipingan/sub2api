package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRawdataAdminRequiresInteractiveSession(t *testing.T) {
	for _, method := range []string{service.AuditAuthMethodJWT, service.AuditAuthMethodAdminAPIKey, service.AuditAuthMethodMCPOAuth, ""} {
		router := gin.New()
		router.Use(func(c *gin.Context) { c.Set("auth_method", method) })
		router.GET("/rawdata", RequireRawdataAdminSession, func(c *gin.Context) { c.Status(http.StatusNoContent) })
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/rawdata", nil))
		require.Equal(t, "private, no-store", recorder.Header().Get("Cache-Control"))
		if method == service.AuditAuthMethodJWT {
			require.Equal(t, http.StatusNoContent, recorder.Code)
		} else {
			require.Equal(t, http.StatusForbidden, recorder.Code)
		}
	}
}
