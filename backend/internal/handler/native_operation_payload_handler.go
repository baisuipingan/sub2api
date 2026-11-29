package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type nativeOperationPayloadAPI interface {
	Purge(ctx context.Context, userID int64, operationID string) error
}

type NativeOperationPayloadHandler struct {
	payloads nativeOperationPayloadAPI
}

func NewNativeOperationPayloadHandler(payloads *service.NativeOperationPayloadService) *NativeOperationPayloadHandler {
	return &NativeOperationPayloadHandler{payloads: payloads}
}

func (h *NativeOperationPayloadHandler) Delete(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Authentication required")
		return
	}
	c.Header("Cache-Control", "no-store")
	if !response.ErrorFrom(c, h.payloads.Purge(c.Request.Context(), subject.UserID, c.Param("operation_id"))) {
		response.Success(c, gin.H{"message": "Operation content deleted"})
	}
}
