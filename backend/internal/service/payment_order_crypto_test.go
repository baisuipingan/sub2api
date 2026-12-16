package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func paymentOrderCryptoFixture() *dbent.PaymentOrder {
	return &dbent.PaymentOrder{
		ID: 1,
		ProviderSnapshot: map[string]any{
			"schema_version":       2,
			"provider_key":         payment.TypeGMPay,
			"provider_instance_id": "91",
			"merchant_id":          "1000",
			"currency":             "CNY",
			"crypto_amount":        "1.51",
			"crypto_currency":      "USDT",
			"crypto_network":       "bsc",
			"crypto_address":       "0xabc",
			"crypto_tx_hash":       "0xhash",
		},
	}
}

func TestPaymentCryptoInfoFromMetadataMapsGMPayFields(t *testing.T) {
	t.Parallel()

	info := paymentCryptoInfoFromMetadata(map[string]string{
		"actual_amount":        "1.51",
		"token":                "usdt",
		"network":              "BSC",
		"receive_address":      "0xabc",
		"block_transaction_id": "0xhash",
	})
	require.Equal(t, PaymentCryptoInfo{
		CryptoAmount:   "1.51",
		CryptoCurrency: "USDT",
		CryptoNetwork:  "bsc",
		CryptoAddress:  "0xabc",
		CryptoTxHash:   "0xhash",
	}, info)

	// Unrelated metadata from non-crypto providers must not be interpreted as
	// USDT payment details.
	require.Equal(t, PaymentCryptoInfo{}, paymentCryptoInfoFromMetadata(map[string]string{
		"network":  "visa",
		"currency": "USD",
	}))
}

func TestPaymentOrderCryptoInfoReadsPersistedSnapshot(t *testing.T) {
	t.Parallel()

	info := PaymentOrderCryptoInfo(paymentOrderCryptoFixture())
	require.Equal(t, "1.51", info.CryptoAmount)
	require.Equal(t, "USDT", info.CryptoCurrency)
	require.Equal(t, "bsc", info.CryptoNetwork)
	require.Equal(t, "0xabc", info.CryptoAddress)
	require.Equal(t, "0xhash", info.CryptoTxHash)
}

func TestPersistPaymentCryptoDetailsMergesSnapshot(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	user, err := client.User.Create().
		SetEmail("gmpay-crypto@example.com").
		SetPasswordHash("hash").
		SetUsername("gmpay-crypto-user").
		Save(ctx)
	require.NoError(t, err)

	order, err := client.PaymentOrder.Create().
		SetUserID(user.ID).
		SetUserEmail(user.Email).
		SetUserName(user.Username).
		SetAmount(10.1).
		SetPayAmount(10).
		SetFeeRate(0).
		SetRechargeCode("GMPAY-CRYPTO").
		SetOutTradeNo("sub2_gmpay_crypto").
		SetPaymentType(payment.TypeUSDT).
		SetPaymentTradeNo("gm-trade").
		SetOrderType(payment.OrderTypeBalance).
		SetStatus(OrderStatusCompleted).
		SetExpiresAt(time.Now().Add(time.Minute)).
		SetClientIP("127.0.0.1").
		SetSrcHost("app.example.com").
		SetProviderSnapshot(map[string]any{
			"schema_version": 2,
			"provider_key":   payment.TypeGMPay,
			"merchant_id":    "1000",
			"currency":       "CNY",
		}).
		Save(ctx)
	require.NoError(t, err)

	svc := &PaymentService{entClient: client}
	err = svc.persistPaymentCryptoDetails(ctx, order, map[string]string{
		"pid":                  "1000",
		"actual_amount":        "1.51",
		"token":                "USDT",
		"network":              "bsc",
		"receive_address":      "0xabc",
		"block_transaction_id": "0xhash",
	})
	require.NoError(t, err)

	reloaded, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, float64(2), reloaded.ProviderSnapshot["schema_version"])
	require.Equal(t, "1000", reloaded.ProviderSnapshot["merchant_id"])
	require.Equal(t, "CNY", reloaded.ProviderSnapshot["currency"])
	require.Equal(t, "1.51", reloaded.ProviderSnapshot["crypto_amount"])
	require.Equal(t, "USDT", reloaded.ProviderSnapshot["crypto_currency"])
	require.Equal(t, "bsc", reloaded.ProviderSnapshot["crypto_network"])
	require.Equal(t, "0xabc", reloaded.ProviderSnapshot["crypto_address"])
	require.Equal(t, "0xhash", reloaded.ProviderSnapshot["crypto_tx_hash"])

	info := PaymentOrderCryptoInfo(reloaded)
	require.Equal(t, "1.51", info.CryptoAmount)
	require.Equal(t, "USDT", info.CryptoCurrency)
	require.Equal(t, "bsc", info.CryptoNetwork)
}

func TestBuildPaymentOrderProviderSnapshotIncludesGMPayIdentity(t *testing.T) {
	t.Parallel()

	snapshot := buildPaymentOrderProviderSnapshot(&payment.InstanceSelection{
		InstanceID:  "91",
		ProviderKey: payment.TypeGMPay,
		Config: map[string]string{
			"pid":       "1000",
			"secretKey": "secret",
		},
	}, CreateOrderRequest{PaymentType: payment.TypeUSDT})

	require.Equal(t, "1000", snapshot["merchant_id"])
	require.Equal(t, payment.TypeGMPay, snapshot["provider_key"])
	require.Equal(t, "CNY", snapshot["currency"])
	require.NotContains(t, snapshot, "secretKey")
}

func TestValidateProviderNotificationMetadataGMPayPID(t *testing.T) {
	t.Parallel()

	order := paymentOrderCryptoFixture()
	require.NoError(t, validateProviderNotificationMetadata(order, payment.TypeGMPay, map[string]string{"pid": "1000"}))
	err := validateProviderNotificationMetadata(order, payment.TypeGMPay, map[string]string{"pid": "9999"})
	require.ErrorContains(t, err, "gmpay pid mismatch")
	require.ErrorContains(t, validateProviderNotificationMetadata(order, payment.TypeGMPay, nil), "missing pid")
}

func TestPaymentCryptoInfoFromMetadataOnlyUsesActualTokenAmount(t *testing.T) {
	t.Parallel()

	info := paymentCryptoInfoFromMetadata(map[string]string{
		"crypto_amount":   "2.50",
		"crypto_currency": "USDT",
		"crypto_network":  "tron",
	})
	require.Equal(t, "2.50", info.CryptoAmount)
	require.Equal(t, "USDT", info.CryptoCurrency)
	require.Equal(t, "tron", info.CryptoNetwork)
	require.Equal(t, PaymentCryptoInfo{}, paymentCryptoInfoFromMetadata(map[string]string{
		"crypto_amount": "",
		"token":         "USDT",
		"network":       "tron",
	}))
}
