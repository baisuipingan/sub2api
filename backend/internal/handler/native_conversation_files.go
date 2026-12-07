package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *NativeConversationSyncHandler) FileReady(c *gin.Context) {
	userID, ok := h.identity(c)
	if !ok {
		return
	}
	id, ok := nativeSyncID(c)
	if !ok {
		return
	}
	var input service.NativeConversationFileReady
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		response.ErrorFrom(c, service.ErrNativeConversationInvalid)
		return
	}
	result, err := h.service.FileReady(c.Request.Context(), userID, id, input)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, result)
}
