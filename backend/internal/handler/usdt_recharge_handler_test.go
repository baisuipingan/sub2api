//go:build unit

package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newUSDTRechargeTestHandler(values map[string]string) *PaymentHandler {
	configSvc := service.NewPaymentConfigService(nil, &settingHandlerPublicRepoStub{values: values}, nil)
	paymentSvc := service.NewPaymentService(nil, payment.NewRegistry(), nil, nil, nil, configSvc, nil, nil, nil)
	return NewPaymentHandler(paymentSvc, configSvc)
}

func TestPaymentHandler_GetUSDTRechargeConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("disabled feature", func(t *testing.T) {
		h := newUSDTRechargeTestHandler(map[string]string{
			service.SettingPaymentEnabled: "true",
		})
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/usdt-recharge/config", nil)

		h.GetUSDTRechargeConfig(c)

		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		var resp response.Response
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, "USDT_RECHARGE_DISABLED", resp.Reason)
	})

	t.Run("enabled feature without provider", func(t *testing.T) {
		h := newUSDTRechargeTestHandler(map[string]string{
			service.SettingPaymentEnabled:      "true",
			service.SettingUSDTRechargeEnabled: "true",
			service.SettingUSDTRechargeLocales: "zh,en",
		})
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/usdt-recharge/config", nil)

		h.GetUSDTRechargeConfig(c)

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp struct {
			Code int `json:"code"`
			Data struct {
				Enabled        bool     `json:"enabled"`
				Available      bool     `json:"available"`
				VisibleLocales []string `json:"visible_locales"`
				Currency       string   `json:"currency"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, 0, resp.Code)
		require.True(t, resp.Data.Enabled)
		require.False(t, resp.Data.Available)
		require.Equal(t, []string{"en", "zh"}, resp.Data.VisibleLocales)
		require.Equal(t, payment.DefaultPaymentCurrency, resp.Data.Currency)
	})
}

func TestPaymentHandler_CreateUSDTRechargeOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("requires authentication", func(t *testing.T) {
		h := newUSDTRechargeTestHandler(map[string]string{
			service.SettingPaymentEnabled:      "true",
			service.SettingUSDTRechargeEnabled: "true",
		})
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/usdt-recharge/orders", bytes.NewBufferString(`{"amount":100}`))
		c.Request.Header.Set("Content-Type", "application/json")

		h.CreateUSDTRechargeOrder(c)

		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("rejects invalid body", func(t *testing.T) {
		h := newUSDTRechargeTestHandler(map[string]string{
			service.SettingPaymentEnabled:      "true",
			service.SettingUSDTRechargeEnabled: "true",
		})
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/usdt-recharge/orders", bytes.NewBufferString(`{`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})

		h.CreateUSDTRechargeOrder(c)

		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("rejects disabled feature", func(t *testing.T) {
		h := newUSDTRechargeTestHandler(map[string]string{
			service.SettingPaymentEnabled: "true",
		})
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/usdt-recharge/orders", bytes.NewBufferString(`{"amount":100,"return_url":"https://app.example.com/payment/result","is_mobile":true}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})

		h.CreateUSDTRechargeOrder(c)

		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		var resp response.Response
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, "USDT_RECHARGE_DISABLED", resp.Reason)
	})
}
