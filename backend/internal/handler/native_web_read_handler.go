package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const nativeWebReadMaxRequestBytes = 8 << 10

type nativeWebReadAPI interface {
	Submit(ctx context.Context, userID, keyID, workbenchGroupID int64, purpose, operationID, rawURL string) (service.NativeWebReadReceipt, error)
	Get(ctx context.Context, userID, keyID, workbenchGroupID int64, purpose, operationID string) (service.NativeWebReadReceipt, error)
	Purge(ctx context.Context, userID, keyID int64, purpose, operationID string) error
}

type NativeWebReadHandler struct{ reads nativeWebReadAPI }

func NewNativeWebReadHandler(reads *service.NativeWebReadService) *NativeWebReadHandler {
	return &NativeWebReadHandler{reads: reads}
}

type nativeWebReadRequest struct {
	OperationID string `json:"operation_id"`
	URL         string `json:"url"`
}

func (h *NativeWebReadHandler) Submit(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	key, groupID := webToolRequestKey(c)
	if key == nil {
		response.Unauthorized(c, "API key required")
		return
	}
	if encoding := c.GetHeader("Content-Encoding"); encoding != "" && encoding != "identity" {
		response.ErrorFrom(c, service.ErrNativeWebReadInvalid)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, nativeWebReadMaxRequestBytes)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil || !json.Valid(body) {
		response.ErrorFrom(c, service.ErrNativeWebReadInvalid)
		return
	}
	if _, conflict := requestmodel.ConflictingField("application/json", body); conflict {
		response.ErrorFrom(c, service.ErrNativeWebReadInvalid)
		return
	}
	var request nativeWebReadRequest
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		response.ErrorFrom(c, service.ErrNativeWebReadInvalid)
		return
	}
	receipt, err := h.reads.Submit(c.Request.Context(), key.UserID, key.ID, groupID, key.Purpose, request.OperationID, request.URL)
	if response.ErrorFrom(c, err) {
		return
	}
	if receipt.Status == service.NativeWebReadRunning {
		response.Accepted(c, receipt)
		return
	}
	response.Success(c, receipt)
}

func (h *NativeWebReadHandler) Get(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	key, groupID := webToolRequestKey(c)
	if key == nil {
		response.Unauthorized(c, "API key required")
		return
	}
	receipt, err := h.reads.Get(c.Request.Context(), key.UserID, key.ID, groupID, key.Purpose, c.Param("operation_id"))
	if !response.ErrorFrom(c, err) {
		response.Success(c, receipt)
	}
}

func (h *NativeWebReadHandler) Delete(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil {
		response.Unauthorized(c, "API key required")
		return
	}
	if !response.ErrorFrom(c, h.reads.Purge(c.Request.Context(), key.UserID, key.ID, key.Purpose, c.Param("operation_id"))) {
		response.Success(c, gin.H{"message": "Page-read content deleted"})
	}
}
