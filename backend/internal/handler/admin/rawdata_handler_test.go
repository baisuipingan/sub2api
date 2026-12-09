package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func TestRawdataBrowserDownloadRequiresGrantCookieAndStreamsAttachment(t *testing.T) {
	h := NewRawdataHandler(nil)
	dir := t.TempDir()
	path := filepath.Join(dir, "batch.jsonl")
	require.NoError(t, os.WriteFile(path, []byte("first\nsecond\n"), 0600))
	router := gin.New()
	const preparationPath = "/api/v1/admin/settings/rawdata/batches/test/download-grant"
	router.POST(preparationPath, func(c *gin.Context) {
		if c.Request.Header.Get("Authorization") == "Bearer test-session" {
			c.Set("auth_method", service.AuditAuthMethodJWT)
		}
	}, RequireRawdataAdminSession, func(c *gin.Context) {
		file, err := os.Open(path)
		require.NoError(t, err)
		h.issueBrowserDownload(c, file)
	})
	router.GET("/api/v1/rawdata-download/:grant", h.BrowserDownload)

	issue := httptest.NewRequest(http.MethodPost, preparationPath, nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, issue)
	require.Equal(t, http.StatusForbidden, recorder.Code)
	issue.Header.Set("Authorization", "Bearer test-session")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, issue)
	require.Equal(t, http.StatusOK, recorder.Code)
	var envelope struct {
		Data struct {
			ID string `json:"grant_id"`
		}
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	require.NotEmpty(t, envelope.Data.ID)
	downloadPath := "/api/v1/rawdata-download/" + envelope.Data.ID
	cookies := recorder.Result().Cookies()
	require.Len(t, cookies, 1)
	cookie := cookies[0]
	require.Equal(t, downloadPath, cookie.Path)
	require.True(t, cookie.Secure && cookie.HttpOnly)
	require.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	require.NoError(t, os.Remove(path))

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, downloadPath, nil))
	require.Equal(t, http.StatusForbidden, recorder.Code)
	req := httptest.NewRequest(http.MethodGet, downloadPath, nil)
	req.AddCookie(cookie)
	req.Header.Set("Range", "bytes=6-")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	require.Equal(t, http.StatusPartialContent, recorder.Code)
	require.Equal(t, "second\n", recorder.Body.String())
	require.Equal(t, "attachment; filename=batch.jsonl", recorder.Header().Get("Content-Disposition"))
	require.Equal(t, "private, no-store", recorder.Header().Get("Cache-Control"))
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	require.Equal(t, http.StatusForbidden, recorder.Code)
}
