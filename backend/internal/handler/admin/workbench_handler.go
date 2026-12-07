package admin

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type WorkbenchHandler struct {
	service *service.WorkbenchAdminService
	storage *service.PrivateFileStorageService
}

func NewWorkbenchHandler(svc *service.WorkbenchAdminService, storage *service.PrivateFileStorageService) *WorkbenchHandler {
	return &WorkbenchHandler{service: svc, storage: storage}
}

func (h *WorkbenchHandler) GetConfig(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	result, err := h.service.GetConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *WorkbenchHandler) ModelProfiles(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	result, err := h.service.ModelProfiles(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *WorkbenchHandler) ExportModelProfileCatalog(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	result, err := h.service.ExportModelProfileCatalog(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *WorkbenchHandler) ImportModelProfileCatalog(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, service.WorkbenchProfileCatalogMaxBytes))
	if err != nil {
		response.ErrorFrom(c, service.ErrWorkbenchProfileCatalogInvalid)
		return
	}
	result, err := h.service.ImportModelProfileCatalog(c.Request.Context(), body)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *WorkbenchHandler) ResetModelProfileCatalog(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	result, err := h.service.ResetModelProfileCatalog(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *WorkbenchHandler) UpdateConfig(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
	decoder.DisallowUnknownFields()
	var cfg *service.WorkbenchConfig
	if err := decoder.Decode(&cfg); err != nil || cfg == nil || decoder.Decode(&struct{}{}) != io.EOF {
		response.ErrorFrom(c, service.ErrWorkbenchInvalid)
		return
	}
	result, err := h.service.UpdateConfig(c.Request.Context(), *cfg)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func allowWorkbenchAdmin(c *gin.Context) bool {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "workbench administration requires full administrator access")
		return false
	}
	c.Header("Cache-Control", "no-store")
	return true
}

func (h *WorkbenchHandler) GetStorage(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	config, err := h.storage.GetOfficeStorageSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, config)
}

func (h *WorkbenchHandler) UpdateStorage(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	var cfg service.OfficeStorageSettings
	if !readWorkbenchStorageConfig(c, &cfg) {
		return
	}
	config, err := h.storage.UpdateOfficeStorageSettings(c.Request.Context(), cfg)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, config)
}

func (h *WorkbenchHandler) TestStorage(c *gin.Context) {
	if !allowWorkbenchAdmin(c) {
		return
	}
	var cfg service.OfficeStorageSettings
	if !readWorkbenchStorageConfig(c, &cfg) {
		return
	}
	if err := h.storage.TestOfficeStorageConnection(c.Request.Context(), cfg); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"ok": true})
}

func readWorkbenchStorageConfig(c *gin.Context, cfg *service.OfficeStorageSettings) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(cfg); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		response.ErrorFrom(c, service.ErrOfficeStorageConfigInvalid)
		return false
	}
	return true
}
