package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type NativeProjectsHandler struct {
	service *service.NativeProjectsService
}

func NewNativeProjectsHandler(svc *service.NativeProjectsService) *NativeProjectsHandler {
	return &NativeProjectsHandler{service: svc}
}

func nativeProjectIdentity(c *gin.Context) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Authentication required")
		return 0, false
	}
	return subject.UserID, true
}

func (h *NativeProjectsHandler) List(c *gin.Context) {
	userID, ok := nativeProjectIdentity(c)
	if !ok {
		return
	}
	catalog, err := h.service.List(c.Request.Context(), userID)
	if !response.ErrorFrom(c, err) {
		response.Success(c, catalog)
	}
}

func (h *NativeProjectsHandler) Put(c *gin.Context) {
	userID, ok := nativeProjectIdentity(c)
	if !ok {
		return
	}
	var input struct {
		Name             string `json:"name"`
		ExpectedRevision *int64 `json:"expected_revision"`
		FilesEnabled     *bool  `json:"files_enabled"`
	}
	if !decodeNativeProjectRequest(c, &input) || input.ExpectedRevision == nil || input.FilesEnabled == nil {
		response.ErrorFrom(c, service.ErrNativeProjectInvalid)
		return
	}
	record, conflict, err := h.service.Put(c.Request.Context(), userID, c.Param("id"), service.NativeProjectPut{
		Name: input.Name, ExpectedRevision: *input.ExpectedRevision, FilesEnabled: *input.FilesEnabled,
	})
	writeNativeProjectMutation(c, record, conflict, err)
}

func (h *NativeProjectsHandler) PutMembership(c *gin.Context) {
	userID, ok := nativeProjectIdentity(c)
	if !ok {
		return
	}
	var input struct {
		ProjectID        json.RawMessage `json:"project_id"`
		ExpectedRevision *int64          `json:"expected_revision"`
	}
	var projectID *string
	if !decodeNativeProjectRequest(c, &input) || input.ExpectedRevision == nil ||
		json.Unmarshal(input.ProjectID, &projectID) != nil {
		response.ErrorFrom(c, service.ErrNativeProjectInvalid)
		return
	}
	record, conflict, err := h.service.PutMembership(c.Request.Context(), userID, c.Param("id"), service.NativeProjectMembershipPut{
		ProjectID: projectID, ExpectedRevision: *input.ExpectedRevision,
	})
	writeNativeProjectMutation(c, record, conflict, err)
}

func (h *NativeProjectsHandler) Delete(c *gin.Context) {
	userID, ok := nativeProjectIdentity(c)
	if !ok {
		return
	}
	var input struct {
		ExpectedRevision *int64 `json:"expected_revision"`
		KeepFiles        bool   `json:"keep_files,omitempty"`
	}
	if !decodeNativeProjectRequest(c, &input) || input.ExpectedRevision == nil {
		response.ErrorFrom(c, service.ErrNativeProjectInvalid)
		return
	}
	result, conflict, err := h.service.Delete(c.Request.Context(), userID, c.Param("id"), service.NativeProjectDelete{
		ExpectedRevision: *input.ExpectedRevision, KeepFiles: input.KeepFiles,
	})
	if err != nil || conflict != nil {
		writeNativeProjectMutation(c, conflict, conflict != nil, err)
		return
	}
	response.Success(c, result)
}

func (h *NativeProjectsHandler) GetDeletion(c *gin.Context) {
	userID, ok := nativeProjectIdentity(c)
	if !ok {
		return
	}
	result, err := h.service.GetDeletion(c.Request.Context(), userID, c.Param("id"))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *NativeProjectsHandler) DeletePreview(c *gin.Context) {
	userID, ok := nativeProjectIdentity(c)
	if !ok {
		return
	}
	result, err := h.service.DeletePreview(c.Request.Context(), userID, c.Param("id"))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func decodeNativeProjectRequest(c *gin.Context, input any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(input) == nil && decoder.Decode(new(any)) == io.EOF
}

func writeNativeProjectMutation(c *gin.Context, record any, conflict bool, err error) {
	if response.ErrorFrom(c, err) {
		return
	}
	if conflict {
		c.JSON(http.StatusConflict, response.Response{Code: http.StatusConflict, Reason: "NATIVE_PROJECT_CONFLICT",
			Message: "Workbench project changed on another device", Data: record})
		return
	}
	response.Success(c, record)
}
