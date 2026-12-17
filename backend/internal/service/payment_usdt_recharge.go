package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// USDTRechargeConfig is the standalone USDT recharge page configuration. It is
// independent from the regular payment method list: USDT only appears through
// this feature when USDT_RECHARGE_ENABLED is on and the configured locale is
// visible.
type USDTRechargeConfig struct {
	Enabled        bool     `json:"enabled"`
	Available      bool     `json:"available"`
	VisibleLocales []string `json:"visible_locales"`
	// MinAmount/MaxAmount are the effective display range (USDT settings combined
	// with enabled GM Pay instance limits). Site* are the admin-configured USDT
	// input bounds; Channel* are the provider instance payable bounds.
	MinAmount                 float64             `json:"min_amount"`
	MaxAmount                 float64             `json:"max_amount"`
	SiteMinAmount             float64             `json:"site_min_amount"`
	SiteMaxAmount             float64             `json:"site_max_amount"`
	ChannelMinAmount          float64             `json:"channel_min_amount"`
	ChannelMaxAmount          float64             `json:"channel_max_amount"`
	DailyLimit                float64             `json:"daily_limit"`
	OrderTimeoutMinutes       int                 `json:"order_timeout_minutes"`
	BalanceRechargeMultiplier float64             `json:"balance_recharge_multiplier"`
	RechargeFeeRate           float64             `json:"recharge_fee_rate"`
	RechargeBonusTiers        []RechargeBonusTier `json:"recharge_bonus_tiers"`
	RechargeBonusMode         string              `json:"recharge_bonus_mode"`
	RechargeBonusNotice       string              `json:"recharge_bonus_notice"`
	HelpText                  string              `json:"help_text"`
	HelpImageURL              string              `json:"help_image_url"`
	Currency                  string              `json:"currency"`
}

// GetUSDTRechargeConfig returns the standalone USDT recharge page configuration.
//
// When the USDT recharge feature switch is off, callers receive a Forbidden
// USDT_RECHARGE_DISABLED error. Once the feature is enabled, a missing USDT
// provider is reported via available=false with HTTP 200 so the page can render
// an unavailable state instead of an error. Standalone USDT recharge is fully
// independent from the regular payment switch, regular balance-recharge switch
// and regular recharge parameters.
func (s *PaymentConfigService) GetUSDTRechargeConfig(ctx context.Context) (*USDTRechargeConfig, error) {
	cfg, err := s.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.USDTRechargeEnabled {
		return nil, infraerrors.Forbidden("USDT_RECHARGE_DISABLED", "USDT recharge is disabled")
	}

	locales := cfg.USDTRechargeLocales
	if len(locales) == 0 {
		locales = DefaultUSDTRechargeLocales()
	}
	resp := &USDTRechargeConfig{
		Enabled:                   true,
		Available:                 false,
		VisibleLocales:            locales,
		MinAmount:                 cfg.USDTRechargeMinAmount,
		MaxAmount:                 cfg.USDTRechargeMaxAmount,
		SiteMinAmount:             cfg.USDTRechargeMinAmount,
		SiteMaxAmount:             cfg.USDTRechargeMaxAmount,
		DailyLimit:                cfg.USDTRechargeDailyLimit,
		OrderTimeoutMinutes:       cfg.USDTRechargeOrderTimeoutMin,
		BalanceRechargeMultiplier: cfg.USDTRechargeBalanceMult,
		RechargeFeeRate:           cfg.USDTRechargeFeeRate,
		RechargeBonusTiers:        cfg.USDTRechargeBonusTiers,
		RechargeBonusMode:         cfg.USDTRechargeBonusMode,
		RechargeBonusNotice:       cfg.USDTRechargeBonusNotice,
		HelpText:                  cfg.USDTRechargeHelpText,
		HelpImageURL:              cfg.USDTRechargeHelpImageURL,
		Currency:                  payment.DefaultPaymentCurrency,
	}
	if resp.RechargeBonusTiers == nil {
		resp.RechargeBonusTiers = []RechargeBonusTier{}
	}

	hasProvider, err := s.hasEnabledUSDTProvider(ctx)
	if err != nil {
		return nil, err
	}
	resp.Available = resp.Enabled && hasProvider

	if s.entClient != nil {
		limits, err := s.GetMethodLimits(ctx, []string{payment.TypeUSDT})
		if err != nil {
			return nil, err
		}
		if len(limits) == 0 {
			// Mixed fiat currencies cannot produce one reliable checkout quote.
			resp.Available = false
		} else {
			if currency := strings.TrimSpace(limits[0].Currency); currency != "" {
				resp.Currency = currency
			}
			resp.ChannelMinAmount = limits[0].SingleMin
			resp.ChannelMaxAmount = limits[0].SingleMax
			resp.MinAmount, resp.MaxAmount = effectiveUSDTRechargeBounds(cfg.USDTRechargeMinAmount, cfg.USDTRechargeMaxAmount, limits[0])
			if resp.MaxAmount > 0 && resp.MinAmount > resp.MaxAmount {
				resp.Available = false
			}
		}
	}
	return resp, nil
}

// usdtRechargeOrderConfig builds the effective order-creation configuration for
// a standalone USDT recharge order. The shared payment engine still executes the
// order, but every amount/limit/bonus/timeout/branding parameter comes from the
// independent USDT settings; regular switches and regular-only capabilities are
// not inherited.
func (cfg *PaymentConfig) usdtRechargeOrderConfig() *PaymentConfig {
	if cfg == nil {
		return nil
	}
	clone := *cfg
	clone.Enabled = true
	clone.BalanceDisabled = false
	clone.USDTRechargeEnabled = true
	clone.MinAmount = cfg.USDTRechargeMinAmount
	clone.MaxAmount = cfg.USDTRechargeMaxAmount
	clone.DailyLimit = cfg.USDTRechargeDailyLimit
	clone.OrderTimeoutMin = cfg.USDTRechargeOrderTimeoutMin
	clone.MaxPendingOrders = cfg.USDTRechargeMaxPendingOrders
	clone.BalanceRechargeMultiplier = cfg.USDTRechargeBalanceMult
	clone.RechargeFeeRate = cfg.USDTRechargeFeeRate
	clone.RechargeBonusTiers = cfg.USDTRechargeBonusTiers
	clone.RechargeBonusMode = cfg.USDTRechargeBonusMode
	clone.RechargeBonusNotice = cfg.USDTRechargeBonusNotice
	clone.HelpText = cfg.USDTRechargeHelpText
	clone.HelpImageURL = cfg.USDTRechargeHelpImageURL
	// Regular-only behavior is disabled for USDT recharge.
	clone.CancelRateLimitEnabled = false
	clone.LoadBalanceStrategy = string(payment.StrategyRoundRobin)
	clone.SubscriptionUSDToCNYRate = 0
	clone.ProductNamePrefix = "USDT Recharge"
	clone.ProductNameSuffix = ""
	return &clone
}

func (s *PaymentConfigService) hasEnabledUSDTProvider(ctx context.Context) (bool, error) {
	if s == nil || s.entClient == nil {
		return false, nil
	}
	instances, err := s.entClient.PaymentProviderInstance.Query().
		Where(paymentproviderinstance.EnabledEQ(true), paymentproviderinstance.ProviderKeyEQ(payment.TypeGMPay)).All(ctx)
	if err != nil {
		return false, fmt.Errorf("query provider instances: %w", err)
	}
	for _, inst := range instances {
		if payment.InstanceSupportsType(inst.SupportedTypes, payment.TypeUSDT) {
			return true, nil
		}
	}
	return false, nil
}

// effectiveUSDTRechargeBounds combines the global payment limits with the
// USDT provider instance limits (already aggregated by GetMethodLimits). A
// minimum applies only when both sides allow the amount, so the higher floor
// wins; a maximum of 0 means unlimited and the stricter positive ceiling wins.
func effectiveUSDTRechargeBounds(configMin, configMax float64, limits MethodLimits) (float64, float64) {
	minAmount := configMin
	if limits.SingleMin > minAmount {
		minAmount = limits.SingleMin
	}
	maxAmount := configMax
	switch {
	case maxAmount <= 0:
		maxAmount = limits.SingleMax
	case limits.SingleMax > 0 && limits.SingleMax < maxAmount:
		maxAmount = limits.SingleMax
	}
	return minAmount, maxAmount
}
