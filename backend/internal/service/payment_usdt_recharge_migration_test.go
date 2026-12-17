package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestGetPaymentConfigMigratesLegacyUSDTConfigOnce(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingPaymentEnabled:      "true",
		SettingUSDTRechargeEnabled: "true",
		SettingMinRechargeAmount:   "6.75",
		SettingMaxRechargeAmount:   "1000.00",
		SettingDailyRechargeLimit:  "500.00",
		SettingOrderTimeoutMinutes: "15",
		SettingMaxPendingOrders:    "4",
		SettingBalanceRechargeMult: "1.25",
		SettingRechargeFeeRate:     "3.00",
		SettingRechargeBonusTiers:  `[{"min_amount":100,"bonus_percent":20}]`,
		SettingRechargeBonusMode:   "discount",
		SettingRechargeBonusNotice: "regular notice",
		SettingHelpText:            "regular help",
		SettingHelpImageURL:        "https://example.com/regular-help.png",
	}}
	svc := &PaymentConfigService{settingRepo: repo}

	cfg, err := svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "1", repo.values[SettingUSDTRechargeConfigVersion])
	require.Equal(t, 6.75, cfg.USDTRechargeMinAmount)
	require.Equal(t, 1000.0, cfg.USDTRechargeMaxAmount)
	require.Equal(t, 500.0, cfg.USDTRechargeDailyLimit)
	require.Equal(t, 10, cfg.USDTRechargeOrderTimeoutMin)
	require.Equal(t, 4, cfg.USDTRechargeMaxPendingOrders)
	require.Equal(t, 1.25, cfg.USDTRechargeBalanceMult)
	require.Equal(t, 3.0, cfg.USDTRechargeFeeRate)
	require.Equal(t, "discount", cfg.USDTRechargeBonusMode)
	require.Equal(t, "regular notice", cfg.USDTRechargeBonusNotice)
	require.Equal(t, "regular help", cfg.USDTRechargeHelpText)
	require.Equal(t, "https://example.com/regular-help.png", cfg.USDTRechargeHelpImageURL)
	require.Len(t, cfg.USDTRechargeBonusTiers, 1)

	// After migration, editing regular values must not change USDT values.
	repo.values[SettingMinRechargeAmount] = "1.00"
	repo.values[SettingBalanceRechargeMult] = "0.15"
	repo.values[SettingRechargeBonusMode] = "bonus"
	repo.values[SettingRechargeBonusTiers] = `[{"min_amount":100,"bonus_percent":50}]`
	repo.values[SettingRechargeBonusNotice] = "changed regular notice"
	repo.values[SettingHelpText] = "changed regular help"
	cfg2, err := svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, 1.0, cfg2.MinAmount)
	require.Equal(t, 0.15, cfg2.BalanceRechargeMultiplier)
	require.Equal(t, "bonus", cfg2.RechargeBonusMode)
	require.Equal(t, 6.75, cfg2.USDTRechargeMinAmount)
	require.Equal(t, 1.25, cfg2.USDTRechargeBalanceMult)
	require.Equal(t, "discount", cfg2.USDTRechargeBonusMode)
	require.Len(t, cfg2.USDTRechargeBonusTiers, 1)
	require.Equal(t, 20.0, cfg2.USDTRechargeBonusTiers[0].BonusPercent)
	require.Equal(t, "regular notice", cfg2.USDTRechargeBonusNotice)
	require.Equal(t, "regular help", cfg2.USDTRechargeHelpText)
}

func TestGetPaymentConfigNewSiteUsesIndependentUSDTDefaults(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingMinRechargeAmount:   "7.00",
		SettingBalanceRechargeMult: "2.00",
		SettingRechargeFeeRate:     "5.00",
		SettingOrderTimeoutMinutes: "30",
	}}
	svc := &PaymentConfigService{settingRepo: repo}

	cfg, err := svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "1", repo.values[SettingUSDTRechargeConfigVersion])
	require.Equal(t, 7.0, cfg.MinAmount)
	require.Equal(t, 2.0, cfg.BalanceRechargeMultiplier)
	require.Equal(t, 5.0, cfg.RechargeFeeRate)
	// Brand-new sites do not inherit regular settings for USDT.
	require.Equal(t, 0.0, cfg.USDTRechargeMinAmount)
	require.Equal(t, 0.0, cfg.USDTRechargeMaxAmount)
	require.Equal(t, 0.0, cfg.USDTRechargeDailyLimit)
	require.Equal(t, 10, cfg.USDTRechargeOrderTimeoutMin)
	require.Equal(t, 3, cfg.USDTRechargeMaxPendingOrders)
	require.Equal(t, 1.0, cfg.USDTRechargeBalanceMult)
	require.Equal(t, 0.0, cfg.USDTRechargeFeeRate)
	require.Empty(t, cfg.USDTRechargeBonusTiers)
	require.Equal(t, "bonus", cfg.USDTRechargeBonusMode)

	repo.values[SettingMinRechargeAmount] = "3.00"
	repo.values[SettingBalanceRechargeMult] = "0.50"
	cfg2, err := svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, 0.0, cfg2.USDTRechargeMinAmount)
	require.Equal(t, 1.0, cfg2.USDTRechargeBalanceMult)
}

func TestUpdatePaymentConfigPartialUSDTBonusUsesMigratedMode(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingUSDTRechargeEnabled: "true",
		SettingRechargeBonusMode:   "discount",
		SettingRechargeBonusTiers:  `[{"min_amount":100,"bonus_percent":20}]`,
	}}
	svc := &PaymentConfigService{settingRepo: repo}

	// The old site has not saved USDT bonus settings yet; the migration
	// snapshots the effective discount mode. Submitting only a 100% USDT tier
	// must therefore be rejected instead of being stored and later ignored.
	tiers := []RechargeBonusTier{{MinAmount: 100, BonusPercent: 100}}
	err := svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeBonusTiers: &tiers})
	require.Error(t, err)
	require.Equal(t, "INVALID_RECHARGE_BONUS_TIERS", infraerrors.Reason(err))
	cfg, err := svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "discount", cfg.USDTRechargeBonusMode)
	require.NotEqual(t, 100.0, cfg.USDTRechargeBonusTiers[0].BonusPercent)

	mode := "bonus"
	err = svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeBonusTiers: &tiers, USDTRechargeBonusMode: &mode})
	require.NoError(t, err)
	cfg, err = svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "bonus", cfg.USDTRechargeBonusMode)
	require.Len(t, cfg.USDTRechargeBonusTiers, 1)
	require.Equal(t, 100.0, cfg.USDTRechargeBonusTiers[0].BonusPercent)
}

func TestUpdatePaymentConfigRejectsNegativeAndInvalidLimits(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingUSDTRechargeEnabled:   "true",
		SettingUSDTRechargeMinAmount: "50.00",
		SettingUSDTRechargeMaxAmount: "100.00",
		SettingMinRechargeAmount:     "50.00",
		SettingMaxRechargeAmount:     "100.00",
	}}
	svc := &PaymentConfigService{settingRepo: repo}

	negativeDaily := -1.0
	err := svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeDailyLimit: &negativeDaily})
	require.Error(t, err)
	require.Equal(t, "INVALID_USDT_RECHARGE_DAILY_LIMIT", infraerrors.Reason(err))
	require.NotEqual(t, "-1.00", repo.values[SettingUSDTRechargeDailyLimit])

	maxBelowMin := 10.0
	err = svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeMaxAmount: &maxBelowMin})
	require.Error(t, err)
	require.Equal(t, "INVALID_USDT_RECHARGE_AMOUNT_RANGE", infraerrors.Reason(err))
	require.Equal(t, "100.00", repo.values[SettingUSDTRechargeMaxAmount])

	// Only max is updated: cross-field validation uses the effective min (50).
	minAboveMax := 120.0
	maxFine := 80.0
	err = svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeMinAmount: &minAboveMax, USDTRechargeMaxAmount: &maxFine})
	require.Error(t, err)
	require.Equal(t, "INVALID_USDT_RECHARGE_AMOUNT_RANGE", infraerrors.Reason(err))

	zeroTimeout := 0
	err = svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeOrderTimeoutMin: &zeroTimeout})
	require.Error(t, err)
	require.Equal(t, "INVALID_USDT_RECHARGE_ORDER_TIMEOUT", infraerrors.Reason(err))

	zeroPending := 0
	err = svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeMaxPendingOrders: &zeroPending})
	require.Error(t, err)
	require.Equal(t, "INVALID_USDT_RECHARGE_MAX_PENDING_ORDERS", infraerrors.Reason(err))

	// Regular limits are validated with the same rules.
	negativeRegular := -5.0
	err = svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{MinAmount: &negativeRegular})
	require.Error(t, err)
	require.Equal(t, "INVALID_RECHARGE_MIN_AMOUNT", infraerrors.Reason(err))
	regularMaxBelowMin := 5.0
	err = svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{MaxAmount: &regularMaxBelowMin})
	require.Error(t, err)
	require.Equal(t, "INVALID_RECHARGE_AMOUNT_RANGE", infraerrors.Reason(err))
}

func TestUpdatePaymentConfigAcceptsTwoDecimalFeeRates(t *testing.T) {
	ctx := context.Background()
	rates := []float64{0.29, 1.10, 1.15, 2.30, 1.50, 5.00}
	for _, rate := range rates {
		repo := &paymentConfigSettingRepoStub{values: map[string]string{SettingUSDTRechargeEnabled: "true"}}
		svc := &PaymentConfigService{settingRepo: repo}
		v := rate
		require.NoError(t, svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeFeeRate: &v}), "USDT fee rate %v", rate)
		cfg, err := svc.GetPaymentConfig(ctx)
		require.NoError(t, err)
		require.InDelta(t, rate, cfg.USDTRechargeFeeRate, 1e-9)
	}
	// Regular fee rate uses the same decimal check.
	repo := &paymentConfigSettingRepoStub{values: map[string]string{}}
	svc := &PaymentConfigService{settingRepo: repo}
	v := 0.29
	require.NoError(t, svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{RechargeFeeRate: &v}))
	require.Equal(t, "0.29", repo.values[SettingRechargeFeeRate])

	// More than two decimals is still rejected.
	bad := 1.005
	err := svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeFeeRate: &bad})
	require.Error(t, err)
	require.Equal(t, "INVALID_USDT_RECHARGE_FEE_RATE", infraerrors.Reason(err))
}

func TestUpdatePaymentConfigRejectsUSDTRangeWhenMinSetBeforeMax(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{SettingUSDTRechargeEnabled: "true"}}
	svc := &PaymentConfigService{settingRepo: repo}
	min := 50.0
	require.NoError(t, svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeMinAmount: &min}))
	max := 10.0
	err := svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{USDTRechargeMaxAmount: &max})
	require.Error(t, err)
	require.Equal(t, "INVALID_USDT_RECHARGE_AMOUNT_RANGE", infraerrors.Reason(err))
}

var _ = payment.TypeUSDT

func TestUpdateRegularMultiplierAfterUpgradeDoesNotChangeUSDTQuote(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingUSDTRechargeEnabled: "true",
		SettingBalanceRechargeMult: "1.00",
		SettingRechargeBonusTiers:  `[{"min_amount":100,"bonus_percent":20}]`,
		SettingRechargeBonusMode:   "bonus",
	}}
	svc := &PaymentConfigService{settingRepo: repo}

	// No USDT-specific config was saved before the upgrade. The first API
	// update snapshots the effective USDT values before changing the regular
	// multiplier from 1 to 0.15.
	nextMultiplier := 0.15
	require.NoError(t, svc.UpdatePaymentConfig(ctx, UpdatePaymentConfigRequest{BalanceRechargeMultiplier: &nextMultiplier}))

	cfg, err := svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, 0.15, cfg.BalanceRechargeMultiplier)
	// USDT multiplier stays at the value it inherited at migration time.
	require.Equal(t, 1.0, cfg.USDTRechargeBalanceMult)
	quote := quoteRechargeBonus(&PaymentConfig{
		BalanceRechargeMultiplier: cfg.USDTRechargeBalanceMult,
		RechargeBonusTiers:        cfg.USDTRechargeBonusTiers,
		RechargeBonusMode:         cfg.USDTRechargeBonusMode,
	}, 100, "CNY")
	require.Equal(t, 120.0, quote.Credited)
}

func TestGetPaymentConfigMigrationPreservesExplicitZerosAndEmptyValues(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingUSDTRechargeEnabled:      "true",
		SettingMinRechargeAmount:        "50.00",
		SettingMaxRechargeAmount:        "100.00",
		SettingDailyRechargeLimit:       "500.00",
		SettingBalanceRechargeMult:      "3.00",
		SettingRechargeFeeRate:          "5.00",
		SettingRechargeBonusTiers:       `[{"min_amount":100,"bonus_percent":20}]`,
		SettingRechargeBonusNotice:      "regular notice",
		SettingHelpText:                 "regular help",
		SettingUSDTRechargeMinAmount:    "",
		SettingUSDTRechargeMaxAmount:    "",
		SettingUSDTRechargeDailyLimit:   "",
		SettingUSDTRechargeBalanceMult:  "1",
		SettingUSDTRechargeFeeRate:      "0.00",
		SettingUSDTRechargeBonusTiers:   "",
		SettingUSDTRechargeBonusNotice:  "",
		SettingUSDTRechargeHelpText:     "",
		SettingUSDTRechargeHelpImageURL: "",
	}}
	svc := &PaymentConfigService{settingRepo: repo}
	cfg, err := svc.GetPaymentConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "1", repo.values[SettingUSDTRechargeConfigVersion])
	require.Equal(t, 0.0, cfg.USDTRechargeMinAmount)
	require.Equal(t, 0.0, cfg.USDTRechargeMaxAmount)
	require.Equal(t, 0.0, cfg.USDTRechargeDailyLimit)
	require.Equal(t, 1.0, cfg.USDTRechargeBalanceMult)
	require.Equal(t, 0.0, cfg.USDTRechargeFeeRate)
	require.Empty(t, cfg.USDTRechargeBonusTiers)
	require.Empty(t, cfg.USDTRechargeBonusNotice)
	require.Empty(t, cfg.USDTRechargeHelpText)
	require.Empty(t, cfg.USDTRechargeHelpImageURL)
	// Regular settings are still their own values.
	require.Equal(t, 50.0, cfg.MinAmount)
	require.Equal(t, 3.0, cfg.BalanceRechargeMultiplier)
	require.Equal(t, 5.0, cfg.RechargeFeeRate)
	require.Len(t, cfg.RechargeBonusTiers, 1)
}
