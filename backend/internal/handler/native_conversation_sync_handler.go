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
	if c.Query("view") == "sync" {
		record, err := h.service.Summary(c.Request.Context(), userID, id)
		if response.ErrorFrom(c, err) {
			return
		}
		version := strconv.FormatInt(record.Revision, 10)
		if record.PinRevision > 0 {
			version += ":" + strconv.FormatInt(record.ArchiveRevision, 10) + ":" + strconv.FormatInt(record.PinRevision, 10)
		} else if record.ArchiveRevision > 0 {
			version += ":" + strconv.FormatInt(record.ArchiveRevision, 10)
		}
		etag := strconv.Quote(version)
		c.Header("ETag", etag)
		if service.CodexModelsManifestETagMatches(c.GetHeader("If-None-Match"), etag) {
			c.Status(http.StatusNotModified)
			return
		}
		response.Success(c, record)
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
	KeepFiles        bool  `json:"keep_files,omitempty"`
}

func (h *NativeConversationSyncHandler) DeletePreview(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	count, err := h.service.DeletePreview(c.Request.Context(), userID, id)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"exclusive_files": count})
	}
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
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF || input.ExpectedRevision < 0 {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return
	}
	record, conflict, err := h.service.Delete(c.Request.Context(), userID, id, input.ExpectedRevision, input.KeepFiles)
	if response.ErrorFrom(c, err) {
		return
	}
	if conflict {
		c.JSON(http.StatusConflict, response.Response{Code: http.StatusConflict, Message: "Native conversation changed on another device", Reason: "NATIVE_CONVERSATION_CONFLICT", Data: record})
		return
	}
	response.Success(c, record)
}

func (h *NativeConversationSyncHandler) Changes(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	after, afterErr := strconv.ParseInt(c.DefaultQuery("after_revision", "0"), 10, 64)
	before, beforeErr := strconv.ParseInt(c.DefaultQuery("before_revision", "0"), 10, 64)
	through, throughErr := strconv.ParseInt(c.DefaultQuery("through_revision", "0"), 10, 64)
	tail, tailErr := strconv.ParseBool(c.DefaultQuery("tail", "false"))
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if afterErr != nil || beforeErr != nil || throughErr != nil || tailErr != nil || limitErr != nil {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return
	}
	result, err := h.service.Changes(c.Request.Context(), userID, id, service.NativeConversationChangeQuery{
		After: after, Before: before, Through: through, Tail: tail, Limit: limit,
	})
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *NativeConversationSyncHandler) AppendTurn(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	var input service.NativeConversationAppend
	if !decodeNativeConversationMutation(c, &input, service.NativeConversationMutationMaxBytes) {
		return
	}
	result, conflict, err := h.service.Append(c.Request.Context(), userID, id, input)
	writeNativeConversationMutation(c, result, conflict, err)
}

func (h *NativeConversationSyncHandler) Rename(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	var input service.NativeConversationRename
	if !decodeNativeConversationMutation(c, &input, 4096) {
		return
	}
	result, conflict, err := h.service.Rename(c.Request.Context(), userID, id, input)
	writeNativeConversationMutation(c, result, conflict, err)
}

func (h *NativeConversationSyncHandler) Archive(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	var input service.NativeConversationArchive
	if !decodeNativeConversationMutation(c, &input, 4096) {
		return
	}
	result, conflict, err := h.service.Archive(c.Request.Context(), userID, id, input)
	writeNativeConversationMutation(c, result, conflict, err)
}

// Pin 处理当前账号下会话置顶/取消置顶请求。
func (h *NativeConversationSyncHandler) Pin(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	var input service.NativeConversationPin
	if !decodeNativeConversationMutation(c, &input, 4096) {
		return
	}
	result, conflict, err := h.service.Pin(c.Request.Context(), userID, id, input)
	writeNativeConversationMutation(c, result, conflict, err)
}

func (h *NativeConversationSyncHandler) Fork(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	var input service.NativeConversationFork
	if !decodeNativeConversationMutation(c, &input, 4096) {
		return
	}
	result, conflict, err := h.service.Fork(c.Request.Context(), userID, id, input)
	writeNativeConversationMutation(c, result, conflict, err)
}

func decodeNativeConversationMutation(c *gin.Context, input any, maxBytes int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes))
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil || decoder.Decode(new(any)) != io.EOF {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return false
	}
	return true
}

func writeNativeConversationMutation(c *gin.Context, result service.NativeConversationMutation, conflict bool, err error) {
	if response.ErrorFrom(c, err) {
		return
	}
	if conflict {
		c.JSON(http.StatusConflict, response.Response{
			Code: http.StatusConflict, Reason: "NATIVE_CONVERSATION_CONFLICT",
			Message: "Native conversation changed on another device", Data: result.Conversation,
		})
		return
	}
	response.Success(c, result)
}
