package admin

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type RawdataHandler struct {
	control *service.RawdataControl
	probe   chan struct{}
}

func NewRawdataHandler(control *service.RawdataControl) *RawdataHandler {
	return &RawdataHandler{control: control, probe: make(chan struct{}, 1)}
}

func RequireRawdataAdminSession(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if c.GetString("auth_method") != service.AuditAuthMethodJWT {
		response.Forbidden(c, "Rawdata 需要管理员登录会话")
		c.Abort()
		return
	}
	c.Next()
}

func (h *RawdataHandler) GetConfig(c *gin.Context) {
	cfg, err := h.control.Config(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

func (h *RawdataHandler) UpdateConfig(c *gin.Context) {
	var req service.RawdataUpdateRequest
	if !bindRawdataJSON(c, &req) {
		return
	}
	cfg, err := h.control.Save(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{
		"config_version": cfg.Version, "enabled": cfg.Enabled, "storage_mode": cfg.StorageMode,
		"group_count": len(cfg.GroupIDs), "user_scope": cfg.UserScope, "user_count": len(cfg.UserIDs),
		"model_count": len(cfg.ModelAllowlist), "pause_upload": cfg.PauseUpload, "secret_cleared": req.ClearSecretAccessKey,
	})
	response.Success(c, cfg)
}

func (h *RawdataHandler) TestS3(c *gin.Context) {
	var req service.RawdataTestS3Request
	if !bindRawdataJSON(c, &req) {
		return
	}
	select {
	case h.probe <- struct{}{}:
		defer func() { <-h.probe }()
	default:
		response.Error(c, http.StatusConflict, "已有 S3 测试在运行")
		return
	}
	if err := h.control.TestS3(c.Request.Context(), req); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"config_version": req.ExpectedVersion})
	response.Success(c, gin.H{"ok": true})
}

func (h *RawdataHandler) Status(c *gin.Context) {
	response.Success(c, h.control.Status())
}

func (h *RawdataHandler) Batches(c *gin.Context) {
	batches := []rawdata.Batch{}
	manager := h.control.Manager()
	if manager != nil {
		batches = manager.Batches()
	}
	response.Success(c, gin.H{"node": h.control.Node(), "batches": batches})
}

func (h *RawdataHandler) Download(c *gin.Context) {
	id := c.Param("id")
	manager := h.control.Manager()
	if manager == nil {
		rawdataBatchError(c, os.ErrNotExist)
		return
	}
	file, err := manager.OpenBatch(id)
	if err != nil {
		rawdataBatchError(c, err)
		return
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		rawdataBatchError(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"batch_id": id})
	filename := filepath.Base(file.Name())
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	c.Header("Content-Type", "application/json")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, filename, info.ModTime(), file)
}

func (h *RawdataHandler) DeleteBatch(c *gin.Context) {
	id := c.Param("id")
	manager := h.control.Manager()
	if manager == nil {
		rawdataBatchError(c, os.ErrNotExist)
		return
	}
	if err := manager.DeleteBatch(id); err != nil {
		rawdataBatchError(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"batch_id": id})
	response.Success(c, gin.H{"ok": true})
}

func bindRawdataJSON(c *gin.Context, req any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	if err := c.ShouldBindJSON(req); err != nil {
		response.BadRequest(c, "Rawdata 配置格式无效")
		return false
	}
	return true
}

func rawdataBatchError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		response.NotFound(c, "当前节点没有该采集文件")
	case errors.Is(err, rawdata.ErrBatchInUse):
		response.Error(c, http.StatusConflict, "该采集文件正在上传，请稍后删除")
	default:
		response.InternalError(c, "无法访问当前节点采集文件")
	}
}
