package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSettingHandler_UpdateSettings_PersistsUSDTRechargeSettings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &settingHandlerRepoStub{
		values: map[string]string{
			service.SettingKeyPromoCodeEnabled: "true",
			service.SettingPaymentEnabled:      "true",
			service.SettingEnabledPaymentTypes: "alipay,wxpay",
		},
	}
	settingSvc := service.NewSettingService(repo, &config.Config{Default: config.DefaultConfig{UserConcurrency: 5}})
	paymentConfigSvc := service.NewPaymentConfigService(nil, repo, nil)
	h := NewSettingHandler(settingSvc, nil, nil, nil, paymentConfigSvc, nil, nil)

	body := map[string]any{
		"promo_code_enabled":            true,
		"payment_enabled":               true,
		"payment_enabled_types":         []string{"alipay", "usdt", "stripe"},
		"payment_usdt_recharge_enabled": true,
		"payment_usdt_recharge_locales": []string{"zh", "en", "zh"},
	}
	rawBody, err := json.Marshal(body)
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/settings", bytes.NewReader(rawBody))
	c.Request.Header.Set("Content-Type", "application/json")

	h.UpdateSettings(c)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "true", repo.values[service.SettingUSDTRechargeEnabled])
	require.Equal(t, "en,zh", repo.values[service.SettingUSDTRechargeLocales])
	require.Equal(t, "alipay,stripe", repo.values[service.SettingEnabledPaymentTypes])

	var resp response.Response
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	data, ok := resp.Data.(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, data["payment_usdt_recharge_enabled"])
	require.Equal(t, []any{"en", "zh"}, data["payment_usdt_recharge_locales"])
	require.Equal(t, []any{"alipay", "stripe"}, data["payment_enabled_types"])
}

func TestSettingHandler_UpdateSettings_RejectsInvalidUSDTRechargeLocales(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &settingHandlerRepoStub{
		values: map[string]string{
			service.SettingKeyPromoCodeEnabled: "true",
		},
	}
	settingSvc := service.NewSettingService(repo, &config.Config{Default: config.DefaultConfig{UserConcurrency: 5}})
	paymentConfigSvc := service.NewPaymentConfigService(nil, repo, nil)
	h := NewSettingHandler(settingSvc, nil, nil, nil, paymentConfigSvc, nil, nil)

	body := map[string]any{
		"promo_code_enabled":            true,
		"payment_usdt_recharge_enabled": true,
		"payment_usdt_recharge_locales": []string{"en", "fr"},
	}
	rawBody, err := json.Marshal(body)
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/settings", bytes.NewReader(rawBody))
	c.Request.Header.Set("Content-Type", "application/json")

	h.UpdateSettings(c)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.NotContains(t, repo.values, service.SettingUSDTRechargeLocales)
	require.NotContains(t, repo.values, service.SettingUSDTRechargeEnabled)

	var resp response.Response
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, "INVALID_USDT_RECHARGE_LOCALES", resp.Reason)
}

func TestSettingHandler_UpdateSettings_PersistsIndependentUSDTRechargeParameters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &settingHandlerRepoStub{
		values: map[string]string{
			service.SettingKeyPromoCodeEnabled: "true",
			service.SettingPaymentEnabled:      "false",
		},
	}
	settingSvc := service.NewSettingService(repo, &config.Config{Default: config.DefaultConfig{UserConcurrency: 5}})
	paymentConfigSvc := service.NewPaymentConfigService(nil, repo, nil)
	h := NewSettingHandler(settingSvc, nil, nil, nil, paymentConfigSvc, nil, nil)

	body := map[string]any{
		"promo_code_enabled":                          true,
		"payment_enabled":                             false,
		"payment_usdt_recharge_enabled":               true,
		"payment_usdt_recharge_locales":               []string{"en"},
		"payment_usdt_recharge_min_amount":            0,
		"payment_usdt_recharge_max_amount":            800,
		"payment_usdt_recharge_daily_limit":           300,
		"payment_usdt_recharge_order_timeout_minutes": 10,
		"payment_usdt_recharge_max_pending_orders":    2,
		"payment_usdt_recharge_balance_multiplier":    1,
		"payment_usdt_recharge_fee_rate":              1.5,
		"payment_usdt_recharge_bonus_tiers":           []map[string]any{{"min_amount": 50, "bonus_percent": 5}},
		"payment_usdt_recharge_bonus_mode":            "discount",
		"payment_usdt_recharge_bonus_notice":          "USDT notice",
		"payment_usdt_recharge_help_text":             "USDT help",
		"payment_usdt_recharge_help_image_url":        "https://example.com/usdt-help.png",
	}
	rawBody, err := json.Marshal(body)
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/admin/settings", bytes.NewReader(rawBody))
	c.Request.Header.Set("Content-Type", "application/json")

	h.UpdateSettings(c)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "false", repo.values[service.SettingPaymentEnabled])
	require.Equal(t, "true", repo.values[service.SettingUSDTRechargeEnabled])
	require.Equal(t, "en", repo.values[service.SettingUSDTRechargeLocales])
	require.Contains(t, repo.values, service.SettingUSDTRechargeMinAmount)
	require.Equal(t, "", repo.values[service.SettingUSDTRechargeMinAmount])
	require.Equal(t, "800.00", repo.values[service.SettingUSDTRechargeMaxAmount])
	require.Equal(t, "300.00", repo.values[service.SettingUSDTRechargeDailyLimit])
	require.Equal(t, "10", repo.values[service.SettingUSDTRechargeOrderTimeoutMin])
	require.Equal(t, "2", repo.values[service.SettingUSDTRechargeMaxPendingOrders])
	require.Equal(t, "1.50", repo.values[service.SettingUSDTRechargeFeeRate])

	var resp response.Response
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	data, ok := resp.Data.(map[string]any)
	require.True(t, ok)
	require.Equal(t, false, data["payment_enabled"])
	require.Equal(t, true, data["payment_usdt_recharge_enabled"])
	require.Equal(t, float64(800), data["payment_usdt_recharge_max_amount"])
	require.Equal(t, float64(10), data["payment_usdt_recharge_order_timeout_minutes"])
	require.Equal(t, "discount", data["payment_usdt_recharge_bonus_mode"])
	require.Equal(t, "USDT help", data["payment_usdt_recharge_help_text"])
}

func TestSettingHandler_GetSettings_IncludesUSDTRechargeSettings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &settingHandlerRepoStub{
		values: map[string]string{
			service.SettingUSDTRechargeEnabled: "true",
			service.SettingUSDTRechargeLocales: "zh",
			service.SettingPaymentEnabled:      "true",
		},
	}
	settingSvc := service.NewSettingService(repo, &config.Config{Default: config.DefaultConfig{UserConcurrency: 5}})
	paymentConfigSvc := service.NewPaymentConfigService(nil, repo, nil)
	h := NewSettingHandler(settingSvc, nil, nil, nil, paymentConfigSvc, nil, nil)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)

	h.GetSettings(c)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp response.Response
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	data, ok := resp.Data.(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, data["payment_usdt_recharge_enabled"])
	require.Equal(t, []any{"zh"}, data["payment_usdt_recharge_locales"])
}
