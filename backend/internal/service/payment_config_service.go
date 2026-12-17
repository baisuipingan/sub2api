package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const (
	SettingPaymentEnabled      = "payment_enabled"
	SettingMinRechargeAmount   = "MIN_RECHARGE_AMOUNT"
	SettingMaxRechargeAmount   = "MAX_RECHARGE_AMOUNT"
	SettingDailyRechargeLimit  = "DAILY_RECHARGE_LIMIT"
	SettingOrderTimeoutMinutes = "ORDER_TIMEOUT_MINUTES"
	SettingMaxPendingOrders    = "MAX_PENDING_ORDERS"
	SettingEnabledPaymentTypes = "ENABLED_PAYMENT_TYPES"
	SettingLoadBalanceStrategy = "LOAD_BALANCE_STRATEGY"
	SettingBalancePayDisabled  = "BALANCE_PAYMENT_DISABLED"
	SettingBalanceRechargeMult = "BALANCE_RECHARGE_MULTIPLIER"
	// SettingSubscriptionUSDToCNYRate 是订阅 CNY 换算汇率（1 USD = X CNY）。
	// 0/未配置 = 关闭换算（订阅按 price 数值直付），显式配置后 CNY 通道订阅按 price × rate 收款。
	SettingSubscriptionUSDToCNYRate      = "SUBSCRIPTION_USD_TO_CNY_RATE"
	SettingRechargeFeeRate               = "RECHARGE_FEE_RATE"
	SettingProductNamePrefix             = "PRODUCT_NAME_PREFIX"
	SettingProductNameSuffix             = "PRODUCT_NAME_SUFFIX"
	SettingHelpImageURL                  = "PAYMENT_HELP_IMAGE_URL"
	SettingHelpText                      = "PAYMENT_HELP_TEXT"
	SettingCancelRateLimitOn             = "CANCEL_RATE_LIMIT_ENABLED"
	SettingCancelRateLimitMax            = "CANCEL_RATE_LIMIT_MAX"
	SettingCancelWindowSize              = "CANCEL_RATE_LIMIT_WINDOW"
	SettingCancelWindowUnit              = "CANCEL_RATE_LIMIT_UNIT"
	SettingCancelWindowMode              = "CANCEL_RATE_LIMIT_WINDOW_MODE"
	SettingAlipayForceQRCode             = "ALIPAY_FORCE_QRCODE"
	SettingAlipayMobilePrecreateDeepLink = "ALIPAY_MOBILE_PRECREATE_DEEP_LINK"
	// SettingUSDTRechargeEnabled 是独立 USDT 充值功能的开关（默认关闭）。
	SettingUSDTRechargeEnabled = "USDT_RECHARGE_ENABLED"
	// SettingUSDTRechargeLocales 控制展示 USDT 充值入口的语言（CSV，允许 en/zh，默认 en）。
	SettingUSDTRechargeLocales = "USDT_RECHARGE_LOCALES"
	// 以下为独立 USDT 充值专属参数，与常规支付配置完全分离；未配置时仅做旧数据迁移
	// 回退（读取常规支付对应值），一旦保存 USDT 配置即使用以下独立键。
	SettingUSDTRechargeMinAmount        = "USDT_RECHARGE_MIN_AMOUNT"
	SettingUSDTRechargeMaxAmount        = "USDT_RECHARGE_MAX_AMOUNT"
	SettingUSDTRechargeDailyLimit       = "USDT_RECHARGE_DAILY_LIMIT"
	SettingUSDTRechargeOrderTimeoutMin  = "USDT_RECHARGE_ORDER_TIMEOUT_MINUTES"
	SettingUSDTRechargeMaxPendingOrders = "USDT_RECHARGE_MAX_PENDING_ORDERS"
	SettingUSDTRechargeBalanceMult      = "USDT_RECHARGE_BALANCE_MULTIPLIER"
	SettingUSDTRechargeFeeRate          = "USDT_RECHARGE_FEE_RATE"
	SettingUSDTRechargeBonusTiers       = "USDT_RECHARGE_BONUS_TIERS"
	SettingUSDTRechargeBonusMode        = "USDT_RECHARGE_BONUS_MODE"
	SettingUSDTRechargeBonusNotice      = "USDT_RECHARGE_BONUS_NOTICE"
	SettingUSDTRechargeHelpImageURL     = "USDT_RECHARGE_HELP_IMAGE_URL"
	SettingUSDTRechargeHelpText         = "USDT_RECHARGE_HELP_TEXT"
	// SettingUSDTRechargeConfigVersion marks that old-site regular payment values
	// were snapshotted into the dedicated USDT keys (one-time migration).
	SettingUSDTRechargeConfigVersion = "USDT_RECHARGE_CONFIG_VERSION"
)

const usdtRechargeConfigVersionCurrent = "1"

// Default values for payment configuration settings.
const (
	defaultOrderTimeoutMin    = 30
	defaultMaxPendingOrders   = 3
	defaultUSDTRechargeLocale = "en"
	// USDT 独立充值的默认参数（无历史常规配置可继承时使用）。
	defaultUSDTRechargeOrderTimeoutMin  = 10
	defaultUSDTRechargeMaxPendingOrders = 3
	defaultUSDTRechargeMinAmount        = 0
	defaultUSDTRechargeMaxAmount        = 0
	defaultUSDTRechargeDailyLimit       = 0
	defaultUSDTRechargeFeeRate          = 0
)

// PaymentConfig holds the payment system configuration.
type PaymentConfig struct {
	Enabled             bool     `json:"enabled"`
	MinAmount           float64  `json:"min_amount"`
	MaxAmount           float64  `json:"max_amount"`
	DailyLimit          float64  `json:"daily_limit"`
	OrderTimeoutMin     int      `json:"order_timeout_minutes"`
	MaxPendingOrders    int      `json:"max_pending_orders"`
	EnabledTypes        []string `json:"enabled_payment_types"`
	USDTRechargeEnabled bool     `json:"usdt_recharge_enabled"`
	USDTRechargeLocales []string `json:"usdt_recharge_locales"`
	// 独立 USDT 充值配置（与常规支付参数解耦）。
	USDTRechargeMinAmount        float64             `json:"usdt_recharge_min_amount"`
	USDTRechargeMaxAmount        float64             `json:"usdt_recharge_max_amount"`
	USDTRechargeDailyLimit       float64             `json:"usdt_recharge_daily_limit"`
	USDTRechargeOrderTimeoutMin  int                 `json:"usdt_recharge_order_timeout_minutes"`
	USDTRechargeMaxPendingOrders int                 `json:"usdt_recharge_max_pending_orders"`
	USDTRechargeBalanceMult      float64             `json:"usdt_recharge_balance_multiplier"`
	USDTRechargeFeeRate          float64             `json:"usdt_recharge_fee_rate"`
	USDTRechargeBonusTiers       []RechargeBonusTier `json:"usdt_recharge_bonus_tiers"`
	USDTRechargeBonusMode        string              `json:"usdt_recharge_bonus_mode"`
	USDTRechargeBonusNotice      string              `json:"usdt_recharge_bonus_notice"`
	USDTRechargeHelpImageURL     string              `json:"usdt_recharge_help_image_url"`
	USDTRechargeHelpText         string              `json:"usdt_recharge_help_text"`
	BalanceDisabled              bool                `json:"balance_disabled"`
	BalanceRechargeMultiplier    float64             `json:"balance_recharge_multiplier"`
	// SubscriptionUSDToCNYRate 为 0 时订阅换算关闭（兼容存量行为）。
	SubscriptionUSDToCNYRate float64 `json:"subscription_usd_to_cny_rate"`
	RechargeFeeRate          float64 `json:"recharge_fee_rate"`
	// RechargeBonusTiers 余额充值优惠阶梯（按 MinAmount 升序）；空表示无优惠。
	RechargeBonusTiers []RechargeBonusTier `json:"recharge_bonus_tiers"`
	// RechargeBonusMode 阶梯模式：bonus（赠金）/ discount（折扣），已归一化。
	RechargeBonusMode string `json:"recharge_bonus_mode"`
	// RechargeBonusNotice 充值页展示的 Markdown 活动文案；空表示不展示。
	RechargeBonusNotice  string `json:"recharge_bonus_notice"`
	LoadBalanceStrategy  string `json:"load_balance_strategy"`
	ProductNamePrefix    string `json:"product_name_prefix"`
	ProductNameSuffix    string `json:"product_name_suffix"`
	HelpImageURL         string `json:"help_image_url"`
	HelpText             string `json:"help_text"`
	StripePublishableKey string `json:"stripe_publishable_key,omitempty"`

	// Cancel rate limit settings
	CancelRateLimitEnabled bool   `json:"cancel_rate_limit_enabled"`
	CancelRateLimitMax     int    `json:"cancel_rate_limit_max"`
	CancelRateLimitWindow  int    `json:"cancel_rate_limit_window"`
	CancelRateLimitUnit    string `json:"cancel_rate_limit_unit"`
	CancelRateLimitMode    string `json:"cancel_rate_limit_window_mode"`

	// Force Alipay mobile users to use QR code instead of mobile redirect
	AlipayForceQRCode bool `json:"alipay_force_qrcode"`
	// Use Alipay face-to-face precreate and an app deep link on mobile clients.
	AlipayMobilePrecreateDeepLink bool `json:"alipay_mobile_precreate_deep_link"`
}

// UpdatePaymentConfigRequest contains fields to update payment configuration.
type UpdatePaymentConfigRequest struct {
	Enabled                      *bool                `json:"enabled"`
	MinAmount                    *float64             `json:"min_amount"`
	MaxAmount                    *float64             `json:"max_amount"`
	DailyLimit                   *float64             `json:"daily_limit"`
	OrderTimeoutMin              *int                 `json:"order_timeout_minutes"`
	MaxPendingOrders             *int                 `json:"max_pending_orders"`
	EnabledTypes                 []string             `json:"enabled_payment_types"`
	USDTRechargeEnabled          *bool                `json:"usdt_recharge_enabled"`
	USDTRechargeLocales          *[]string            `json:"usdt_recharge_locales"`
	USDTRechargeMinAmount        *float64             `json:"usdt_recharge_min_amount"`
	USDTRechargeMaxAmount        *float64             `json:"usdt_recharge_max_amount"`
	USDTRechargeDailyLimit       *float64             `json:"usdt_recharge_daily_limit"`
	USDTRechargeOrderTimeoutMin  *int                 `json:"usdt_recharge_order_timeout_minutes"`
	USDTRechargeMaxPendingOrders *int                 `json:"usdt_recharge_max_pending_orders"`
	USDTRechargeBalanceMult      *float64             `json:"usdt_recharge_balance_multiplier"`
	USDTRechargeFeeRate          *float64             `json:"usdt_recharge_fee_rate"`
	USDTRechargeBonusTiers       *[]RechargeBonusTier `json:"usdt_recharge_bonus_tiers"`
	USDTRechargeBonusMode        *string              `json:"usdt_recharge_bonus_mode"`
	USDTRechargeBonusNotice      *string              `json:"usdt_recharge_bonus_notice"`
	USDTRechargeHelpImageURL     *string              `json:"usdt_recharge_help_image_url"`
	USDTRechargeHelpText         *string              `json:"usdt_recharge_help_text"`
	BalanceDisabled              *bool                `json:"balance_disabled"`
	BalanceRechargeMultiplier    *float64             `json:"balance_recharge_multiplier"`
	SubscriptionUSDToCNYRate     *float64             `json:"subscription_usd_to_cny_rate"`
	RechargeFeeRate              *float64             `json:"recharge_fee_rate"`
	// RechargeBonusTiers nil 表示不更新；空切片表示清空阶梯。
	RechargeBonusTiers  *[]RechargeBonusTier `json:"recharge_bonus_tiers"`
	RechargeBonusMode   *string              `json:"recharge_bonus_mode"`
	RechargeBonusNotice *string              `json:"recharge_bonus_notice"`
	LoadBalanceStrategy *string              `json:"load_balance_strategy"`
	ProductNamePrefix   *string              `json:"product_name_prefix"`
	ProductNameSuffix   *string              `json:"product_name_suffix"`
	HelpImageURL        *string              `json:"help_image_url"`
	HelpText            *string              `json:"help_text"`

	// Cancel rate limit settings
	CancelRateLimitEnabled *bool   `json:"cancel_rate_limit_enabled"`
	CancelRateLimitMax     *int    `json:"cancel_rate_limit_max"`
	CancelRateLimitWindow  *int    `json:"cancel_rate_limit_window"`
	CancelRateLimitUnit    *string `json:"cancel_rate_limit_unit"`
	CancelRateLimitMode    *string `json:"cancel_rate_limit_window_mode"`

	// Force Alipay mobile users to use QR code instead of mobile redirect
	AlipayForceQRCode *bool `json:"alipay_force_qrcode"`
	// Use Alipay face-to-face precreate and an app deep link on mobile clients.
	AlipayMobilePrecreateDeepLink *bool `json:"alipay_mobile_precreate_deep_link"`

	VisibleMethodAlipaySource  *string `json:"payment_visible_method_alipay_source"`
	VisibleMethodWxpaySource   *string `json:"payment_visible_method_wxpay_source"`
	VisibleMethodAlipayEnabled *bool   `json:"payment_visible_method_alipay_enabled"`
	VisibleMethodWxpayEnabled  *bool   `json:"payment_visible_method_wxpay_enabled"`
}

// MethodLimits holds per-payment-type limits.
type MethodLimits struct {
	PaymentType string  `json:"payment_type"`
	DisplayName string  `json:"display_name,omitempty"`
	Currency    string  `json:"currency"`
	FeeRate     float64 `json:"fee_rate"`
	DailyLimit  float64 `json:"daily_limit"`
	SingleMin   float64 `json:"single_min"`
	SingleMax   float64 `json:"single_max"`
}

// MethodLimitsResponse is the full response for the user-facing /limits API.
// It includes per-method limits and the global widest range (union of all methods).
type MethodLimitsResponse struct {
	Methods   map[string]MethodLimits `json:"methods"`
	GlobalMin float64                 `json:"global_min"` // 0 = no minimum
	GlobalMax float64                 `json:"global_max"` // 0 = no maximum
}

type CreateProviderInstanceRequest struct {
	ProviderKey     string            `json:"provider_key"`
	Name            string            `json:"name"`
	Config          map[string]string `json:"config"`
	SupportedTypes  []string          `json:"supported_types"`
	Enabled         bool              `json:"enabled"`
	PaymentMode     string            `json:"payment_mode"`
	SortOrder       int               `json:"sort_order"`
	Limits          string            `json:"limits"`
	RefundEnabled   bool              `json:"refund_enabled"`
	AllowUserRefund bool              `json:"allow_user_refund"`
}

type UpdateProviderInstanceRequest struct {
	Name            *string           `json:"name"`
	Config          map[string]string `json:"config"`
	SupportedTypes  []string          `json:"supported_types"`
	Enabled         *bool             `json:"enabled"`
	PaymentMode     *string           `json:"payment_mode"`
	SortOrder       *int              `json:"sort_order"`
	Limits          *string           `json:"limits"`
	RefundEnabled   *bool             `json:"refund_enabled"`
	AllowUserRefund *bool             `json:"allow_user_refund"`
}
type CreatePlanRequest struct {
	GroupID       int64                       `json:"group_id"`
	Name          string                      `json:"name"`
	Description   string                      `json:"description"`
	Price         float64                     `json:"price"`
	OriginalPrice *float64                    `json:"original_price"`
	Currency      string                      `json:"currency"`
	ValidityDays  int                         `json:"validity_days"`
	ValidityUnit  string                      `json:"validity_unit"`
	Features      string                      `json:"features"`
	ProductName   string                      `json:"product_name"`
	I18n          domain.SubscriptionPlanI18n `json:"i18n"`
	ForSale       bool                        `json:"for_sale"`
	SortOrder     int                         `json:"sort_order"`
}

type UpdatePlanRequest struct {
	GroupID       *int64                       `json:"group_id"`
	Name          *string                      `json:"name"`
	Description   *string                      `json:"description"`
	Price         *float64                     `json:"price"`
	OriginalPrice *float64                     `json:"original_price"`
	Currency      *string                      `json:"currency"`
	ValidityDays  *int                         `json:"validity_days"`
	ValidityUnit  *string                      `json:"validity_unit"`
	Features      *string                      `json:"features"`
	ProductName   *string                      `json:"product_name"`
	I18n          *domain.SubscriptionPlanI18n `json:"i18n"`
	ForSale       *bool                        `json:"for_sale"`
	SortOrder     *int                         `json:"sort_order"`
}

// PaymentConfigService manages payment configuration and CRUD for
// provider instances, channels, and subscription plans.
type PaymentConfigService struct {
	entClient     *dbent.Client
	settingRepo   SettingRepository
	encryptionKey []byte
}

// NewPaymentConfigService creates a new PaymentConfigService.
func NewPaymentConfigService(entClient *dbent.Client, settingRepo SettingRepository, encryptionKey []byte) *PaymentConfigService {
	return &PaymentConfigService{entClient: entClient, settingRepo: settingRepo, encryptionKey: encryptionKey}
}

// IsPaymentEnabled returns whether the payment system is enabled.
func (s *PaymentConfigService) IsPaymentEnabled(ctx context.Context) bool {
	val, err := s.settingRepo.GetValue(ctx, SettingPaymentEnabled)
	if err != nil {
		return false
	}
	return val == "true"
}

// GetPaymentConfig returns the full payment configuration.
func (s *PaymentConfigService) GetPaymentConfig(ctx context.Context) (*PaymentConfig, error) {
	keys := []string{
		SettingPaymentEnabled, SettingMinRechargeAmount, SettingMaxRechargeAmount,
		SettingDailyRechargeLimit, SettingOrderTimeoutMinutes, SettingMaxPendingOrders,
		SettingEnabledPaymentTypes, SettingBalancePayDisabled, SettingBalanceRechargeMult, SettingSubscriptionUSDToCNYRate, SettingRechargeFeeRate, SettingLoadBalanceStrategy,
		SettingUSDTRechargeEnabled, SettingUSDTRechargeLocales,
		SettingUSDTRechargeMinAmount, SettingUSDTRechargeMaxAmount, SettingUSDTRechargeDailyLimit,
		SettingUSDTRechargeOrderTimeoutMin, SettingUSDTRechargeMaxPendingOrders,
		SettingUSDTRechargeBalanceMult, SettingUSDTRechargeFeeRate,
		SettingUSDTRechargeBonusTiers, SettingUSDTRechargeBonusMode, SettingUSDTRechargeBonusNotice,
		SettingUSDTRechargeHelpImageURL, SettingUSDTRechargeHelpText,
		SettingUSDTRechargeConfigVersion,
		SettingRechargeBonusTiers, SettingRechargeBonusMode, SettingRechargeBonusNotice,
		SettingProductNamePrefix, SettingProductNameSuffix,
		SettingHelpImageURL, SettingHelpText,
		SettingCancelRateLimitOn, SettingCancelRateLimitMax,
		SettingCancelWindowSize, SettingCancelWindowUnit, SettingCancelWindowMode,
		SettingAlipayForceQRCode, SettingAlipayMobilePrecreateDeepLink,
		SettingPaymentVisibleMethodAlipayEnabled, SettingPaymentVisibleMethodAlipaySource,
		SettingPaymentVisibleMethodWxpayEnabled, SettingPaymentVisibleMethodWxpaySource,
	}
	vals, err := s.settingRepo.GetMultiple(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("get payment config settings: %w", err)
	}
	cfg := s.parsePaymentConfig(vals)
	if vals[SettingUSDTRechargeConfigVersion] != usdtRechargeConfigVersionCurrent {
		// One-time migration: snapshot the currently effective USDT values into
		// dedicated keys so later regular-payment edits cannot change them. Old
		// sites (USDT switch already present) keep their effective values; brand
		// new sites start from independent USDT defaults.
		materialized, err := usdtRechargeConfigMaterialization(cfg)
		if err != nil {
			return nil, err
		}
		if err := s.settingRepo.SetMultiple(ctx, materialized); err != nil {
			return nil, fmt.Errorf("initialize standalone USDT recharge config: %w", err)
		}
		for key, value := range materialized {
			vals[key] = value
		}
		cfg = s.parsePaymentConfig(vals)
	}
	// Load Stripe publishable key from the first enabled Stripe provider instance
	cfg.StripePublishableKey = s.getStripePublishableKey(ctx)
	return cfg, nil
}

func (s *PaymentConfigService) parsePaymentConfig(vals map[string]string) *PaymentConfig {
	cfg := &PaymentConfig{
		Enabled:                   vals[SettingPaymentEnabled] == "true",
		MinAmount:                 pcParseFloat(vals[SettingMinRechargeAmount], 1),
		MaxAmount:                 pcParseFloat(vals[SettingMaxRechargeAmount], 0),
		DailyLimit:                pcParseFloat(vals[SettingDailyRechargeLimit], 0),
		OrderTimeoutMin:           pcParseInt(vals[SettingOrderTimeoutMinutes], defaultOrderTimeoutMin),
		MaxPendingOrders:          pcParseInt(vals[SettingMaxPendingOrders], defaultMaxPendingOrders),
		USDTRechargeEnabled:       vals[SettingUSDTRechargeEnabled] == "true",
		USDTRechargeLocales:       parseUSDTRechargeLocalesSetting(vals[SettingUSDTRechargeLocales]),
		BalanceDisabled:           vals[SettingBalancePayDisabled] == "true",
		BalanceRechargeMultiplier: normalizeBalanceRechargeMultiplier(pcParseFloat(vals[SettingBalanceRechargeMult], defaultBalanceRechargeMultiplier)),
		SubscriptionUSDToCNYRate:  normalizeSubscriptionUSDToCNYRate(pcParseFloat(vals[SettingSubscriptionUSDToCNYRate], 0)),
		RechargeFeeRate:           pcParseFloat(vals[SettingRechargeFeeRate], 0),
		RechargeBonusTiers:        parseRechargeBonusTiers(vals[SettingRechargeBonusTiers]),
		RechargeBonusNotice:       vals[SettingRechargeBonusNotice],
		LoadBalanceStrategy:       vals[SettingLoadBalanceStrategy],
		ProductNamePrefix:         vals[SettingProductNamePrefix],
		ProductNameSuffix:         vals[SettingProductNameSuffix],
		HelpImageURL:              vals[SettingHelpImageURL],
		HelpText:                  vals[SettingHelpText],

		CancelRateLimitEnabled: vals[SettingCancelRateLimitOn] == "true",
		CancelRateLimitMax:     pcParseInt(vals[SettingCancelRateLimitMax], 10),
		CancelRateLimitWindow:  pcParseInt(vals[SettingCancelWindowSize], 1),
		CancelRateLimitUnit:    vals[SettingCancelWindowUnit],
		CancelRateLimitMode:    vals[SettingCancelWindowMode],

		AlipayForceQRCode:             vals[SettingAlipayForceQRCode] == "true",
		AlipayMobilePrecreateDeepLink: vals[SettingAlipayMobilePrecreateDeepLink] == "true",
	}
	cfg.RechargeBonusMode, _ = NormalizeRechargeBonusMode(vals[SettingRechargeBonusMode])
	cfg.AlipayMobilePrecreateDeepLink = pcEnvBoolOverride(
		SettingAlipayMobilePrecreateDeepLink,
		cfg.AlipayMobilePrecreateDeepLink,
	)
	if cfg.LoadBalanceStrategy == "" {
		cfg.LoadBalanceStrategy = payment.DefaultLoadBalanceStrategy
	}
	if raw := vals[SettingEnabledPaymentTypes]; raw != "" {
		types := make([]string, 0, len(strings.Split(raw, ",")))
		for _, t := range strings.Split(raw, ",") {
			t = strings.TrimSpace(t)
			if t != "" {
				types = append(types, t)
			}
		}
		cfg.EnabledTypes = filterRegularEnabledPaymentTypes(NormalizeVisibleMethods(types))
	}
	parseUSDTRechargeConfig(cfg, vals)
	return cfg
}

// parseUSDTRechargeConfig fills standalone USDT recharge parameters.
//
// Once SettingUSDTRechargeConfigVersion is set (migration completed), missing
// USDT keys use independent USDT defaults and never read regular settings.
// Before the marker is set, an existing USDT site (USDT_RECHARGE_ENABLED key
// present) falls back to the corresponding regular value so it keeps the same
// quote; a brand-new site uses independent defaults. GetPaymentConfig then
// snapshots that effective configuration into dedicated keys once.
func parseUSDTRechargeConfig(cfg *PaymentConfig, vals map[string]string) {
	_, hasUSDTFeatureKey := vals[SettingUSDTRechargeEnabled]
	legacySite := vals[SettingUSDTRechargeConfigVersion] != usdtRechargeConfigVersionCurrent && hasUSDTFeatureKey
	if !legacySite {
		cfg.USDTRechargeMinAmount = defaultUSDTRechargeMinAmount
		cfg.USDTRechargeMaxAmount = defaultUSDTRechargeMaxAmount
		cfg.USDTRechargeDailyLimit = defaultUSDTRechargeDailyLimit
		cfg.USDTRechargeBalanceMult = normalizeBalanceRechargeMultiplier(defaultBalanceRechargeMultiplier)
		cfg.USDTRechargeFeeRate = defaultUSDTRechargeFeeRate
		cfg.USDTRechargeOrderTimeoutMin = defaultUSDTRechargeOrderTimeoutMin
		cfg.USDTRechargeMaxPendingOrders = defaultUSDTRechargeMaxPendingOrders
		cfg.USDTRechargeBonusTiers = []RechargeBonusTier{}
		cfg.USDTRechargeBonusMode = RechargeBonusModeBonus
		cfg.USDTRechargeBonusNotice = ""
		cfg.USDTRechargeHelpImageURL = ""
		cfg.USDTRechargeHelpText = ""
	} else {
		cfg.USDTRechargeMinAmount = cfg.MinAmount
		cfg.USDTRechargeMaxAmount = cfg.MaxAmount
		cfg.USDTRechargeDailyLimit = cfg.DailyLimit
		cfg.USDTRechargeBalanceMult = cfg.BalanceRechargeMultiplier
		cfg.USDTRechargeFeeRate = cfg.RechargeFeeRate
		// USDT timeout is intentionally independent (GM Pay's default cashier
		// expiry is 10 minutes); max pending orders falls back to regular.
		cfg.USDTRechargeOrderTimeoutMin = defaultUSDTRechargeOrderTimeoutMin
		cfg.USDTRechargeMaxPendingOrders = cfg.MaxPendingOrders
		if cfg.USDTRechargeMaxPendingOrders <= 0 {
			cfg.USDTRechargeMaxPendingOrders = defaultUSDTRechargeMaxPendingOrders
		}
		cfg.USDTRechargeBonusTiers = cfg.RechargeBonusTiers
		cfg.USDTRechargeBonusMode = cfg.RechargeBonusMode
		cfg.USDTRechargeBonusNotice = cfg.RechargeBonusNotice
		cfg.USDTRechargeHelpImageURL = cfg.HelpImageURL
		cfg.USDTRechargeHelpText = cfg.HelpText
	}

	if raw, ok := vals[SettingUSDTRechargeMinAmount]; ok {
		cfg.USDTRechargeMinAmount = pcParseFloat(raw, defaultUSDTRechargeMinAmount)
	}
	if raw, ok := vals[SettingUSDTRechargeMaxAmount]; ok {
		cfg.USDTRechargeMaxAmount = pcParseFloat(raw, defaultUSDTRechargeMaxAmount)
	}
	if raw, ok := vals[SettingUSDTRechargeDailyLimit]; ok {
		cfg.USDTRechargeDailyLimit = pcParseFloat(raw, defaultUSDTRechargeDailyLimit)
	}
	if raw, ok := vals[SettingUSDTRechargeBalanceMult]; ok {
		cfg.USDTRechargeBalanceMult = normalizeBalanceRechargeMultiplier(pcParseFloat(raw, defaultBalanceRechargeMultiplier))
	}
	if raw, ok := vals[SettingUSDTRechargeFeeRate]; ok {
		cfg.USDTRechargeFeeRate = pcParseFloat(raw, defaultUSDTRechargeFeeRate)
	}
	if raw, ok := vals[SettingUSDTRechargeOrderTimeoutMin]; ok {
		cfg.USDTRechargeOrderTimeoutMin = pcParseInt(raw, defaultUSDTRechargeOrderTimeoutMin)
	}
	if raw, ok := vals[SettingUSDTRechargeMaxPendingOrders]; ok {
		cfg.USDTRechargeMaxPendingOrders = pcParseInt(raw, defaultUSDTRechargeMaxPendingOrders)
	}
	if raw, ok := vals[SettingUSDTRechargeBonusTiers]; ok {
		cfg.USDTRechargeBonusTiers = parseRechargeBonusTiers(raw)
	}
	if raw, ok := vals[SettingUSDTRechargeBonusMode]; ok {
		cfg.USDTRechargeBonusMode, _ = NormalizeRechargeBonusMode(raw)
	}
	if raw, ok := vals[SettingUSDTRechargeBonusNotice]; ok {
		cfg.USDTRechargeBonusNotice = raw
	}
	if raw, ok := vals[SettingUSDTRechargeHelpImageURL]; ok {
		cfg.USDTRechargeHelpImageURL = raw
	}
	if raw, ok := vals[SettingUSDTRechargeHelpText]; ok {
		cfg.USDTRechargeHelpText = raw
	}
}

// usdtRechargeConfigMaterialization returns the complete set of dedicated USDT
// settings for the currently effective configuration, plus the migration marker.
// Empty strings are intentional: the key being present (even with an empty
// value) means "explicitly 0/unlimited/empty" after migration.
func usdtRechargeConfigMaterialization(cfg *PaymentConfig) (map[string]string, error) {
	tiers, err := encodeRechargeBonusTiers(cfg.USDTRechargeBonusTiers)
	if err != nil {
		return nil, err
	}
	mode := cfg.USDTRechargeBonusMode
	if normalized, ok := NormalizeRechargeBonusMode(mode); ok {
		mode = normalized
	} else {
		mode = RechargeBonusModeBonus
	}
	timeout := cfg.USDTRechargeOrderTimeoutMin
	if timeout <= 0 {
		timeout = defaultUSDTRechargeOrderTimeoutMin
	}
	maxPending := cfg.USDTRechargeMaxPendingOrders
	if maxPending <= 0 {
		maxPending = defaultUSDTRechargeMaxPendingOrders
	}
	multiplier := cfg.USDTRechargeBalanceMult
	if multiplier <= 0 {
		multiplier = defaultBalanceRechargeMultiplier
	}
	return map[string]string{
		SettingUSDTRechargeConfigVersion:    usdtRechargeConfigVersionCurrent,
		SettingUSDTRechargeMinAmount:        strconv.FormatFloat(cfg.USDTRechargeMinAmount, 'f', 2, 64),
		SettingUSDTRechargeMaxAmount:        strconv.FormatFloat(cfg.USDTRechargeMaxAmount, 'f', 2, 64),
		SettingUSDTRechargeDailyLimit:       strconv.FormatFloat(cfg.USDTRechargeDailyLimit, 'f', 2, 64),
		SettingUSDTRechargeOrderTimeoutMin:  strconv.Itoa(timeout),
		SettingUSDTRechargeMaxPendingOrders: strconv.Itoa(maxPending),
		SettingUSDTRechargeBalanceMult:      strconv.FormatFloat(multiplier, 'f', -1, 64),
		SettingUSDTRechargeFeeRate:          strconv.FormatFloat(cfg.USDTRechargeFeeRate, 'f', 2, 64),
		SettingUSDTRechargeBonusTiers:       tiers,
		SettingUSDTRechargeBonusMode:        mode,
		SettingUSDTRechargeBonusNotice:      cfg.USDTRechargeBonusNotice,
		SettingUSDTRechargeHelpImageURL:     cfg.USDTRechargeHelpImageURL,
		SettingUSDTRechargeHelpText:         cfg.USDTRechargeHelpText,
	}, nil
}

func pcEnvBoolOverride(key string, fallback bool) bool {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	value, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return value
}

// getStripePublishableKey finds the publishable key from the first enabled Stripe provider instance.
func (s *PaymentConfigService) getStripePublishableKey(ctx context.Context) string {
	if s.entClient == nil {
		return ""
	}
	instances, err := s.entClient.PaymentProviderInstance.Query().
		Where(
			paymentproviderinstance.EnabledEQ(true),
			paymentproviderinstance.ProviderKeyEQ(payment.TypeStripe),
		).Limit(1).All(ctx)
	if err != nil || len(instances) == 0 {
		return ""
	}
	cfg, err := s.decryptConfig(instances[0].Config)
	if err != nil || cfg == nil {
		return ""
	}
	return cfg[payment.ConfigKeyPublishableKey]
}

// UpdatePaymentConfig updates the payment configuration settings.
// NOTE: This function exceeds 30 lines because each field requires an independent
// nil-check before serialisation — this is inherent to patch-style update patterns
// and cannot be meaningfully decomposed without introducing unnecessary abstraction.
func (s *PaymentConfigService) UpdatePaymentConfig(ctx context.Context, req UpdatePaymentConfigRequest) error {
	// Materialize the one-time USDT migration before validating a partial update,
	// so bonus cross-field checks always use the effective final configuration.
	current, err := s.GetPaymentConfig(ctx)
	if err != nil {
		return err
	}
	if err := validateRechargeLimitUpdate(req, current); err != nil {
		return err
	}
	if req.BalanceRechargeMultiplier != nil {
		v := *req.BalanceRechargeMultiplier
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return infraerrors.BadRequest("INVALID_BALANCE_RECHARGE_MULTIPLIER", "balance recharge multiplier must be greater than 0")
		}
		// 6 位小数可容纳实时汇率（如 1 USD = 7.100000 CNY → 0.140845），
		// 到账金额仍按结算币种精度取整，余额不会被放大精度。
		if balanceRechargeMultiplierHasExcessPrecision(v) {
			return infraerrors.BadRequest("INVALID_BALANCE_RECHARGE_MULTIPLIER", "balance recharge multiplier allows at most 6 decimal places")
		}
	}
	if req.SubscriptionUSDToCNYRate != nil {
		v := *req.SubscriptionUSDToCNYRate
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return infraerrors.BadRequest("INVALID_SUBSCRIPTION_USD_TO_CNY_RATE", "subscription USD to CNY rate must be 0 (disabled) or a positive number")
		}
	}
	if req.RechargeFeeRate != nil {
		v := *req.RechargeFeeRate
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 {
			return infraerrors.BadRequest("INVALID_RECHARGE_FEE_RATE", "recharge fee rate must be between 0 and 100")
		}
		if rechargeFeeRateHasExcessPrecision(v) {
			return infraerrors.BadRequest("INVALID_RECHARGE_FEE_RATE", "recharge fee rate allows at most 2 decimal places")
		}
	}
	if req.USDTRechargeBalanceMult != nil {
		v := *req.USDTRechargeBalanceMult
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return infraerrors.BadRequest("INVALID_USDT_RECHARGE_BALANCE_MULTIPLIER", "USDT recharge multiplier must be greater than 0")
		}
		if balanceRechargeMultiplierHasExcessPrecision(v) {
			return infraerrors.BadRequest("INVALID_USDT_RECHARGE_BALANCE_MULTIPLIER", "USDT recharge multiplier allows at most 6 decimal places")
		}
	}
	if req.USDTRechargeFeeRate != nil {
		v := *req.USDTRechargeFeeRate
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 {
			return infraerrors.BadRequest("INVALID_USDT_RECHARGE_FEE_RATE", "USDT recharge fee rate must be between 0 and 100")
		}
		if rechargeFeeRateHasExcessPrecision(v) {
			return infraerrors.BadRequest("INVALID_USDT_RECHARGE_FEE_RATE", "USDT recharge fee rate allows at most 2 decimal places")
		}
	}
	usdtRechargeLocalesValue := ""
	if req.USDTRechargeLocales != nil {
		normalized, err := NormalizeUSDTRechargeLocales(*req.USDTRechargeLocales)
		if err != nil {
			return err
		}
		usdtRechargeLocalesValue = strings.Join(normalized, ",")
	}
	rechargeBonusTiersValue, rechargeBonusModeValue, err := s.resolveRechargeBonusUpdate(ctx, req)
	if err != nil {
		return err
	}
	usdtBonusTiersValue, usdtBonusModeValue, err := s.resolveUSDTRechargeBonusUpdate(ctx, req)
	if err != nil {
		return err
	}
	if req.RechargeBonusNotice != nil {
		if err := validateRechargeBonusNotice(*req.RechargeBonusNotice); err != nil {
			return infraerrors.BadRequest("INVALID_RECHARGE_BONUS_NOTICE", err.Error())
		}
	}
	if req.USDTRechargeBonusNotice != nil {
		if err := validateRechargeBonusNotice(*req.USDTRechargeBonusNotice); err != nil {
			return infraerrors.BadRequest("INVALID_USDT_RECHARGE_BONUS_NOTICE", err.Error())
		}
	}
	m := make(map[string]string)
	if req.Enabled != nil {
		m[SettingPaymentEnabled] = formatBoolOrEmpty(req.Enabled)
	}
	if req.MinAmount != nil {
		m[SettingMinRechargeAmount] = formatPositiveFloat(req.MinAmount)
	}
	if req.MaxAmount != nil {
		m[SettingMaxRechargeAmount] = formatPositiveFloat(req.MaxAmount)
	}
	if req.DailyLimit != nil {
		m[SettingDailyRechargeLimit] = formatPositiveFloat(req.DailyLimit)
	}
	if req.OrderTimeoutMin != nil {
		m[SettingOrderTimeoutMinutes] = formatPositiveInt(req.OrderTimeoutMin)
	}
	if req.MaxPendingOrders != nil {
		m[SettingMaxPendingOrders] = formatPositiveInt(req.MaxPendingOrders)
	}
	if req.EnabledTypes != nil {
		m[SettingEnabledPaymentTypes] = strings.Join(filterRegularEnabledPaymentTypes(req.EnabledTypes), ",")
	}
	if req.USDTRechargeEnabled != nil {
		m[SettingUSDTRechargeEnabled] = formatBoolOrEmpty(req.USDTRechargeEnabled)
	}
	if req.USDTRechargeLocales != nil {
		m[SettingUSDTRechargeLocales] = usdtRechargeLocalesValue
	}
	if req.USDTRechargeMinAmount != nil {
		m[SettingUSDTRechargeMinAmount] = formatPositiveFloat(req.USDTRechargeMinAmount)
	}
	if req.USDTRechargeMaxAmount != nil {
		m[SettingUSDTRechargeMaxAmount] = formatPositiveFloat(req.USDTRechargeMaxAmount)
	}
	if req.USDTRechargeDailyLimit != nil {
		m[SettingUSDTRechargeDailyLimit] = formatPositiveFloat(req.USDTRechargeDailyLimit)
	}
	if req.USDTRechargeOrderTimeoutMin != nil {
		m[SettingUSDTRechargeOrderTimeoutMin] = formatPositiveInt(req.USDTRechargeOrderTimeoutMin)
	}
	if req.USDTRechargeMaxPendingOrders != nil {
		m[SettingUSDTRechargeMaxPendingOrders] = formatPositiveInt(req.USDTRechargeMaxPendingOrders)
	}
	if req.USDTRechargeBalanceMult != nil {
		m[SettingUSDTRechargeBalanceMult] = formatBalanceRechargeMultiplier(req.USDTRechargeBalanceMult)
	}
	if req.USDTRechargeFeeRate != nil {
		m[SettingUSDTRechargeFeeRate] = formatNonNegativeFloat(req.USDTRechargeFeeRate)
	}
	if req.USDTRechargeBonusTiers != nil {
		m[SettingUSDTRechargeBonusTiers] = usdtBonusTiersValue
	}
	if req.USDTRechargeBonusMode != nil {
		m[SettingUSDTRechargeBonusMode] = usdtBonusModeValue
	}
	if req.USDTRechargeBonusNotice != nil {
		m[SettingUSDTRechargeBonusNotice] = strings.TrimSpace(*req.USDTRechargeBonusNotice)
	}
	if req.USDTRechargeHelpImageURL != nil {
		m[SettingUSDTRechargeHelpImageURL] = derefStr(req.USDTRechargeHelpImageURL)
	}
	if req.USDTRechargeHelpText != nil {
		m[SettingUSDTRechargeHelpText] = derefStr(req.USDTRechargeHelpText)
	}
	if req.BalanceDisabled != nil {
		m[SettingBalancePayDisabled] = formatBoolOrEmpty(req.BalanceDisabled)
	}
	if req.BalanceRechargeMultiplier != nil {
		m[SettingBalanceRechargeMult] = formatBalanceRechargeMultiplier(req.BalanceRechargeMultiplier)
	}
	if req.SubscriptionUSDToCNYRate != nil {
		m[SettingSubscriptionUSDToCNYRate] = formatPositiveFloatExact(req.SubscriptionUSDToCNYRate)
	}
	if req.RechargeFeeRate != nil {
		m[SettingRechargeFeeRate] = formatNonNegativeFloat(req.RechargeFeeRate)
	}
	if req.RechargeBonusTiers != nil {
		m[SettingRechargeBonusTiers] = rechargeBonusTiersValue
	}
	if req.RechargeBonusMode != nil {
		m[SettingRechargeBonusMode] = rechargeBonusModeValue
	}
	if req.RechargeBonusNotice != nil {
		m[SettingRechargeBonusNotice] = strings.TrimSpace(*req.RechargeBonusNotice)
	}
	if req.LoadBalanceStrategy != nil {
		m[SettingLoadBalanceStrategy] = derefStr(req.LoadBalanceStrategy)
	}
	if req.ProductNamePrefix != nil {
		m[SettingProductNamePrefix] = derefStr(req.ProductNamePrefix)
	}
	if req.ProductNameSuffix != nil {
		m[SettingProductNameSuffix] = derefStr(req.ProductNameSuffix)
	}
	if req.HelpImageURL != nil {
		m[SettingHelpImageURL] = derefStr(req.HelpImageURL)
	}
	if req.HelpText != nil {
		m[SettingHelpText] = derefStr(req.HelpText)
	}
	if req.CancelRateLimitEnabled != nil {
		m[SettingCancelRateLimitOn] = formatBoolOrEmpty(req.CancelRateLimitEnabled)
	}
	if req.CancelRateLimitMax != nil {
		m[SettingCancelRateLimitMax] = formatPositiveInt(req.CancelRateLimitMax)
	}
	if req.CancelRateLimitWindow != nil {
		m[SettingCancelWindowSize] = formatPositiveInt(req.CancelRateLimitWindow)
	}
	if req.CancelRateLimitUnit != nil {
		m[SettingCancelWindowUnit] = derefStr(req.CancelRateLimitUnit)
	}
	if req.CancelRateLimitMode != nil {
		m[SettingCancelWindowMode] = derefStr(req.CancelRateLimitMode)
	}
	if req.AlipayForceQRCode != nil {
		m[SettingAlipayForceQRCode] = formatBoolOrEmpty(req.AlipayForceQRCode)
	}
	if req.AlipayMobilePrecreateDeepLink != nil {
		m[SettingAlipayMobilePrecreateDeepLink] = formatBoolOrEmpty(req.AlipayMobilePrecreateDeepLink)
	}
	if req.VisibleMethodAlipaySource != nil {
		m[SettingPaymentVisibleMethodAlipaySource] = derefStr(req.VisibleMethodAlipaySource)
	}
	if req.VisibleMethodWxpaySource != nil {
		m[SettingPaymentVisibleMethodWxpaySource] = derefStr(req.VisibleMethodWxpaySource)
	}
	if req.VisibleMethodAlipayEnabled != nil {
		m[SettingPaymentVisibleMethodAlipayEnabled] = formatBoolOrEmpty(req.VisibleMethodAlipayEnabled)
	}
	if req.VisibleMethodWxpayEnabled != nil {
		m[SettingPaymentVisibleMethodWxpayEnabled] = formatBoolOrEmpty(req.VisibleMethodWxpayEnabled)
	}
	return s.settingRepo.SetMultiple(ctx, m)
}

// rechargeFeeRateHasExcessPrecision reports whether a percent value has more
// than two decimal places. Use decimal parsing (not v*100 float comparison) so
// valid values such as 0.29%, 1.10%, 1.15% and 2.30% are accepted.
func rechargeFeeRateHasExcessPrecision(v float64) bool {
	d := decimal.NewFromFloat(v)
	return !d.Equal(d.Round(2))
}

// validateRechargeLimitUpdate rejects negative limits and impossible ranges
// before any settings are written. Both regular and standalone USDT limits are
// checked independently; a zero max means unlimited.
func validateRechargeLimitUpdate(req UpdatePaymentConfigRequest, current *PaymentConfig) error {
	checkLimit := func(v *float64, reason, message string) error {
		if v == nil {
			return nil
		}
		if math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
			return infraerrors.BadRequest(reason, message)
		}
		return nil
	}
	if err := checkLimit(req.MinAmount, "INVALID_RECHARGE_MIN_AMOUNT", "recharge min amount must be a non-negative number"); err != nil {
		return err
	}
	if err := checkLimit(req.MaxAmount, "INVALID_RECHARGE_MAX_AMOUNT", "recharge max amount must be a non-negative number"); err != nil {
		return err
	}
	if err := checkLimit(req.DailyLimit, "INVALID_RECHARGE_DAILY_LIMIT", "recharge daily limit must be a non-negative number"); err != nil {
		return err
	}
	if err := checkLimit(req.USDTRechargeMinAmount, "INVALID_USDT_RECHARGE_MIN_AMOUNT", "USDT recharge min amount must be a non-negative number"); err != nil {
		return err
	}
	if err := checkLimit(req.USDTRechargeMaxAmount, "INVALID_USDT_RECHARGE_MAX_AMOUNT", "USDT recharge max amount must be a non-negative number"); err != nil {
		return err
	}
	if err := checkLimit(req.USDTRechargeDailyLimit, "INVALID_USDT_RECHARGE_DAILY_LIMIT", "USDT recharge daily limit must be a non-negative number"); err != nil {
		return err
	}
	if req.USDTRechargeOrderTimeoutMin != nil && *req.USDTRechargeOrderTimeoutMin <= 0 {
		return infraerrors.BadRequest("INVALID_USDT_RECHARGE_ORDER_TIMEOUT", "USDT recharge order timeout must be greater than 0 minutes")
	}
	if req.USDTRechargeMaxPendingOrders != nil && *req.USDTRechargeMaxPendingOrders <= 0 {
		return infraerrors.BadRequest("INVALID_USDT_RECHARGE_MAX_PENDING_ORDERS", "USDT recharge max pending orders must be greater than 0")
	}

	regularMin, regularMax := current.MinAmount, current.MaxAmount
	if req.MinAmount != nil {
		regularMin = *req.MinAmount
	}
	if req.MaxAmount != nil {
		regularMax = *req.MaxAmount
	}
	if regularMax > 0 && regularMax < regularMin {
		return infraerrors.BadRequest("INVALID_RECHARGE_AMOUNT_RANGE", "recharge max amount must be 0 (unlimited) or greater than or equal to min amount")
	}
	usdtMin, usdtMax := current.USDTRechargeMinAmount, current.USDTRechargeMaxAmount
	if req.USDTRechargeMinAmount != nil {
		usdtMin = *req.USDTRechargeMinAmount
	}
	if req.USDTRechargeMaxAmount != nil {
		usdtMax = *req.USDTRechargeMaxAmount
	}
	if usdtMax > 0 && usdtMax < usdtMin {
		return infraerrors.BadRequest("INVALID_USDT_RECHARGE_AMOUNT_RANGE", "USDT recharge max amount must be 0 (unlimited) or greater than or equal to min amount")
	}
	return nil
}

func formatBoolOrEmpty(v *bool) string {
	if v == nil {
		return ""
	}
	return strconv.FormatBool(*v)
}

func formatPositiveFloat(v *float64) string {
	if v == nil || *v <= 0 {
		return "" // empty → parsePaymentConfig uses default
	}
	return strconv.FormatFloat(*v, 'f', 2, 64)
}

const balanceRechargeMultiplierMaxDecimals = 6

func balanceRechargeMultiplierHasExcessPrecision(v float64) bool {
	scaled := v * math.Pow(10, balanceRechargeMultiplierMaxDecimals)
	return math.Abs(scaled-math.Round(scaled)) > 1e-6
}

func formatBalanceRechargeMultiplier(v *float64) string {
	if v == nil || *v <= 0 {
		return "" // empty → parsePaymentConfig uses default
	}
	rounded := math.Round(*v*math.Pow(10, balanceRechargeMultiplierMaxDecimals)) / math.Pow(10, balanceRechargeMultiplierMaxDecimals)
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

// formatPositiveFloatExact 保留完整精度，用于汇率等对小数位敏感的配置。
func formatPositiveFloatExact(v *float64) string {
	if v == nil || *v <= 0 {
		return "" // empty → parsePaymentConfig 视为未配置（换算关闭）
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func formatNonNegativeFloat(v *float64) string {
	if v == nil || *v < 0 {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', 2, 64)
}

func formatPositiveInt(v *int) string {
	if v == nil || *v <= 0 {
		return ""
	}
	return strconv.Itoa(*v)
}

func derefStr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func splitTypes(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

func joinTypes(types []string) string {
	return strings.Join(types, ",")
}

// DefaultUSDTRechargeLocales returns the default locale visibility for the
// standalone USDT recharge entry.
func DefaultUSDTRechargeLocales() []string {
	return []string{defaultUSDTRechargeLocale}
}

// NormalizeUSDTRechargeLocales validates and normalizes the locale visibility
// list for the standalone USDT recharge entry. Only "en" and "zh" are allowed;
// duplicates are removed and the result is ordered as [en, zh]. An empty list
// falls back to ["en"], while an unsupported locale returns a BadRequest.
func NormalizeUSDTRechargeLocales(locales []string) ([]string, error) {
	requested := make(map[string]struct{}, 2)
	for _, raw := range locales {
		locale := strings.ToLower(strings.TrimSpace(raw))
		if locale == "" {
			continue
		}
		switch locale {
		case "en", "zh":
			requested[locale] = struct{}{}
		default:
			return nil, infraerrors.BadRequest(
				"INVALID_USDT_RECHARGE_LOCALES",
				fmt.Sprintf("unsupported USDT recharge locale: %s", strings.TrimSpace(raw)),
			)
		}
	}
	if len(requested) == 0 {
		return DefaultUSDTRechargeLocales(), nil
	}
	normalized := make([]string, 0, len(requested))
	for _, locale := range []string{"en", "zh"} {
		if _, ok := requested[locale]; ok {
			normalized = append(normalized, locale)
		}
	}
	return normalized, nil
}

// parseUSDTRechargeLocalesSetting parses the stored CSV setting leniently:
// invalid stored values fall back to the default so reads never break.
func parseUSDTRechargeLocalesSetting(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultUSDTRechargeLocales()
	}
	if strings.HasPrefix(raw, "[") {
		var list []string
		if err := json.Unmarshal([]byte(raw), &list); err == nil {
			locales, err := NormalizeUSDTRechargeLocales(list)
			if err != nil {
				return DefaultUSDTRechargeLocales()
			}
			return locales
		}
	}
	locales, err := NormalizeUSDTRechargeLocales(splitTypes(raw))
	if err != nil {
		return DefaultUSDTRechargeLocales()
	}
	return locales
}

func isUSDTRechargePaymentType(paymentType string) bool {
	return strings.EqualFold(strings.TrimSpace(paymentType), payment.TypeUSDT)
}

// filterRegularEnabledPaymentTypes removes the standalone USDT payment type
// from the regular payment method list. Other types (including custom types
// such as "usdt_trc20") are preserved as-is.
func filterRegularEnabledPaymentTypes(types []string) []string {
	if len(types) == 0 {
		return nil
	}
	out := make([]string, 0, len(types))
	for _, paymentType := range types {
		if isUSDTRechargePaymentType(paymentType) {
			continue
		}
		out = append(out, paymentType)
	}
	return out
}

func pcParseFloat(s string, defaultVal float64) float64 {
	if s == "" {
		return defaultVal
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return defaultVal
	}
	return v
}

func pcParseInt(s string, defaultVal int) int {
	if s == "" {
		return defaultVal
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return defaultVal
	}
	return v
}

func buildVisibleMethodSourceAvailability(instances []*dbent.PaymentProviderInstance) map[string]bool {
	available := make(map[string]bool, 4)
	for _, inst := range instances {
		switch inst.ProviderKey {
		case payment.TypeAlipay:
			if inst.SupportedTypes == "" || payment.InstanceSupportsType(inst.SupportedTypes, payment.TypeAlipay) || payment.InstanceSupportsType(inst.SupportedTypes, payment.TypeAlipayDirect) {
				available[VisibleMethodSourceOfficialAlipay] = true
			}
		case payment.TypeWxpay:
			if inst.SupportedTypes == "" || payment.InstanceSupportsType(inst.SupportedTypes, payment.TypeWxpay) || payment.InstanceSupportsType(inst.SupportedTypes, payment.TypeWxpayDirect) {
				available[VisibleMethodSourceOfficialWechat] = true
			}
		case payment.TypeEasyPay:
			for _, supportedType := range splitTypes(inst.SupportedTypes) {
				switch NormalizeVisibleMethod(supportedType) {
				case payment.TypeAlipay:
					available[VisibleMethodSourceEasyPayAlipay] = true
				case payment.TypeWxpay:
					available[VisibleMethodSourceEasyPayWechat] = true
				}
			}
		}
	}
	return available
}

func applyVisibleMethodRoutingToEnabledTypes(base []string, vals map[string]string, available map[string]bool) []string {
	shouldExpose := map[string]bool{
		payment.TypeAlipay: visibleMethodShouldBeExposed(payment.TypeAlipay, vals, available),
		payment.TypeWxpay:  visibleMethodShouldBeExposed(payment.TypeWxpay, vals, available),
	}

	seen := make(map[string]struct{}, len(base)+2)
	out := make([]string, 0, len(base)+2)
	appendType := func(paymentType string) {
		paymentType = NormalizeVisibleMethod(paymentType)
		if paymentType == "" {
			return
		}
		if _, ok := seen[paymentType]; ok {
			return
		}
		seen[paymentType] = struct{}{}
		out = append(out, paymentType)
	}

	for _, paymentType := range base {
		visibleMethod := NormalizeVisibleMethod(paymentType)
		switch visibleMethod {
		case payment.TypeAlipay, payment.TypeWxpay:
			if shouldExpose[visibleMethod] {
				appendType(visibleMethod)
			}
		default:
			appendType(visibleMethod)
		}
	}

	for _, visibleMethod := range []string{payment.TypeAlipay, payment.TypeWxpay} {
		if shouldExpose[visibleMethod] {
			appendType(visibleMethod)
		}
	}
	return out
}

func visibleMethodShouldBeExposed(method string, vals map[string]string, available map[string]bool) bool {
	enabledKey := visibleMethodEnabledSettingKey(method)
	sourceKey := visibleMethodSourceSettingKey(method)
	if enabledKey == "" || sourceKey == "" || vals[enabledKey] != "true" {
		return false
	}
	source := NormalizeVisibleMethodSource(method, vals[sourceKey])
	return source != "" && available[source]
}
