package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func createLimitScopeTestUser(t *testing.T, ctx context.Context, client *dbent.Client) *dbent.User {
	t.Helper()
	user, err := client.User.Create().
		SetEmail("limit-scope@example.com").
		SetPasswordHash("hash").
		SetUsername("limit-scope-user").
		Save(ctx)
	require.NoError(t, err)
	return user
}

func createLimitScopeTestOrder(t *testing.T, ctx context.Context, client *dbent.Client, user *dbent.User, outTradeNo, paymentType, orderType, status, currency string, amount, payAmount float64, paidAt *time.Time) {
	t.Helper()
	b := client.PaymentOrder.Create().
		SetUserID(user.ID).
		SetUserEmail(user.Email).
		SetUserName(user.Username).
		SetAmount(amount).
		SetPayAmount(payAmount).
		SetFeeRate(0).
		SetRechargeCode("PAY-" + outTradeNo).
		SetOutTradeNo(outTradeNo).
		SetPaymentType(paymentType).
		SetPaymentTradeNo("").
		SetOrderType(orderType).
		SetStatus(status).
		SetExpiresAt(time.Now().Add(time.Hour)).
		SetClientIP("127.0.0.1").
		SetSrcHost("app.example.com")
	if paymentType == payment.TypeUSDT {
		b = b.SetProviderKey(payment.TypeGMPay).SetProviderSnapshot(map[string]any{
			"schema_version": 2,
			"currency":       currency,
		})
	}
	if paidAt != nil {
		b = b.SetPaidAt(*paidAt)
	}
	_, err := b.Save(ctx)
	require.NoError(t, err)
}

func TestPendingLimitScopesUSDTAndRegularSeparately(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	user := createLimitScopeTestUser(t, ctx, client)
	svc := &PaymentService{entClient: client}

	// Only a regular pending order exists.
	createLimitScopeTestOrder(t, ctx, client, user, "pending_regular_1", payment.TypeAlipay, payment.OrderTypeBalance, OrderStatusPending, "CNY", 10, 10, nil)
	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	// USDT pending quota (1) must not be consumed by the regular order.
	require.NoError(t, svc.checkPendingLimit(ctx, tx, user.ID, 1, payment.TypeUSDT))
	err = svc.checkPendingLimit(ctx, tx, user.ID, 1, payment.TypeAlipay)
	require.Error(t, err)
	require.Equal(t, "TOO_MANY_PENDING", infraerrors.Reason(err))
	// Regular max=2 still has room for one more.
	require.NoError(t, svc.checkPendingLimit(ctx, tx, user.ID, 2, payment.TypeAlipay))
	require.NoError(t, tx.Rollback())

	// A USDT pending order consumes only the USDT quota.
	createLimitScopeTestOrder(t, ctx, client, user, "pending_usdt_1", payment.TypeUSDT, payment.OrderTypeBalance, OrderStatusPending, "USD", 5, 5, nil)
	tx, err = client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	err = svc.checkPendingLimit(ctx, tx, user.ID, 1, payment.TypeUSDT)
	require.Error(t, err)
	require.Equal(t, "TOO_MANY_PENDING", infraerrors.Reason(err))
	require.NoError(t, svc.checkPendingLimit(ctx, tx, user.ID, 2, payment.TypeUSDT))
	require.NoError(t, svc.checkPendingLimit(ctx, tx, user.ID, 2, payment.TypeAlipay))
}

func TestDailyLimitScopesChannelCurrencyAndFinalPayableAmount(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	user := createLimitScopeTestUser(t, ctx, client)
	svc := &PaymentService{entClient: client}
	now := time.Now()

	createLimitScopeTestOrder(t, ctx, client, user, "daily_regular_70", payment.TypeAlipay, payment.OrderTypeBalance, OrderStatusCompleted, "CNY", 70, 70, &now)
	createLimitScopeTestOrder(t, ctx, client, user, "daily_usdt_30", payment.TypeUSDT, payment.OrderTypeBalance, OrderStatusCompleted, "USD", 30, 30, &now)
	createLimitScopeTestOrder(t, ctx, client, user, "daily_usdt_cny_20", payment.TypeUSDT, payment.OrderTypeBalance, OrderStatusCompleted, "CNY", 20, 20, &now)
	createLimitScopeTestOrder(t, ctx, client, user, "daily_subscription_100", payment.TypeAlipay, payment.OrderTypeSubscription, OrderStatusCompleted, "CNY", 100, 100, &now)

	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	// USDT USD usage counts only the 30 USD USDT order: the regular 70 CNY and
	// the 20 CNY USDT order must not consume it.
	require.NoError(t, svc.checkDailyLimit(ctx, tx, user.ID, payment.OrderTypeBalance, payment.TypeUSDT, "USD", 10, 50))
	require.NoError(t, svc.checkDailyLimit(ctx, tx, user.ID, payment.OrderTypeBalance, payment.TypeUSDT, "USD", 20, 50))
	err = svc.checkDailyLimit(ctx, tx, user.ID, payment.OrderTypeBalance, payment.TypeUSDT, "USD", 20.01, 50)
	require.Error(t, err)
	require.Equal(t, "DAILY_LIMIT_EXCEEDED", infraerrors.Reason(err))

	// Regular CNY usage counts only the 70 CNY Alipay balance order: the USDT
	// orders and the 100 CNY subscription order must not consume it.
	require.NoError(t, svc.checkDailyLimit(ctx, tx, user.ID, payment.OrderTypeBalance, payment.TypeAlipay, "CNY", 20, 100))
	err = svc.checkDailyLimit(ctx, tx, user.ID, payment.OrderTypeBalance, payment.TypeAlipay, "CNY", 30.01, 100)
	require.Error(t, err)
	require.Equal(t, "DAILY_LIMIT_EXCEEDED", infraerrors.Reason(err))

	// Subscription orders themselves skip the recharge daily limit.
	require.NoError(t, svc.checkDailyLimit(ctx, tx, user.ID, payment.OrderTypeSubscription, payment.TypeAlipay, "CNY", 1000, 1))
}

func TestDailyLimitCountsFeeInclusivePayAmount(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	user := createLimitScopeTestUser(t, ctx, client)
	svc := &PaymentService{entClient: client}
	now := time.Now()

	// Amount 100, fee-inclusive pay_amount 105.
	createLimitScopeTestOrder(t, ctx, client, user, "daily_usdt_fee_105", payment.TypeUSDT, payment.OrderTypeBalance, OrderStatusCompleted, "USD", 100, 105, &now)
	tx, err := client.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	// 105 + 10 > 110 -> rejected (if usage had been the fee-exclusive 100,
	// 100 + 10 <= 110 would have wrongly passed).
	err = svc.checkDailyLimit(ctx, tx, user.ID, payment.OrderTypeBalance, payment.TypeUSDT, "USD", 10, 110)
	require.Error(t, err)
	require.Equal(t, "DAILY_LIMIT_EXCEEDED", infraerrors.Reason(err))
	// 105 + 5 <= 110 -> allowed.
	require.NoError(t, svc.checkDailyLimit(ctx, tx, user.ID, payment.OrderTypeBalance, payment.TypeUSDT, "USD", 5, 110))
}
