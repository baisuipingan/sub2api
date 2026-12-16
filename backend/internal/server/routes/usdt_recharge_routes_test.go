//go:build unit

package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type usdtRechargeRouteSettingRepo struct {
	values map[string]string
}

func (s *usdtRechargeRouteSettingRepo) Get(context.Context, string) (*service.Setting, error) {
	return nil, service.ErrSettingNotFound
}

func (s *usdtRechargeRouteSettingRepo) GetValue(_ context.Context, key string) (string, error) {
	if value, ok := s.values[key]; ok {
		return value, nil
	}
	return "", service.ErrSettingNotFound
}

func (s *usdtRechargeRouteSettingRepo) Set(context.Context, string, string) error { return nil }

func (s *usdtRechargeRouteSettingRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		if value, ok := s.values[key]; ok {
			out[key] = value
		}
	}
	return out, nil
}

func (s *usdtRechargeRouteSettingRepo) SetMultiple(context.Context, map[string]string) error {
	return nil
}

func (s *usdtRechargeRouteSettingRepo) GetAll(context.Context) (map[string]string, error) {
	return s.values, nil
}

func (s *usdtRechargeRouteSettingRepo) Delete(context.Context, string) error { return nil }

func TestUSDTRechargeRoutesRegisteredUnderAuthenticatedGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)

	configSvc := service.NewPaymentConfigService(nil, &usdtRechargeRouteSettingRepo{values: map[string]string{
		service.SettingPaymentEnabled:      "true",
		service.SettingUSDTRechargeEnabled: "true",
		service.SettingUSDTRechargeLocales: "zh,en",
	}}, nil)
	paymentSvc := service.NewPaymentService(nil, nil, nil, nil, nil, configSvc, nil, nil, nil)
	paymentHandler := handler.NewPaymentHandler(paymentSvc, configSvc)

	router := gin.New()
	v1 := router.Group("/api/v1")
	noop := func(c *gin.Context) { c.Next() }
	RegisterPaymentRoutes(
		v1,
		paymentHandler,
		&handler.PaymentWebhookHandler{},
		&admin.PaymentHandler{},
		middleware.JWTAuthMiddleware(noop),
		middleware.AdminAuthMiddleware(noop),
		middleware.AuditLogMiddleware(noop),
		nil,
		nil,
		nil,
	)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/usdt-recharge/config", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var resp struct {
		Code int `json:"code"`
		Data struct {
			Enabled        bool     `json:"enabled"`
			Available      bool     `json:"available"`
			VisibleLocales []string `json:"visible_locales"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, 0, resp.Code)
	require.True(t, resp.Data.Enabled)
	require.False(t, resp.Data.Available)
	require.Equal(t, []string{"en", "zh"}, resp.Data.VisibleLocales)

	// The order endpoint is registered on the same authenticated group: without
	// an authenticated subject it must be rejected before reaching the service.
	orderRec := httptest.NewRecorder()
	orderReq := httptest.NewRequest(http.MethodPost, "/api/v1/usdt-recharge/orders", nil)
	orderReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(orderRec, orderReq)
	require.Equal(t, http.StatusUnauthorized, orderRec.Code, orderRec.Body.String())
}
