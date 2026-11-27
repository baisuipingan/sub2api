package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type HaHaSearchHandler struct {
	search *service.HaHaSearchService
}

func NewHaHaSearchHandler(search *service.HaHaSearchService) *HaHaSearchHandler {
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

func (h *HaHaSearchHandler) Search(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Authentication required")
		return
	}
	h.submit(c, subject.UserID, 0)
}

func (h *HaHaSearchHandler) GatewaySearch(c *gin.Context) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil {
		response.Unauthorized(c, "API key required")
		return
	}
	h.submit(c, key.UserID, key.ID)
}

func (h *HaHaSearchHandler) submit(c *gin.Context, userID, authKeyID int64) {
	var req haHaSearchRequest
	if c.ShouldBindJSON(&req) != nil {
		response.ErrorFrom(c, service.ErrHaHaSearchInvalid)
		return
	}
	if authKeyID != 0 {
		if req.APIKeyID != 0 && req.APIKeyID != authKeyID {
			response.ErrorFrom(c, service.ErrHaHaSearchKey)
			return
		}
		req.APIKeyID = authKeyID
	}
	op, err := h.search.Search(c.Request.Context(), service.HaHaSearchInput{
		UserID: userID, APIKeyID: req.APIKeyID, OperationID: req.OperationID, Query: req.Query,
		Limit: req.Limit, Provider: req.Provider, ExpectedPriceUSD: req.ExpectedPriceUSD,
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

func (h *HaHaSearchHandler) Get(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Authentication required")
		return
	}
	h.get(c, subject.UserID, 0)
}

func (h *HaHaSearchHandler) GatewayGet(c *gin.Context) {
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key == nil {
		response.Unauthorized(c, "API key required")
		return
	}
	h.get(c, key.UserID, key.ID)
}

func (h *HaHaSearchHandler) get(c *gin.Context, userID, authKeyID int64) {
	op, err := h.search.Get(c.Request.Context(), userID, c.Param("id"))
	if err == nil && authKeyID != 0 && authKeyID != op.APIKeyID {
		err = service.ErrHaHaSearchNotFound
	}
	if !response.ErrorFrom(c, err) {
		response.Success(c, op)
	}
}

func (h *HaHaSearchHandler) Status(c *gin.Context) {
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
