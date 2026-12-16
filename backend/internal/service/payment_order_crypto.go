package service

import (
	"context"
	"fmt"
	"strings"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
)

// PaymentCryptoInfo carries the on-chain amount actually collected by a
// crypto payment provider. It is embedded in order API responses so clients
// can show the exact token amount and network without exposing the whole
// provider snapshot.
type PaymentCryptoInfo struct {
	CryptoAmount   string `json:"crypto_amount,omitempty"`
	CryptoCurrency string `json:"crypto_currency,omitempty"`
	CryptoNetwork  string `json:"crypto_network,omitempty"`
	CryptoAddress  string `json:"crypto_address,omitempty"`
	CryptoTxHash   string `json:"crypto_tx_hash,omitempty"`
}

func paymentCryptoInfoFromRaw(amount, currency, network, address, txHash string) PaymentCryptoInfo {
	return PaymentCryptoInfo{
		CryptoAmount:   strings.TrimSpace(amount),
		CryptoCurrency: strings.ToUpper(strings.TrimSpace(currency)),
		CryptoNetwork:  strings.ToLower(strings.TrimSpace(network)),
		CryptoAddress:  strings.TrimSpace(address),
		CryptoTxHash:   strings.TrimSpace(txHash),
	}
}

func paymentCryptoInfoFromMetadata(metadata map[string]string) PaymentCryptoInfo {
	if len(metadata) == 0 {
		return PaymentCryptoInfo{}
	}
	info := paymentCryptoInfoFromRaw(
		paymentFirstNonEmptyString(metadata["crypto_amount"], metadata["actual_amount"]),
		paymentFirstNonEmptyString(metadata["crypto_currency"], metadata["token"]),
		paymentFirstNonEmptyString(metadata["crypto_network"], metadata["network"]),
		paymentFirstNonEmptyString(metadata["crypto_address"], metadata["receive_address"]),
		paymentFirstNonEmptyString(metadata["crypto_tx_hash"], metadata["block_transaction_id"]),
	)
	// Only treat metadata as on-chain payment details when it identifies an
	// actual token amount. Other providers may carry unrelated "network" keys.
	if info.CryptoAmount == "" || (info.CryptoCurrency == "" && info.CryptoNetwork == "") {
		return PaymentCryptoInfo{}
	}
	return info
}

// PaymentOrderCryptoInfo returns persisted on-chain payment details for an
// order. Orders paid through traditional gateways return an empty value.
func PaymentOrderCryptoInfo(order *dbent.PaymentOrder) PaymentCryptoInfo {
	if order == nil || len(order.ProviderSnapshot) == 0 {
		return PaymentCryptoInfo{}
	}
	return paymentCryptoInfoFromRaw(
		paymentFirstNonEmptyString(psSnapshotStringValue(order.ProviderSnapshot["crypto_amount"]), psSnapshotStringValue(order.ProviderSnapshot["actual_amount"])),
		paymentFirstNonEmptyString(psSnapshotStringValue(order.ProviderSnapshot["crypto_currency"]), psSnapshotStringValue(order.ProviderSnapshot["token"])),
		paymentFirstNonEmptyString(psSnapshotStringValue(order.ProviderSnapshot["crypto_network"]), psSnapshotStringValue(order.ProviderSnapshot["network"])),
		paymentFirstNonEmptyString(psSnapshotStringValue(order.ProviderSnapshot["crypto_address"]), psSnapshotStringValue(order.ProviderSnapshot["receive_address"])),
		paymentFirstNonEmptyString(psSnapshotStringValue(order.ProviderSnapshot["crypto_tx_hash"]), psSnapshotStringValue(order.ProviderSnapshot["block_transaction_id"])),
	)
}

func paymentFirstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func paymentCryptoSnapshot(order *dbent.PaymentOrder, metadata map[string]string) map[string]any {
	info := paymentCryptoInfoFromMetadata(metadata)
	if info == (PaymentCryptoInfo{}) {
		return nil
	}

	snapshot := make(map[string]any, len(order.ProviderSnapshot)+5)
	for key, value := range order.ProviderSnapshot {
		snapshot[key] = value
	}
	if info.CryptoTxHash != "" {
		// An earlier lookup may have returned the original (unpaid) wallet.
		// Do not mix it with details from the actual settlement.
		delete(snapshot, "crypto_network")
		delete(snapshot, "crypto_address")
	}
	setIfNotEmpty := func(key, value string) {
		if value != "" {
			snapshot[key] = value
		}
	}
	setIfNotEmpty("crypto_amount", info.CryptoAmount)
	setIfNotEmpty("crypto_currency", info.CryptoCurrency)
	setIfNotEmpty("crypto_network", info.CryptoNetwork)
	setIfNotEmpty("crypto_address", info.CryptoAddress)
	setIfNotEmpty("crypto_tx_hash", info.CryptoTxHash)

	return snapshot
}

// Only a signed settlement may replace provisional checkout details. A second
// delivery must not change updated_at while another worker holds the order.
func (s *PaymentService) persistPaymentCryptoDetails(ctx context.Context, order *dbent.PaymentOrder, metadata map[string]string) error {
	current, err := s.entClient.PaymentOrder.Get(ctx, order.ID)
	if err != nil {
		return fmt.Errorf("reload settled payment: %w", err)
	}
	if current.PaymentTradeNo != order.PaymentTradeNo {
		return fmt.Errorf("gmpay trade changed during settlement")
	}
	if current.Status != OrderStatusCompleted {
		return nil
	}
	hash := PaymentOrderCryptoInfo(current).CryptoTxHash
	if hash != "" {
		if hash != paymentCryptoInfoFromMetadata(metadata).CryptoTxHash {
			return fmt.Errorf("gmpay settlement transaction hash mismatch")
		}
		return nil
	}
	snapshot := paymentCryptoSnapshot(current, metadata)
	if snapshot == nil {
		return nil
	}
	_, err = s.entClient.PaymentOrder.UpdateOneID(current.ID).Where(
		paymentorder.StatusEQ(OrderStatusCompleted),
		paymentorder.PaymentTradeNoEQ(current.PaymentTradeNo),
		func(s *sql.Selector) {
			// Apply only the first signed settlement, even if two callbacks
			// read the same provisional checkout details concurrently.
			s.Where(sql.Not(sqljson.HasKey(s.C(paymentorder.FieldProviderSnapshot), sqljson.Path("crypto_tx_hash"))))
		},
	).SetProviderSnapshot(snapshot).Save(ctx)
	if dbent.IsNotFound(err) {
		latest, getErr := s.entClient.PaymentOrder.Get(ctx, current.ID)
		if getErr == nil && latest.PaymentTradeNo == current.PaymentTradeNo &&
			PaymentOrderCryptoInfo(latest).CryptoTxHash == paymentCryptoInfoFromMetadata(metadata).CryptoTxHash {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("persist settled payment details: %w", err)
	}
	return nil
}
