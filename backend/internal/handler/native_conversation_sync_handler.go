package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type NativeConversationSyncHandler struct {
	service *service.NativeConversationSyncService
}

func NewNativeConversationSyncHandler(svc *service.NativeConversationSyncService) *NativeConversationSyncHandler {
	return &NativeConversationSyncHandler{service: svc}
}

func (h *NativeConversationSyncHandler) identity(c *gin.Context) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Authentication required")
		return 0, false
	}
	return subject.UserID, true
}

func nativeSyncID(c *gin.Context) (string, bool) {
	raw := strings.ToLower(c.Param("id"))
	id, err := uuid.Parse(raw)
	if err != nil || id.Version() != 4 || id.String() != raw {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return "", false
	}
	return raw, true
}

func (h *NativeConversationSyncHandler) List(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			response.ErrorFrom(c, service.ErrNativeConversationInvalid)
			return
		}
		limit = parsed
	}
	items, next, err := h.service.List(c.Request.Context(), userID, c.Query("cursor"), limit)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"items": items, "next_cursor": next})
}

func (h *NativeConversationSyncHandler) Get(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	record, err := h.service.Get(c.Request.Context(), userID, id)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, record)
}

type nativeConversationPutRequest struct {
	ExpectedRevision int64                              `json:"expected_revision"`
	BranchFrom       string                             `json:"branch_from,omitempty"`
	Snapshot         service.NativeConversationSnapshot `json:"snapshot"`
}

func (h *NativeConversationSyncHandler) Put(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.NativeConversationSnapshotMaxBytes+(64<<10))
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	var input nativeConversationPutRequest
	if err := decoder.Decode(&input); err != nil {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF || input.ExpectedRevision < 0 {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return
	}
	record, conflict, err := h.service.Put(c.Request.Context(), userID, id, input.ExpectedRevision, input.BranchFrom, input.Snapshot)
	if response.ErrorFrom(c, err) {
		return
	}
	if conflict {
		c.JSON(http.StatusConflict, response.Response{Code: http.StatusConflict, Message: "Native conversation changed on another device", Reason: "NATIVE_CONVERSATION_CONFLICT", Data: record})
		return
	}
	response.Success(c, record)
}

type nativeConversationDeleteRequest struct {
	ExpectedRevision int64 `json:"expected_revision"`
}

func (h *NativeConversationSyncHandler) Delete(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	var input nativeConversationDeleteRequest
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.ExpectedRevision < 0 {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return
	}
	record, conflict, err := h.service.Delete(c.Request.Context(), userID, id, input.ExpectedRevision)
	if response.ErrorFrom(c, err) {
		return
	}
	if conflict {
		c.JSON(http.StatusConflict, response.Response{Code: http.StatusConflict, Message: "Native conversation changed on another device", Reason: "NATIVE_CONVERSATION_CONFLICT", Data: record})
		return
	}
	response.Success(c, record)
}
