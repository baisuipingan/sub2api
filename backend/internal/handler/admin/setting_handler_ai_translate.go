package admin

import (
	"errors"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const adminAITranslateMaxRequestBytes int64 = 128 * 1024

// GetAITranslateConfig 获取管理端站内内容 AI 翻译助手配置（密钥脱敏）
// GET /api/v1/admin/settings/ai-translate
func (h *SettingHandler) GetAITranslateConfig(c *gin.Context) {
	cfg, err := h.settingService.GetAdminAITranslateConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// UpdateAITranslateConfig 更新管理端站内内容 AI 翻译助手配置
// PUT /api/v1/admin/settings/ai-translate
func (h *SettingHandler) UpdateAITranslateConfig(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, adminAITranslateMaxRequestBytes)

	var req service.UpdateAdminAITranslateConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数无效: "+err.Error())
		return
	}

	updated, err := h.settingService.UpdateAdminAITranslateConfig(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, updated)
}

// TranslateContent 调用已配置的 AI 翻译助手将站内文案翻译为目标语言
// POST /api/v1/admin/settings/ai-translate/translate
func (h *SettingHandler) TranslateContent(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, adminAITranslateMaxRequestBytes)

	var req service.AdminAITranslateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请求参数无效: "+err.Error())
		return
	}

	res, err := h.settingService.TranslateAdminContent(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}

// ListAITranslateModels 拉取当前配置的 API Key 可用模型列表
// POST /api/v1/admin/settings/ai-translate/models
func (h *SettingHandler) ListAITranslateModels(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, adminAITranslateMaxRequestBytes)

	var req service.AdminAITranslateModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		response.BadRequest(c, "请求参数无效: "+err.Error())
		return
	}

	res, err := h.settingService.ListAdminAITranslateModels(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, res)
}
