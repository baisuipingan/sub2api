package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type nativeProjectsRequestRepository struct {
	lastMembership service.NativeProjectMembershipPut
	calls          int
	deleteUserID   int64
	deleteID       string
	deleteInput    service.NativeProjectDelete
}

func (r *nativeProjectsRequestRepository) ListNativeProjects(context.Context, int64) (service.NativeProjects, error) {
	return service.NativeProjects{}, nil
}

func (r *nativeProjectsRequestRepository) PutNativeProject(_ context.Context, _ int64, _ string, _ service.NativeProjectPut) (service.NativeProject, bool, error) {
	r.calls++
	return service.NativeProject{}, false, nil
}

func (r *nativeProjectsRequestRepository) DeleteNativeProject(_ context.Context, userID int64, id string, input service.NativeProjectDelete) (service.NativeProjectDeletion, *service.NativeProject, error) {
	r.calls++
	r.deleteUserID, r.deleteID, r.deleteInput = userID, id, input
	if input.ExpectedRevision == 1 {
		return service.NativeProjectDeletion{}, &service.NativeProject{ID: id, Revision: 2}, nil
	}
	return service.NativeProjectDeletion{Deleted: true, ConversationIDs: []string{}, KeptFiles: input.KeepFiles}, nil, nil
}

func (r *nativeProjectsRequestRepository) GetNativeProjectDeletion(_ context.Context, _ int64, _ string) (service.NativeProjectDeletion, error) {
	return service.NativeProjectDeletion{Deleted: true, ConversationIDs: []string{}, KeptFiles: true}, nil
}

func (r *nativeProjectsRequestRepository) PreviewNativeProjectDeletion(_ context.Context, _ int64, _ string) (service.NativeProjectDeletePreview, error) {
	return service.NativeProjectDeletePreview{Conversations: 2, ProjectFiles: 3, ExclusiveFiles: 4}, nil
}

func (r *nativeProjectsRequestRepository) PutNativeProjectMembership(_ context.Context, _ int64, id string, input service.NativeProjectMembershipPut) (service.NativeProjectMembership, bool, error) {
	r.calls++
	r.lastMembership = input
	return service.NativeProjectMembership{ConversationID: id, ProjectID: input.ProjectID, Revision: input.ExpectedRevision + 1}, false, nil
}

func TestNativeProjectsHandlerDeleteRequiresOwnerSessionAndExplicitRevision(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &nativeProjectsRequestRepository{}
	h := NewNativeProjectsHandler(service.NewNativeProjectsService(repo))
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		if c.GetHeader("Test-Auth") == "signed-in" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
		}
	})
	engine.DELETE("/workbench/native-projects/:id", h.Delete)
	id := uuid.NewString()
	request := func(id, input string, signedIn bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodDelete, "/workbench/native-projects/"+id, strings.NewReader(input))
		if signedIn {
			req.Header.Set("Test-Auth", "signed-in")
		}
		engine.ServeHTTP(w, req)
		return w
	}
	require.Equal(t, http.StatusUnauthorized, request(id, `{"expected_revision":2}`, false).Code)
	require.Equal(t, http.StatusBadRequest, request(id, `{}`, true).Code)
	require.Equal(t, http.StatusBadRequest, request(id, `{"expected_revision":-1}`, true).Code)
	require.Equal(t, http.StatusBadRequest, request(id, `{"expected_revision":2,"user_id":7}`, true).Code)
	require.Equal(t, http.StatusBadRequest, request("bad-id", `{"expected_revision":2}`, true).Code)
	require.Zero(t, repo.calls)
	conflict := request(id, `{"expected_revision":1}`, true)
	require.Equal(t, http.StatusConflict, conflict.Code)
	require.Contains(t, conflict.Body.String(), "NATIVE_PROJECT_CONFLICT")
	require.Contains(t, conflict.Body.String(), `"revision":2`)
	result := request(id, `{"expected_revision":2,"keep_files":true}`, true)
	require.Equal(t, http.StatusOK, result.Code)
	require.Equal(t, "no-store", result.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"code":0,"message":"success","data":{"deleted":true,"conversation_ids":[],"kept_files":true}}`, result.Body.String())
	require.EqualValues(t, 42, repo.deleteUserID)
	require.Equal(t, id, repo.deleteID)
	require.Equal(t, service.NativeProjectDelete{ExpectedRevision: 2, KeepFiles: true}, repo.deleteInput)
}

func TestNativeProjectsHandlerExplicitNullableMembership(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &nativeProjectsRequestRepository{}
	h := NewNativeProjectsHandler(service.NewNativeProjectsService(repo))
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
	})
	projects := engine.Group("/workbench/native-projects")
	projects.PUT("/:id", h.Put)
	projects.PUT("/memberships/:id", h.PutMembership)

	id := uuid.NewString()
	const endpoint = "/workbench/native-projects/"
	request := func(path, input string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodPut, endpoint+path, strings.NewReader(input)))
		return w
	}

	require.Equal(t, http.StatusBadRequest, request(id, `{"name":"Project","expected_revision":0}`).Code)
	require.Equal(t, http.StatusBadRequest, request("memberships/"+id, `{"expected_revision":3}`).Code)
	require.Equal(t, http.StatusBadRequest, request("memberships/"+id, `{"project_id":null}`).Code)
	require.Equal(t, http.StatusBadRequest, request("memberships/"+id, `{"expected_revision":3,"project_id":null,"user_id":7}`).Code)
	require.Zero(t, repo.calls)

	result := request("memberships/"+id, `{"expected_revision":3,"project_id":null}`)
	require.Equal(t, http.StatusOK, result.Code)
	require.Equal(t, "no-store", result.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"code":0,"message":"success","data":{"conversation_id":"`+id+`","project_id":null,"revision":4}}`, result.Body.String())
	require.Equal(t, service.NativeProjectMembershipPut{ExpectedRevision: 3}, repo.lastMembership)
	require.Equal(t, 1, repo.calls)
}
