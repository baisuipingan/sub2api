package handler

import (
	"context"
	"encoding/json"
	"net/http"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type HaHaSearchHandler struct {
	search *service.HaHaSearchService
}

func NewHaHaSearchHandler(search *service.HaHaSearchService, coordinator *securityaudit.Coordinator) *HaHaSearchHandler {
	search.BindQueryAudit(func(ctx context.Context, key *service.APIKey, query string) error {
		return checkSecurityAuditHaHaSearch(ctx, coordinator, key, query)
	})
	return &HaHaSearchHandler{search: search}
}

type haHaSearchRequest struct {
	OperationID      string   `json:"operation_id" binding:"required"`
	APIKeyID         int64    `json:"api_key_id"`
	Query            string   `json:"query" binding:"required"`
	Limit            int      `json:"limit"`
	Provider         string   `json:"provider"`
	ExpectedPriceUSD *float64 `json:"expected_price_usd"`
}

func (h *HaHaSearchHandler) GatewaySearch(c *gin.Context) {
	key, groupID := webToolRequestKey(c)
	if key == nil {
		response.Unauthorized(c, "API key required")
		return
	}
	if groupID > 0 {
		const workbenchSearchMaxRequestBytes = 8 << 10
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, workbenchSearchMaxRequestBytes)
	}
	var req haHaSearchRequest
	if c.ShouldBindJSON(&req) != nil {
		response.ErrorFrom(c, service.ErrHaHaSearchInvalid)
		return
	}
	if req.APIKeyID != 0 && (groupID > 0 || req.APIKeyID != key.ID) {
		response.ErrorFrom(c, service.ErrHaHaSearchKey)
		return
	}
	op, err := h.search.Search(c.Request.Context(), service.HaHaSearchInput{
		UserID: key.UserID, APIKeyID: key.ID, OperationID: req.OperationID, Query: req.Query,
		Limit: req.Limit, Provider: req.Provider, ExpectedPriceUSD: req.ExpectedPriceUSD,
		WorkbenchGroupID: groupID,
	})
	if response.ErrorFrom(c, err) {
		return
	}
	if op.Status == service.HaHaSearchRunning {
		response.Accepted(c, op)
		return
	}
	response.Success(c, op)
}

func checkSecurityAuditHaHaSearch(ctx context.Context, coordinator *securityaudit.Coordinator, key *service.APIKey, query string) error {
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]string{{"role": "user", "content": query}},
	})
	request := securityaudit.Request{
		RequestID: contentModerationRequestID(ctx), UserID: key.UserID,
		APIKeyID: key.ID, APIKeyName: key.Name, GroupID: cloneSecurityAuditGroupID(key.GroupID),
		Provider: contentModerationProvider(key), Endpoint: "/v1/hahacode/search",
		Protocol: service.ContentModerationProtocolOpenAIChat, Model: "workbench-web-search", Body: body, Stage: "http",
	}
	if key.User != nil {
		request.UserEmail, request.Username = key.User.Email, key.User.Username
	}
	if key.Group != nil {
		request.GroupName = key.Group.Name
	}
	decision := coordinator.Check(ctx, request)
	if !decision.AllowNextStage {
		return infraerrors.New(securityAuditStatus(&decision), securityAuditErrorCode(&decision), securityAuditMessage(&decision))
	}
	return nil
}

func (h *HaHaSearchHandler) GatewayGet(c *gin.Context) {
	key, groupID := webToolRequestKey(c)
	if key == nil {
		response.Unauthorized(c, "API key required")
		return
	}
	operationID := c.Param("id")
	if groupID > 0 {
		operationID = c.Param("operation_id")
	}
	op, err := h.search.Get(c.Request.Context(), key.UserID, operationID)
	if err == nil && (key.ID != op.APIKeyID || (groupID > 0 && op.WorkbenchRunID != "")) {
		err = service.ErrHaHaSearchNotFound
	}
	if err == nil && op.PayloadPurged {
		err = service.ErrHaHaSearchPayloadExpired
	}
	if !response.ErrorFrom(c, err) {
		response.Success(c, op)
	}
}

func (h *HaHaSearchHandler) GatewayDelete(c *gin.Context) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil {
		response.Unauthorized(c, "API key required")
		return
	}
	err := h.search.PurgeOperation(c.Request.Context(), key.UserID, key.ID, c.Param("id"))
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"message": "Search operation content deleted"})
	}
}

func (h *HaHaSearchHandler) Status(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	status, err := h.search.Status(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, status)
	}
}

func (h *HaHaSearchHandler) AdminGet(c *gin.Context) {
	h.Status(c)
}

func (h *HaHaSearchHandler) AdminUpdate(c *gin.Context) {
	var input service.HaHaSearchConfigUpdate
	if c.ShouldBindJSON(&input) != nil {
		response.ErrorFrom(c, service.ErrHaHaSearchInvalid)
		return
	}
	status, err := h.search.UpdateConfig(c.Request.Context(), input)
	if !response.ErrorFrom(c, err) {
		response.Success(c, status)
	}
}

func (h *HaHaSearchHandler) AdminTest(c *gin.Context) {
	var input struct {
		Query string `json:"query" binding:"required"`
		Limit int    `json:"limit"`
	}
	if c.ShouldBindJSON(&input) != nil {
		response.ErrorFrom(c, service.ErrHaHaSearchInvalid)
		return
	}
	results, err := h.search.Test(c.Request.Context(), input.Query, input.Limit)
	if !response.ErrorFrom(c, err) {
		response.Success(c, gin.H{"results": results})
	}
}
