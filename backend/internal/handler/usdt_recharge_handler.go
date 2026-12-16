package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// USDTRechargeOrderRequest is the request body for creating a USDT recharge order.
type USDTRechargeOrderRequest struct {
	Amount    float64 `json:"amount"`
	ReturnURL string  `json:"return_url"`
	IsMobile  *bool   `json:"is_mobile,omitempty"`
}

// GetUSDTRechargeConfig returns the standalone USDT recharge page configuration.
// GET /api/v1/usdt-recharge/config
func (h *PaymentHandler) GetUSDTRechargeConfig(c *gin.Context) {
	cfg, err := h.configService.GetUSDTRechargeConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// CreateUSDTRechargeOrder creates a balance recharge order through the
// standalone USDT recharge flow.
// POST /api/v1/usdt-recharge/orders
func (h *PaymentHandler) CreateUSDTRechargeOrder(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}

	var req USDTRechargeOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	mobile := isMobile(c)
	if req.IsMobile != nil {
		mobile = *req.IsMobile
	}
	result, err := h.paymentService.CreateUSDTRechargeOrder(c.Request.Context(), service.CreateOrderRequest{
		UserID:          subject.UserID,
		Amount:          req.Amount,
		PaymentType:     payment.TypeUSDT,
		ClientIP:        c.ClientIP(),
		IsMobile:        mobile,
		IsWeChatBrowser: isWeChatBrowser(c),
		SrcHost:         c.Request.Host,
		SrcURL:          c.Request.Referer(),
		ReturnURL:       req.ReturnURL,
		OrderType:       payment.OrderTypeBalance,
		Locale:          c.GetHeader("Accept-Language"),
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
