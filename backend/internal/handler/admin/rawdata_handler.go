package admin

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/rawdata"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type RawdataHandler struct {
	control    *service.RawdataControl
	probe      chan struct{}
	downloadMu sync.Mutex
	downloads  map[string]*rawdataDownloadGrant
}

func NewRawdataHandler(control *service.RawdataControl) *RawdataHandler {
	return &RawdataHandler{control: control, probe: make(chan struct{}, 1), downloads: make(map[string]*rawdataDownloadGrant)}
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
	caps, err := h.control.TestS3(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{
		"config_version": req.ExpectedVersion,
		"s3_can_list":    caps.CanList,
		"s3_can_delete":  caps.CanDelete,
	})
	response.Success(c, gin.H{"ok": true, "s3_capabilities": caps})
}

func (h *RawdataHandler) Status(c *gin.Context) {
	response.Success(c, h.control.Status(c.Request.Context()))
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
	middleware.SetAuditExtra(c, map[string]any{"batch_id": id})
	serveRawdataFile(c, file)
}

func serveRawdataFile(c *gin.Context, file *os.File) {
	info, err := file.Stat()
	if err != nil {
		rawdataBatchError(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	filename := filepath.Base(file.Name())
	contentType := "application/json"
	if strings.HasSuffix(filename, ".zip") {
		contentType = "application/zip"
	} else if strings.HasSuffix(filename, ".jsonl") {
		contentType = "application/x-ndjson"
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	c.Header("Content-Type", contentType)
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

func (h *RawdataHandler) FlushBatch(c *gin.Context) {
	manager := h.control.Manager()
	if manager == nil {
		response.Success(c, gin.H{"flushed": false})
		return
	}
	flushed := manager.Flush(c.Request.Context())
	middleware.SetAuditExtra(c, map[string]any{"flushed": flushed})
	response.Success(c, gin.H{"flushed": flushed})
}

// UploadBatch 把本机一个采集文件加入手动上传队列，排在自动上传之前。
// 暂停自动上传时也能用；本地模式采集的文件会传到当前 S3 存储桶。
func (h *RawdataHandler) UploadBatch(c *gin.Context) {
	id := c.Param("id")
	manager := h.control.Manager()
	if manager == nil {
		rawdataBatchError(c, os.ErrNotExist)
		return
	}
	if err := manager.RequestUpload(id); err != nil {
		rawdataBatchError(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"batch_id": id})
	response.Success(c, gin.H{"queued": true})
}

type rawdataBatchDeleteRequest struct {
	IDs      []string `json:"ids"`
	DeleteS3 bool     `json:"delete_s3"`
}

// BatchDeleteBatches 批量删除本机批次，可选联动删除已上传的 S3 远端对象。
func (h *RawdataHandler) BatchDeleteBatches(c *gin.Context) {
	var req rawdataBatchDeleteRequest
	if !bindRawdataJSON(c, &req) {
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 500 {
		response.BadRequest(c, "请选择 1 到 500 个批次进行删除")
		return
	}
	res := h.control.BatchDeleteLocal(c.Request.Context(), req.IDs, req.DeleteS3)
	middleware.SetAuditExtra(c, map[string]any{
		"requested":  len(req.IDs),
		"deleted":    len(res.DeletedIDs),
		"delete_s3":  req.DeleteS3,
		"s3_deleted": len(res.S3Deleted),
	})
	response.Success(c, res)
}

// ListS3Objects 列举当前 S3 前缀下可管理的 Rawdata 对象，并返回探测权限。
func (h *RawdataHandler) ListS3Objects(c *gin.Context) {
	limit := 200
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}
	objects, caps, err := h.control.ListS3Objects(c.Request.Context(), limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"objects": objects, "s3_capabilities": caps})
}

func (h *RawdataHandler) PrepareS3Download(c *gin.Context) {
	var req struct {
		Filename string `json:"filename"`
	}
	if !bindRawdataJSON(c, &req) {
		return
	}
	if req.Filename == "" {
		response.BadRequest(c, "请选择一个 S3 采集文件")
		return
	}
	url, err := h.control.S3DownloadURL(c.Request.Context(), req.Filename)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"object_key": req.Filename})
	response.Success(c, gin.H{"url": url})
}

type rawdataS3DeleteRequest struct {
	Filenames []string `json:"filenames"`
}

// DeleteS3Objects 批量删除当前 S3 前缀下的 Rawdata 远端对象。
func (h *RawdataHandler) DeleteS3Objects(c *gin.Context) {
	var req rawdataS3DeleteRequest
	if !bindRawdataJSON(c, &req) {
		return
	}
	if len(req.Filenames) == 0 || len(req.Filenames) > 500 {
		response.BadRequest(c, "请选择 1 到 500 个 S3 文件进行删除")
		return
	}
	res, err := h.control.DeleteS3Objects(c.Request.Context(), req.Filenames)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{
		"requested": len(req.Filenames),
		"deleted":   len(res.Deleted),
	})
	response.Success(c, res)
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
	case errors.Is(err, rawdata.ErrBatchUploaded):
		response.Error(c, http.StatusConflict, "该采集文件已上传")
	case errors.Is(err, rawdata.ErrUploadUnavailable):
		response.Error(c, http.StatusConflict, "当前节点无法上传：请确认存储模式为 S3，且最新设置已在本节点生效")
	default:
		response.InternalError(c, "无法访问当前节点采集文件")
	}
}
