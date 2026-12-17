//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestGetUSDTRechargeConfigDisabled(t *testing.T) {
	ctx := context.Background()
	svc := &PaymentConfigService{
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			SettingPaymentEnabled: "true",
		}},
	}

	cfg, err := svc.GetUSDTRechargeConfig(ctx)
	require.Nil(t, cfg)
	require.Error(t, err)
	require.Equal(t, http.StatusForbidden, infraerrors.Code(err))
	require.Equal(t, "USDT_RECHARGE_DISABLED", infraerrors.Reason(err))
}

func TestGetUSDTRechargeConfigIgnoresRegularPaymentSwitches(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	_, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("GM Pay USDT").
		SetConfig("{}").
		SetSupportedTypes("usdt").
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentConfigService{
		entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			SettingPaymentEnabled:      "false",
			SettingBalancePayDisabled:  "true",
			SettingUSDTRechargeEnabled: "true",
		}},
	}

	cfg, err := svc.GetUSDTRechargeConfig(ctx)
	require.NoError(t, err)
	require.True(t, cfg.Enabled)
	require.True(t, cfg.Available)
	require.Equal(t, []string{"en"}, cfg.VisibleLocales)
	require.Equal(t, 1.0, cfg.MinAmount)
	require.Equal(t, 0.0, cfg.MaxAmount)
	require.Equal(t, defaultUSDTRechargeOrderTimeoutMin, cfg.OrderTimeoutMinutes)
}

func TestGetUSDTRechargeConfigUsesIndependentUSDTParameters(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	_, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("GM Pay USDT").
		SetConfig("{}").
		SetSupportedTypes("usdt").
		SetLimits(`{"usdt":{"singleMin":10,"singleMax":500}}`).
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentConfigService{
		entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			// Regular payment settings intentionally differ from USDT settings.
			SettingPaymentEnabled:      "true",
			SettingMinRechargeAmount:   "1.00",
			SettingMaxRechargeAmount:   "1000.00",
			SettingDailyRechargeLimit:  "2000.00",
			SettingOrderTimeoutMinutes: "30",
			SettingBalanceRechargeMult: "9.00",
			SettingRechargeFeeRate:     "9.00",
			SettingRechargeBonusTiers:  `[{"min_amount":1,"bonus_percent":50}]`,
			SettingRechargeBonusMode:   "bonus",
			SettingRechargeBonusNotice: "regular notice",
			SettingHelpText:            "regular help",
			// Independent USDT settings.
			SettingUSDTRechargeEnabled:          "true",
			SettingUSDTRechargeLocales:          "en",
			SettingUSDTRechargeMinAmount:        "20.00",
			SettingUSDTRechargeMaxAmount:        "800.00",
			SettingUSDTRechargeDailyLimit:       "300.00",
			SettingUSDTRechargeOrderTimeoutMin:  "12",
			SettingUSDTRechargeMaxPendingOrders: "2",
			SettingUSDTRechargeBalanceMult:      "2.00",
			SettingUSDTRechargeFeeRate:          "1.50",
			SettingUSDTRechargeBonusTiers:       `[{"min_amount":50,"bonus_percent":5}]`,
			SettingUSDTRechargeBonusMode:        "discount",
			SettingUSDTRechargeBonusNotice:      "USDT notice",
			SettingUSDTRechargeHelpText:         "USDT help",
			SettingUSDTRechargeHelpImageURL:     "https://example.com/usdt-help.png",
		}},
	}

	cfg, err := svc.GetUSDTRechargeConfig(ctx)
	require.NoError(t, err)
	// Effective min/max combine USDT config with the GM Pay instance limits.
	require.Equal(t, 20.0, cfg.MinAmount)
	require.Equal(t, 500.0, cfg.MaxAmount)
	require.Equal(t, 20.0, cfg.SiteMinAmount)
	require.Equal(t, 800.0, cfg.SiteMaxAmount)
	require.Equal(t, 10.0, cfg.ChannelMinAmount)
	require.Equal(t, 500.0, cfg.ChannelMaxAmount)
	require.Equal(t, 300.0, cfg.DailyLimit)
	require.Equal(t, 12, cfg.OrderTimeoutMinutes)
	require.Equal(t, 2.0, cfg.BalanceRechargeMultiplier)
	require.Equal(t, 1.5, cfg.RechargeFeeRate)
	require.Len(t, cfg.RechargeBonusTiers, 1)
	require.Equal(t, 50.0, cfg.RechargeBonusTiers[0].MinAmount)
	require.Equal(t, 5.0, cfg.RechargeBonusTiers[0].BonusPercent)
	require.Equal(t, "discount", cfg.RechargeBonusMode)
	require.Equal(t, "USDT notice", cfg.RechargeBonusNotice)
	require.Equal(t, "USDT help", cfg.HelpText)
	require.Equal(t, "https://example.com/usdt-help.png", cfg.HelpImageURL)
}

func TestGetUSDTRechargeConfigNoProviderReturnsUnavailable(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	// An unrelated legacy provider with unrestricted methods must not enable USDT.
	_, err := client.PaymentProviderInstance.Create().SetProviderKey(payment.TypeEasyPay).
		SetName("Legacy").SetConfig("{}").SetSupportedTypes("").SetEnabled(true).Save(ctx)
	require.NoError(t, err)

	// Disabled provider instances must not make the feature available.
	_, err = client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("Disabled GM Pay USDT").
		SetConfig("{}").
		SetSupportedTypes("usdt").
		SetEnabled(false).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentConfigService{
		entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			SettingPaymentEnabled:      "true",
			SettingUSDTRechargeEnabled: "true",
		}},
	}

	cfg, err := svc.GetUSDTRechargeConfig(ctx)
	require.NoError(t, err)
	require.True(t, cfg.Enabled)
	require.False(t, cfg.Available)
	require.Equal(t, []string{"en"}, cfg.VisibleLocales)
	require.Equal(t, 1.0, cfg.MinAmount)
	require.Equal(t, 0.0, cfg.MaxAmount)
	require.Equal(t, payment.DefaultPaymentCurrency, cfg.Currency)
}

func TestGetUSDTRechargeConfigEnabledWithProviderAndEffectiveBounds(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	_, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("GM Pay USDT").
		SetConfig("{}").
		SetSupportedTypes("usdt").
		SetLimits(`{"usdt":{"singleMin":10,"singleMax":500}}`).
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentConfigService{
		entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			SettingPaymentEnabled:      "true",
			SettingUSDTRechargeEnabled: "true",
			SettingUSDTRechargeLocales: "zh,en",
			SettingMinRechargeAmount:   "5.00",
			SettingMaxRechargeAmount:   "1000.00",
			SettingDailyRechargeLimit:  "2000.00",
			SettingOrderTimeoutMinutes: "15",
			SettingBalanceRechargeMult: "1.25",
			SettingRechargeFeeRate:     "3.00",
			SettingRechargeBonusTiers:  `[{"min_amount":100,"bonus_percent":5}]`,
			SettingRechargeBonusMode:   "discount",
			SettingRechargeBonusNotice: "campaign notice",
			SettingHelpText:            "help text",
			SettingHelpImageURL:        "https://example.com/help.png",
		}},
	}

	cfg, err := svc.GetUSDTRechargeConfig(ctx)
	require.NoError(t, err)
	require.True(t, cfg.Enabled)
	require.True(t, cfg.Available)
	require.Equal(t, []string{"en", "zh"}, cfg.VisibleLocales)
	require.Equal(t, 10.0, cfg.MinAmount)
	require.Equal(t, 500.0, cfg.MaxAmount)
	require.Equal(t, 5.0, cfg.SiteMinAmount)
	require.Equal(t, 1000.0, cfg.SiteMaxAmount)
	require.Equal(t, 10.0, cfg.ChannelMinAmount)
	require.Equal(t, 500.0, cfg.ChannelMaxAmount)
	require.Equal(t, 2000.0, cfg.DailyLimit)
	require.Equal(t, defaultUSDTRechargeOrderTimeoutMin, cfg.OrderTimeoutMinutes)
	require.Equal(t, 1.25, cfg.BalanceRechargeMultiplier)
	require.Equal(t, 3.0, cfg.RechargeFeeRate)
	require.Len(t, cfg.RechargeBonusTiers, 1)
	require.Equal(t, 100.0, cfg.RechargeBonusTiers[0].MinAmount)
	require.Equal(t, 5.0, cfg.RechargeBonusTiers[0].BonusPercent)
	require.Equal(t, "discount", cfg.RechargeBonusMode)
	require.Equal(t, "campaign notice", cfg.RechargeBonusNotice)
	require.Equal(t, "help text", cfg.HelpText)
	require.Equal(t, "https://example.com/help.png", cfg.HelpImageURL)
	require.Equal(t, "CNY", cfg.Currency)
}

func TestGetUSDTRechargeConfigUnlimitedProviderBounds(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	_, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("GM Pay USDT Unlimited").
		SetConfig("{}").
		SetSupportedTypes("usdt").
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentConfigService{
		entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			SettingPaymentEnabled:      "true",
			SettingUSDTRechargeEnabled: "true",
			SettingMinRechargeAmount:   "5.00",
			SettingMaxRechargeAmount:   "0",
		}},
	}

	cfg, err := svc.GetUSDTRechargeConfig(ctx)
	require.NoError(t, err)
	require.True(t, cfg.Enabled)
	require.True(t, cfg.Available)
	require.Equal(t, 5.0, cfg.MinAmount)
	require.Equal(t, 0.0, cfg.MaxAmount)
}

func TestGetUSDTRechargeConfigUSDProviderCurrency(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	_, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("GM Pay USD").
		SetConfig(`{"currency":"USD"}`).
		SetSupportedTypes("usdt").
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentConfigService{
		entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			SettingPaymentEnabled:      "true",
			SettingUSDTRechargeEnabled: "true",
			SettingMinRechargeAmount:   "5.00",
			SettingMaxRechargeAmount:   "0",
			SettingBalanceRechargeMult: "1.00",
		}},
	}

	cfg, err := svc.GetUSDTRechargeConfig(ctx)
	require.NoError(t, err)
	require.True(t, cfg.Enabled)
	require.True(t, cfg.Available)
	require.Equal(t, "USD", cfg.Currency)
	require.Equal(t, 5.0, cfg.MinAmount)
	require.Equal(t, 0.0, cfg.MaxAmount)
	require.Equal(t, 1.0, cfg.BalanceRechargeMultiplier)
}

func TestUSDTProviderLimitsAndRefunds(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	svc := &PaymentConfigService{entClient: client, settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
		SettingPaymentEnabled: "true", SettingUSDTRechargeEnabled: "true",
	}}}
	_, err := svc.CreateProviderInstance(ctx, CreateProviderInstanceRequest{ProviderKey: payment.TypeGMPay, Name: "GM",
		SupportedTypes: []string{payment.TypeUSDT}, RefundEnabled: true})
	require.ErrorContains(t, err, "automatic refunds")
	first, err := client.PaymentProviderInstance.Create().SetProviderKey(payment.TypeGMPay).
		SetName("USD").SetConfig(`{"currency":"USD"}`).SetSupportedTypes("usdt").
		SetLimits(`{"usdt":{"singleMin":5,"singleMax":20}}`).SetEnabled(true).Save(ctx)
	require.NoError(t, err)
	enabled := true
	_, err = svc.UpdateProviderInstance(ctx, first.ID, UpdateProviderInstanceRequest{AllowUserRefund: &enabled})
	require.ErrorContains(t, err, "automatic refunds")
	lb := payment.NewDefaultLoadBalancer(client, nil)
	for _, amount := range []float64{4.99, 20.01} {
		sel, selectErr := lb.SelectInstance(ctx, payment.TypeGMPay, payment.TypeUSDT, payment.StrategyRoundRobin, amount)
		require.NoError(t, selectErr)
		require.Nil(t, sel)
	}
	_, err = client.PaymentProviderInstance.Create().SetProviderKey(payment.TypeGMPay).
		SetName("CNY").SetConfig(`{"currency":"CNY"}`).SetSupportedTypes("usdt").SetEnabled(true).Save(ctx)
	require.NoError(t, err)
	cfg, err := svc.GetUSDTRechargeConfig(ctx)
	require.NoError(t, err)
	require.False(t, cfg.Available)
	_, err = svc.ValidateMethodCurrencyConsistency(ctx, payment.TypeUSDT)
	require.Error(t, err)
}

func TestEffectiveUSDTRechargeBounds(t *testing.T) {
	tests := []struct {
		name                 string
		configMin, configMax float64
		limitMin, limitMax   float64
		wantMin, wantMax     float64
	}{
		{name: "both unlimited", configMin: 5, configMax: 0, limitMin: 0, limitMax: 0, wantMin: 5, wantMax: 0},
		{name: "provider bounds tighten config", configMin: 1, configMax: 1000, limitMin: 10, limitMax: 500, wantMin: 10, wantMax: 500},
		{name: "config max stricter than provider", configMin: 1, configMax: 100, limitMin: 10, limitMax: 500, wantMin: 10, wantMax: 100},
		{name: "provider min higher than config", configMin: 20, configMax: 0, limitMin: 10, limitMax: 300, wantMin: 20, wantMax: 300},
		{name: "provider only limits max", configMin: 5, configMax: 0, limitMin: 0, limitMax: 250, wantMin: 5, wantMax: 250},
		{name: "provider only limits min", configMin: 0, configMax: 800, limitMin: 15, limitMax: 0, wantMin: 15, wantMax: 800},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotMin, gotMax := effectiveUSDTRechargeBounds(tt.configMin, tt.configMax, MethodLimits{
				SingleMin: tt.limitMin,
				SingleMax: tt.limitMax,
			})
			require.Equal(t, tt.wantMin, gotMin)
			require.Equal(t, tt.wantMax, gotMax)
		})
	}
}

func TestCreateOrderRejectsUSDT(t *testing.T) {
	svc := &PaymentService{}
	for _, paymentType := range []string{payment.TypeUSDT, "USDT", " usdt "} {
		resp, err := svc.CreateOrder(context.Background(), CreateOrderRequest{
			Amount:      100,
			PaymentType: paymentType,
		})
		require.Nil(t, resp)
		require.Error(t, err)
		require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
		require.Equal(t, "USDT_RECHARGE_REQUIRED", infraerrors.Reason(err))
	}
}

func TestCreateUSDTRechargeOrderRejectsDisabledFeature(t *testing.T) {
	tests := []struct {
		name   string
		values map[string]string
	}{
		{
			name: "payment enabled but USDT recharge disabled",
			values: map[string]string{
				SettingPaymentEnabled: "true",
			},
		},
		{
			name: "USDT disabled takes precedence over payment disabled",
			values: map[string]string{
				SettingPaymentEnabled: "false",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &PaymentService{
				configService: &PaymentConfigService{
					settingRepo: &paymentConfigSettingRepoStub{values: tt.values},
				},
			}
			resp, err := svc.CreateUSDTRechargeOrder(context.Background(), CreateOrderRequest{
				UserID: 1,
				Amount: 100,
			})
			require.Nil(t, resp)
			require.Error(t, err)
			require.Equal(t, http.StatusForbidden, infraerrors.Code(err))
			require.Equal(t, "USDT_RECHARGE_DISABLED", infraerrors.Reason(err))
		})
	}
}

func TestCreateUSDTRechargeOrderCreatesBalanceUSDTOrder(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	const tradeID = "TESTUSDTTRADE123"
	expiresAt := time.Now().Add(20 * time.Minute).Truncate(time.Second)

	var capturedOrderID, capturedAmount string
	gmpayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/payments/gmpay/v1/order/create-transaction" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		capturedOrderID = r.PostForm.Get("order_id")
		capturedAmount = r.PostForm.Get("amount")
		payload, err := json.Marshal(map[string]any{
			"status_code": 200,
			"message":     "success",
			"data": map[string]any{
				"trade_id":        tradeID,
				"order_id":        capturedOrderID,
				"amount":          json.Number(capturedAmount),
				"status":          4,
				"expiration_time": expiresAt.Unix(),
				"payment_url":     "https://cashier.example/pay/checkout-counter-resp/" + tradeID,
			},
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	defer gmpayServer.Close()

	configJSON, err := json.Marshal(map[string]string{
		"apiBase":       gmpayServer.URL,
		"pid":           "1000",
		"secretKey":     "fixture-secret",
		"notifyUrl":     "https://app.example.com/api/v1/payment/webhook/gmpay",
		"cashierOrigin": "https://cashier.example",
	})
	require.NoError(t, err)

	_, err = client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("GM Pay USDT").
		SetConfig(string(configJSON)).
		SetSupportedTypes("usdt").
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	user, err := client.User.Create().
		SetEmail("usdt-recharge@example.com").
		SetPasswordHash("hash").
		SetUsername("usdt-recharge-user").
		Save(ctx)
	require.NoError(t, err)

	userRepo := &mockUserRepo{
		getByIDUser: &User{
			ID:       user.ID,
			Email:    user.Email,
			Username: user.Username,
			Status:   payment.EntityStatusActive,
		},
	}
	configSvc := &PaymentConfigService{
		entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			// Regular payment switches and parameters must not affect USDT orders.
			SettingPaymentEnabled:      "false",
			SettingBalancePayDisabled:  "true",
			SettingMinRechargeAmount:   "500.00",
			SettingMaxRechargeAmount:   "600.00",
			SettingBalanceRechargeMult: "9",
			SettingRechargeFeeRate:     "9.00",
			SettingOrderTimeoutMinutes: "30",
			SettingRechargeBonusTiers:  `[{"min_amount":1,"bonus_percent":50}]`,
			// Independent USDT configuration.
			SettingUSDTRechargeEnabled:          "true",
			SettingUSDTRechargeMinAmount:        "1.00",
			SettingUSDTRechargeMaxAmount:        "1000.00",
			SettingUSDTRechargeBalanceMult:      "1.5",
			SettingUSDTRechargeFeeRate:          "2.00",
			SettingUSDTRechargeOrderTimeoutMin:  "10",
			SettingUSDTRechargeMaxPendingOrders: "3",
			SettingUSDTRechargeBonusTiers:       "",
			SettingUSDTRechargeBonusMode:        "bonus",
			SettingUSDTRechargeBonusNotice:      "",
		}},
	}
	svc := NewPaymentService(
		client,
		payment.NewRegistry(),
		payment.NewDefaultLoadBalancer(client, nil),
		nil,
		nil,
		configSvc,
		userRepo,
		nil,
		nil,
	)

	resp, err := svc.CreateUSDTRechargeOrder(ctx, CreateOrderRequest{
		UserID:      user.ID,
		Amount:      100,
		PaymentType: payment.TypeAlipay,            // forced to usdt
		OrderType:   payment.OrderTypeSubscription, // forced to balance
		PlanID:      999,                           // cleared for balance recharge
		ReturnURL:   "https://app.example.com/payment/result",
		SrcHost:     "app.example.com",
		ClientIP:    "127.0.0.1",
		Locale:      "en",
	})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, payment.TypeUSDT, resp.PaymentType)
	require.Equal(t, 150.0, resp.Amount)
	require.Equal(t, 102.0, resp.PayAmount)
	require.Equal(t, 2.0, resp.FeeRate)
	require.Equal(t, "102.00", capturedAmount)
	require.Equal(t, "https://cashier.example/cashier/"+tradeID, resp.PayURL)
	require.Equal(t, expiresAt.Unix(), resp.ExpiresAt.Unix())
	require.Equal(t, resp.OutTradeNo, capturedOrderID)

	order, err := client.PaymentOrder.Get(ctx, resp.OrderID)
	require.NoError(t, err)
	require.Equal(t, payment.TypeUSDT, order.PaymentType)
	require.Equal(t, payment.OrderTypeBalance, order.OrderType)
	require.Nil(t, order.PlanID)
	require.NotNil(t, order.ProviderKey)
	require.Equal(t, payment.TypeGMPay, *order.ProviderKey)
	require.Equal(t, tradeID, order.PaymentTradeNo)
	require.NotNil(t, order.PayURL)
	require.Equal(t, "https://cashier.example/cashier/"+tradeID, *order.PayURL)
	require.Equal(t, 150.0, order.Amount)
	require.Equal(t, 102.0, order.PayAmount)
	require.Equal(t, expiresAt.Unix(), order.ExpiresAt.Unix())
}

func TestCreateUSDTRechargeOrderUSDMode(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	const tradeID = "TESTUSDTUSDTRADE"
	expiresAt := time.Now().Add(20 * time.Minute).Truncate(time.Second)

	var capturedCurrency, capturedAmount, capturedOrderID string
	gmpayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/payments/gmpay/v1/order/create-transaction" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		capturedOrderID = r.PostForm.Get("order_id")
		capturedAmount = r.PostForm.Get("amount")
		capturedCurrency = r.PostForm.Get("currency")
		payload, err := json.Marshal(map[string]any{
			"status_code": 200,
			"message":     "success",
			"data": map[string]any{
				"trade_id":        tradeID,
				"order_id":        capturedOrderID,
				"amount":          json.Number(capturedAmount),
				"currency":        "USD",
				"status":          4,
				"expiration_time": expiresAt.Unix(),
				"payment_url":     "https://cashier.example/cashier/" + tradeID,
			},
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	defer gmpayServer.Close()

	configJSON, err := json.Marshal(map[string]string{
		"apiBase":       gmpayServer.URL,
		"pid":           "1000",
		"secretKey":     "fixture-secret",
		"currency":      "USD",
		"notifyUrl":     "https://app.example.com/api/v1/payment/webhook/gmpay",
		"cashierOrigin": "https://cashier.example",
	})
	require.NoError(t, err)

	_, err = client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("GM Pay USD").
		SetConfig(string(configJSON)).
		SetSupportedTypes("usdt").
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	user, err := client.User.Create().
		SetEmail("usdt-recharge-usd@example.com").
		SetPasswordHash("hash").
		SetUsername("usdt-recharge-usd-user").
		Save(ctx)
	require.NoError(t, err)

	userRepo := &mockUserRepo{
		getByIDUser: &User{
			ID:       user.ID,
			Email:    user.Email,
			Username: user.Username,
			Status:   payment.EntityStatusActive,
		},
	}
	configSvc := &PaymentConfigService{
		entClient: client,
		settingRepo: &paymentConfigSettingRepoStub{values: map[string]string{
			SettingPaymentEnabled:      "true",
			SettingUSDTRechargeEnabled: "true",
			SettingMinRechargeAmount:   "1.00",
			SettingMaxRechargeAmount:   "1000.00",
			SettingBalanceRechargeMult: "1.00",
		}},
	}
	svc := NewPaymentService(
		client,
		payment.NewRegistry(),
		payment.NewDefaultLoadBalancer(client, nil),
		nil,
		nil,
		configSvc,
		userRepo,
		nil,
		nil,
	)

	resp, err := svc.CreateUSDTRechargeOrder(ctx, CreateOrderRequest{
		UserID:    user.ID,
		Amount:    10,
		ReturnURL: "https://app.example.com/payment/result",
		SrcHost:   "app.example.com",
		ClientIP:  "127.0.0.1",
		Locale:    "en",
	})
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Equal(t, "USD", resp.Currency)
	require.Equal(t, 10.0, resp.Amount)
	require.Equal(t, 10.0, resp.PayAmount)
	require.Equal(t, "usd", capturedCurrency)
	require.Equal(t, "10.00", capturedAmount)

	order, err := client.PaymentOrder.Get(ctx, resp.OrderID)
	require.NoError(t, err)
	require.Equal(t, "USD", PaymentOrderCurrency(order))
	require.Equal(t, "USD", order.ProviderSnapshot["currency"])
	require.Equal(t, 10.0, order.Amount)
	require.Equal(t, 10.0, order.PayAmount)
}
