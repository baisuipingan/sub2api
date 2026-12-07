package admin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *WorkbenchHandler) GetExtensions(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	result, err := h.service.WorkbenchExtensions(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *WorkbenchHandler) UpdateExtensions(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	var policy *service.WorkbenchExtensionPolicy
	if err := decoder.Decode(&policy); err != nil || policy == nil || decoder.Decode(&struct{}{}) != io.EOF {
		response.ErrorFrom(c, service.ErrWorkbenchExtensionsInvalid)
		return
	}
	result, err := h.service.UpdateWorkbenchExtensions(c.Request.Context(), *policy)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
