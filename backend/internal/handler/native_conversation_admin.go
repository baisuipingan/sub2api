package handler

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func nativeAdminNumber(c *gin.Context, name string, fallback int64, min int64) (int64, bool) {
	raw, ok := c.GetQuery(name)
	if !ok {
		return fallback, true
	}
	number, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || number < min {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return 0, false
	}
	return number, true
}

func (h *NativeConversationSyncHandler) AdminList(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userID, ok := nativeAdminNumber(c, "user_id", 0, 1)
	if !ok {
		return
	}
	limit, ok := nativeAdminNumber(c, "limit", 20, 1)
	if !ok {
		return
	}
	if limit > 50 {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return
	}
	result, err := h.service.AdminList(c.Request.Context(), userID, c.Query("cursor"), int(limit))
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}

func (h *NativeConversationSyncHandler) AdminDetail(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	userID, ok := nativeAdminNumber(c, "user_id", 0, 1)
	if !ok || userID == 0 {
		if ok {
			response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		}
		return
	}
	before, ok := nativeAdminNumber(c, "before_revision", 0, 1)
	if !ok {
		return
	}
	result, err := h.service.AdminDetail(c.Request.Context(), userID, id, before)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}
