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
}

func (r *nativeProjectsRequestRepository) ListNativeProjects(context.Context, int64) (service.NativeProjects, error) {
	return service.NativeProjects{}, nil
}

func (r *nativeProjectsRequestRepository) PutNativeProject(_ context.Context, _ int64, _ string, _ service.NativeProjectPut) (service.NativeProject, bool, error) {
	r.calls++
	return service.NativeProject{}, false, nil
}

func (r *nativeProjectsRequestRepository) PutNativeProjectMembership(_ context.Context, _ int64, id string, input service.NativeProjectMembershipPut) (service.NativeProjectMembership, bool, error) {
	r.calls++
	r.lastMembership = input
	return service.NativeProjectMembership{ConversationID: id, ProjectID: input.ProjectID, Revision: input.ExpectedRevision + 1}, false, nil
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
