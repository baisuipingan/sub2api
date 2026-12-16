//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestReconcilePendingPaymentOrdersFulfillsGMPayOrder(t *testing.T) {
	ctx := context.Background()
	client := newPaymentOrderLifecycleTestClient(t)
	const tradeID = "H-UcRiC5biOlzVvDr4jj4Ljw"

	gmpayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/pay/check-status/" + tradeID:
			_, _ = w.Write([]byte(`{"status_code":200,"message":"success","data":{"trade_id":"` + tradeID + `","status":2}}`))
		case "/pay/checkout-counter-resp/" + tradeID:
			_, _ = w.Write([]byte(`{"status_code":200,"message":"success","data":{"trade_id":"` + tradeID + `","amount":10,"actual_amount":1.51,"token":"USDT","currency":"CNY","receive_address":"0x2a8cc1c97c2689bb2cc3a21386e46","network":"bsc","status":2}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gmpayServer.Close()

	configJSON, err := json.Marshal(map[string]string{
		"apiBase":       gmpayServer.URL,
		"pid":           "1000",
		"secretKey":     "fixture-secret",
		"notifyUrl":     "https://app.example.com/api/v1/payment/webhook/gmpay",
		"returnUrl":     "https://app.example.com/payment/result",
		"cashierOrigin": "https://pay.example.com",
	})
	require.NoError(t, err)

	instance, err := client.PaymentProviderInstance.Create().
		SetProviderKey(payment.TypeGMPay).
		SetName("GM Pay USDT").
		SetConfig(string(configJSON)).
		SetSupportedTypes(payment.TypeUSDT).
		SetEnabled(true).
		Save(ctx)
	require.NoError(t, err)

	user, err := client.User.Create().
		SetEmail("gmpay-reconcile@example.com").
		SetPasswordHash("hash").
		SetUsername("gmpay-reconcile-user").
		Save(ctx)
	require.NoError(t, err)

	order, err := client.PaymentOrder.Create().
		SetUserID(user.ID).
		SetUserEmail(user.Email).
		SetUserName(user.Username).
		SetAmount(10.1).
		SetPayAmount(10).
		SetFeeRate(0).
		SetRechargeCode("GMPAY-RECONCILE").
		SetOutTradeNo("sub2_gmpay_reconcile").
		SetPaymentType(payment.TypeUSDT).
		SetPaymentTradeNo(tradeID).
		SetOrderType(payment.OrderTypeBalance).
		SetStatus(OrderStatusPending).
		SetExpiresAt(time.Now().Add(10 * time.Minute)).
		SetClientIP("127.0.0.1").
		SetSrcHost("app.example.com").
		SetProviderInstanceID(strconv.FormatInt(instance.ID, 10)).
		SetProviderKey(payment.TypeGMPay).
		SetProviderSnapshot(map[string]any{
			"schema_version":       2,
			"provider_instance_id": strconv.FormatInt(instance.ID, 10),
			"provider_key":         payment.TypeGMPay,
			"merchant_id":          "1000",
			"currency":             "CNY",
		}).
		Save(ctx)
	require.NoError(t, err)

	userRepo := &mockUserRepo{
		getByIDUser: &User{
			ID:       user.ID,
			Email:    user.Email,
			Username: user.Username,
			Balance:  0,
		},
	}
	userRepo.updateBalanceFn = func(_ context.Context, id int64, amount float64) error {
		require.Equal(t, user.ID, id)
		userRepo.getByIDUser.Balance += amount
		return nil
	}
	redeemRepo := &paymentOrderLifecycleRedeemRepo{
		codesByCode: map[string]*RedeemCode{
			order.RechargeCode: {
				ID:     1,
				Code:   order.RechargeCode,
				Type:   RedeemTypeBalance,
				Value:  order.Amount,
				Status: StatusUnused,
			},
		},
	}
	redeemService := NewRedeemService(redeemRepo, userRepo, nil, nil, nil, client, nil, nil)
	svc := &PaymentService{
		entClient:       client,
		registry:        payment.NewRegistry(),
		loadBalancer:    payment.NewDefaultLoadBalancer(client, nil),
		redeemService:   redeemService,
		userRepo:        userRepo,
		providersLoaded: true,
	}

	notification := payment.PaymentNotification{
		OrderID: order.OutTradeNo, TradeNo: tradeID, Amount: 10,
		Status: payment.NotificationStatusSuccess,
		Metadata: map[string]string{
			"pid": "1000", "currency": "CNY", "crypto_amount": "1.52",
			"crypto_currency": "USDT", "crypto_network": "tron", "crypto_address": "child", "crypto_tx_hash": "tx1",
		},
	}
	for _, change := range []func(*payment.PaymentNotification){
		func(n *payment.PaymentNotification) { n.TradeNo = "other-trade" },
		func(n *payment.PaymentNotification) { n.Amount = 9.99 },
		func(n *payment.PaymentNotification) { n.Metadata = map[string]string{"pid": "1000", "currency": "USD"} },
		func(n *payment.PaymentNotification) {
			n.Metadata = map[string]string{"pid": "other", "currency": "CNY"}
		},
	} {
		invalid := notification
		change(&invalid)
		require.Error(t, svc.HandlePaymentNotification(ctx, &invalid, payment.TypeGMPay))
	}
	before, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusPending, before.Status)
	require.Empty(t, PaymentOrderCryptoInfo(before))
	require.Zero(t, userRepo.getByIDUser.Balance)

	recovered, err := svc.ReconcilePendingPaymentOrders(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, recovered)

	reloaded, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusCompleted, reloaded.Status)
	require.Equal(t, tradeID, reloaded.PaymentTradeNo)
	require.Equal(t, 10.0, reloaded.PayAmount)
	require.InDelta(t, 10.1, userRepo.getByIDUser.Balance, 1e-9)

	info := PaymentOrderCryptoInfo(reloaded)
	require.Equal(t, "1.51", info.CryptoAmount)
	require.Equal(t, "USDT", info.CryptoCurrency)
	require.Equal(t, "bsc", info.CryptoNetwork)
	require.Equal(t, "0x2a8cc1c97c2689bb2cc3a21386e46", info.CryptoAddress)

	// The signed child settlement arrives after a poll completed the parent.
	require.NoError(t, svc.HandlePaymentNotification(ctx, &notification, payment.TypeGMPay))
	settled, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, "tx1", PaymentOrderCryptoInfo(settled).CryptoTxHash)
	require.Equal(t, "tron", PaymentOrderCryptoInfo(settled).CryptoNetwork)
	require.Equal(t, "child", PaymentOrderCryptoInfo(settled).CryptoAddress)
	require.Equal(t, "1.52", PaymentOrderCryptoInfo(settled).CryptoAmount)
	require.NoError(t, svc.HandlePaymentNotification(ctx, &notification, payment.TypeGMPay))
	require.NoError(t, svc.HandlePaymentNotification(ctx, &payment.PaymentNotification{
		OrderID: order.OutTradeNo, TradeNo: tradeID, Status: payment.NotificationStatusSuccess, Amount: 10,
		Metadata: map[string]string{"pid": "1000", "currency": "CNY", "crypto_amount": "1.51", "crypto_currency": "USDT", "crypto_network": "bsc"},
	}, payment.TypeGMPay))
	duplicate, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, settled.UpdatedAt, duplicate.UpdatedAt)
	require.Equal(t, PaymentOrderCryptoInfo(settled), PaymentOrderCryptoInfo(duplicate))
	require.InDelta(t, 10.1, userRepo.getByIDUser.Balance, 1e-9)
}

func TestGMPayDuplicateDuringFulfillmentPreservesLease(t *testing.T) {
	ctx := context.Background()
	client := newPaymentOrderLifecycleTestClient(t)
	user, err := client.User.Create().SetEmail("lease-gm@example.com").SetPasswordHash("hash").SetUsername("gm-lease").Save(ctx)
	require.NoError(t, err)
	order, err := client.PaymentOrder.Create().SetUserID(user.ID).SetUserEmail(user.Email).SetUserName(user.Username).
		SetAmount(10).SetPayAmount(10).SetFeeRate(0).SetRechargeCode("GM-LEASE").SetOutTradeNo("gm-lease").
		SetPaymentType(payment.TypeUSDT).SetPaymentTradeNo("gm-transaction").SetProviderKey(payment.TypeGMPay).
		SetOrderType(payment.OrderTypeBalance).SetStatus(OrderStatusPaid).SetExpiresAt(time.Now().Add(time.Minute)).
		SetClientIP("127.0.0.1").SetSrcHost("example.com").
		SetProviderSnapshot(map[string]any{"provider_key": payment.TypeGMPay, "currency": "USD", "merchant_id": "1000"}).Save(ctx)
	require.NoError(t, err)
	svc := &PaymentService{entClient: client}
	lease, err := svc.acquirePaymentFulfillmentLease(ctx, order)
	require.NoError(t, err)
	duplicate := &payment.PaymentNotification{OrderID: order.OutTradeNo, TradeNo: order.PaymentTradeNo, Amount: 10, Status: payment.NotificationStatusSuccess,
		Metadata: map[string]string{"pid": "1000", "currency": "USD", "crypto_amount": "10", "crypto_currency": "USDT", "crypto_tx_hash": "tx2"}}
	require.Error(t, svc.HandlePaymentNotification(ctx, duplicate, payment.TypeGMPay))
	require.NoError(t, svc.markCompleted(ctx, order, lease, "RECHARGE_SUCCESS"))
	require.NoError(t, svc.HandlePaymentNotification(ctx, duplicate, payment.TypeGMPay))
	reloaded, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusCompleted, reloaded.Status)
	require.Equal(t, "tx2", PaymentOrderCryptoInfo(reloaded).CryptoTxHash)
}
