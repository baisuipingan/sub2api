package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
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
		"config_version": cfg.Version, "enabled": cfg.Enabled, "group_count": len(cfg.GroupIDs),
		"excluded_user_count": len(cfg.ExcludedUserIDs), "model_count": len(cfg.ModelAllowlist),
		"secret_cleared": req.ClearSecretAccessKey,
	})
	response.Success(c, cfg)
}

// UpdatePause 暂停或恢复所有节点的上传；采集写入不受影响。
func (h *RawdataHandler) UpdatePause(c *gin.Context) {
	var req service.RawdataPauseRequest
	if !bindRawdataJSON(c, &req) {
		return
	}
	cfg, err := h.control.UpdatePause(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"config_version": cfg.Version, "pause_upload": cfg.PauseUpload})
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
		"s3_can_write":   caps.CanWrite,
		"s3_can_list":    caps.CanList,
		"s3_can_delete":  caps.CanDelete,
	})
	response.Success(c, gin.H{"ok": true, "s3_capabilities": caps})
}

// Overview 返回本节点的采集状态、计数和本机文件。
func (h *RawdataHandler) Overview(c *gin.Context) {
	response.Success(c, h.control.Overview(c.Request.Context()))
}

// UploadFile 立即上传本机一个文件：写入中的文件先按当前内容封存，排在队首。
func (h *RawdataHandler) UploadFile(c *gin.Context) {
	id := c.Param("id")
	if err := h.control.UploadFile(id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	middleware.SetAuditExtra(c, map[string]any{"file_id": id})
	response.Success(c, gin.H{"queued": true})
}

// ListS3Objects 列举当前存储桶前缀下的 Rawdata 文件，可按日期和模型筛选，并返回探测权限。
func (h *RawdataHandler) ListS3Objects(c *gin.Context) {
	limit := 200
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 && parsed <= 500 {
			limit = parsed
		}
	}
	res, err := h.control.ListS3Objects(c.Request.Context(), strings.TrimSpace(c.Query("date")), strings.TrimSpace(c.Query("model")), limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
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
