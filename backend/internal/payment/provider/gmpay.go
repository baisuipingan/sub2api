package provider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

// GMPay (epusdt) provider constants.
const (
	gmpayName             = "GM Pay"
	gmpayHTTPTimeout      = 10 * time.Second
	gmpayMaxResponseSize  = 1 << 20 // 1MB
	gmpayMaxErrorSummary  = 256
	gmpayMaxOrderIDLength = 32
	gmpayMaxTradeIDLength = 128
	gmpayAmountTolerance  = 1e-9
	gmpayCallbackVersion  = "2"

	gmpayOrderStatusWaitPay      = 1
	gmpayOrderStatusPaid         = 2
	gmpayOrderStatusExpired      = 3
	gmpayOrderStatusWaitSelect   = 4
	gmpayOrderStatusConfirming   = 5
	gmpayOrderStatusManualReview = 6

	gmpayCreatePath      = "/payments/gmpay/v1/order/create-transaction"
	gmpayCheckStatusPath = "/pay/check-status/"
	gmpayCheckoutPath    = "/pay/checkout-counter-resp/"
	gmpayCashierPath     = "/cashier/"
)

// GMPay implements payment.Provider for GM Pay (epusdt).
//
// The provider creates a status-4 placeholder order so the payer can pick a
// token/network/OkPay channel in the GM Pay cashier. Because the placeholder
// has no concrete token/network, callbacks use callback_version=2 so that the
// payment network is included in the signed notification.
type GMPay struct {
	instanceID    string
	apiBase       string
	apiOrigin     string
	pid           string
	secretKey     string
	currency      string
	notifyURL     string
	returnURL     string
	cashierOrigin string
	httpClient    *http.Client
}

var (
	_ payment.Provider                 = (*GMPay)(nil)
	_ payment.NotificationConfirmer    = (*GMPay)(nil)
	_ payment.MerchantIdentityProvider = (*GMPay)(nil)
)

// NewGMPay creates a new GM Pay provider.
//
// Supported config keys:
//   - apiBase: required GM Pay server base URL (http/https, no userinfo/query/fragment)
//   - pid: required merchant PID
//   - secretKey: required HMAC-SHA256 merchant secret
//   - notifyUrl: required async callback URL (http/https)
//   - returnUrl: optional browser return URL (http/https)
//   - cashierOrigin: optional browser-facing origin used to build cashier URLs
//   - currency: optional fiat currency for orders: CNY (default) or USD
func NewGMPay(instanceID string, config map[string]string) (*GMPay, error) {
	apiBaseRaw := strings.TrimSpace(config["apiBase"])
	if apiBaseRaw == "" {
		return nil, fmt.Errorf("gmpay config missing required key: apiBase")
	}
	pid := strings.TrimSpace(config["pid"])
	if pid == "" {
		return nil, fmt.Errorf("gmpay config missing required key: pid")
	}
	secretKey := strings.TrimSpace(config["secretKey"])
	if secretKey == "" {
		return nil, fmt.Errorf("gmpay config missing required key: secretKey")
	}
	notifyURLRaw := strings.TrimSpace(config["notifyUrl"])
	if notifyURLRaw == "" {
		return nil, fmt.Errorf("gmpay config missing required key: notifyUrl")
	}
	currency, err := payment.NormalizeUSDTRechargeCurrency(config["currency"])
	if err != nil {
		return nil, fmt.Errorf("gmpay config currency: %w", err)
	}

	apiBase, err := gmpayParseAPIBase(apiBaseRaw)
	if err != nil {
		return nil, fmt.Errorf("gmpay config apiBase: %w", err)
	}
	apiOrigin, err := gmpayURLOrigin(apiBase)
	if err != nil {
		return nil, fmt.Errorf("gmpay config apiBase: %w", err)
	}
	notifyURL, err := gmpayParseHTTPURL(notifyURLRaw)
	if err != nil {
		return nil, fmt.Errorf("gmpay config notifyUrl: %w", err)
	}
	returnURL := ""
	if raw := strings.TrimSpace(config["returnUrl"]); raw != "" {
		returnURL, err = gmpayParseHTTPURL(raw)
		if err != nil {
			return nil, fmt.Errorf("gmpay config returnUrl: %w", err)
		}
	}
	cashierOrigin := ""
	if raw := strings.TrimSpace(config["cashierOrigin"]); raw != "" {
		cashierOrigin, err = gmpayParseOrigin(raw)
		if err != nil {
			return nil, fmt.Errorf("gmpay config cashierOrigin: %w", err)
		}
	}

	return &GMPay{
		instanceID:    instanceID,
		apiBase:       apiBase,
		apiOrigin:     apiOrigin,
		pid:           pid,
		secretKey:     secretKey,
		currency:      currency,
		notifyURL:     notifyURL,
		returnURL:     returnURL,
		cashierOrigin: cashierOrigin,
		httpClient: &http.Client{
			Timeout: gmpayHTTPTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (g *GMPay) Name() string        { return gmpayName }
func (g *GMPay) ProviderKey() string { return payment.TypeGMPay }
func (g *GMPay) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{payment.TypeUSDT}
}

func (g *GMPay) MerchantIdentityMetadata() map[string]string {
	if g == nil {
		return nil
	}
	pid := strings.TrimSpace(g.pid)
	if pid == "" {
		return nil
	}
	return map[string]string{"pid": pid}
}

// gmpayEnvelope is the unified GM Pay HTTP response envelope.
type gmpayEnvelope struct {
	StatusCode int             `json:"status_code"`
	Message    string          `json:"message"`
	Data       json.RawMessage `json:"data"`
	RequestID  string          `json:"request_id"`
}

type gmpayCreateData struct {
	TradeID        string      `json:"trade_id"`
	OrderID        string      `json:"order_id"`
	Amount         json.Number `json:"amount"`
	Currency       string      `json:"currency"`
	ActualAmount   json.Number `json:"actual_amount"`
	ReceiveAddress string      `json:"receive_address"`
	Token          string      `json:"token"`
	Status         int         `json:"status"`
	ExpirationTime int64       `json:"expiration_time"`
	PaymentURL     string      `json:"payment_url"`
}

type gmpayStatusData struct {
	TradeID string `json:"trade_id"`
	Status  int    `json:"status"`
}

type gmpayCheckoutData struct {
	TradeID        string      `json:"trade_id"`
	Amount         json.Number `json:"amount"`
	ActualAmount   json.Number `json:"actual_amount"`
	Token          string      `json:"token"`
	Currency       string      `json:"currency"`
	ReceiveAddress string      `json:"receive_address"`
	Network        string      `json:"network"`
	Status         int         `json:"status"`
	PaymentType    string      `json:"payment_type"`
	ExpirationTime int64       `json:"expiration_time"`
	RedirectURL    string      `json:"redirect_url"`
	PaymentURL     string      `json:"payment_url"`
}

type gmpayCheckoutInfo struct {
	Amount           float64
	ActualAmountText string
	Token            string
	Network          string
	ReceiveAddress   string
}

// CreatePayment creates a GM Pay placeholder order (status 4) and returns the
// browser cashier URL. token/network are intentionally omitted so the payer
// selects the network and token inside GM Pay's cashier.
func (g *GMPay) CreatePayment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	if paymentType := strings.TrimSpace(req.PaymentType); paymentType != "" && paymentType != payment.TypeUSDT {
		return nil, fmt.Errorf("gmpay create: unsupported payment type %q", paymentType)
	}
	orderID := strings.TrimSpace(req.OrderID)
	if orderID == "" {
		return nil, fmt.Errorf("gmpay create: order ID is required")
	}
	if utf8.RuneCountInString(orderID) > gmpayMaxOrderIDLength {
		return nil, fmt.Errorf("gmpay create: order ID exceeds %d characters", gmpayMaxOrderIDLength)
	}
	amountText := strings.TrimSpace(req.Amount)
	amount, err := decimal.NewFromString(amountText)
	if err != nil {
		return nil, fmt.Errorf("gmpay create: invalid amount")
	}
	if !amount.GreaterThan(decimal.NewFromFloat(0.01)) {
		return nil, fmt.Errorf("gmpay create: amount must be greater than 0.01")
	}

	returnURL := g.returnURL
	if raw := strings.TrimSpace(req.ReturnURL); raw != "" {
		validated, err := gmpayParseHTTPURL(raw)
		if err != nil {
			return nil, fmt.Errorf("gmpay create: invalid return URL")
		}
		returnURL = validated
	}

	params := map[string]string{
		"pid":              g.pid,
		"order_id":         orderID,
		"currency":         strings.ToLower(g.currency),
		"amount":           amountText,
		"notify_url":       g.notifyURL,
		"callback_version": gmpayCallbackVersion,
	}
	if returnURL != "" {
		params["redirect_url"] = returnURL
	}
	if subject := strings.TrimSpace(req.Subject); subject != "" {
		params["name"] = subject
	}
	params["signature"] = gmpaySignParams(params, g.secretKey)

	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	var data gmpayCreateData
	if err := g.doAPI(ctx, http.MethodPost, g.apiBase+gmpayCreatePath, form, &data); err != nil {
		return nil, fmt.Errorf("gmpay create: %w", err)
	}

	tradeID := strings.TrimSpace(data.TradeID)
	if err := gmpayValidateTradeID(tradeID); err != nil {
		return nil, fmt.Errorf("gmpay create: %w", err)
	}
	if strings.TrimSpace(data.OrderID) != orderID {
		return nil, fmt.Errorf("gmpay create: order_id mismatch: expected %s, got %s", orderID, strings.TrimSpace(data.OrderID))
	}
	if responseCurrency := strings.TrimSpace(data.Currency); responseCurrency != "" && !strings.EqualFold(responseCurrency, g.currency) {
		return nil, fmt.Errorf("gmpay create: currency mismatch: expected %s, got %s", g.currency, responseCurrency)
	}
	if data.Status != gmpayOrderStatusWaitPay && data.Status != gmpayOrderStatusWaitSelect {
		return nil, fmt.Errorf("gmpay create: unexpected order status %d", data.Status)
	}
	responseAmount, err := gmpayParseDecimal(data.Amount, "amount")
	if err != nil {
		return nil, fmt.Errorf("gmpay create: %w", err)
	}
	if !responseAmount.Equal(amount) {
		return nil, fmt.Errorf("gmpay create: amount mismatch: expected %s, got %s", amount.String(), responseAmount.String())
	}
	now := time.Now()
	expiresAt := time.Unix(data.ExpirationTime, 0)
	if data.ExpirationTime <= 0 || !expiresAt.After(now) || expiresAt.After(now.Add(24*time.Hour)) {
		return nil, fmt.Errorf("gmpay create: invalid expiration time")
	}

	payURL := g.cashierURL(tradeID, data.PaymentURL)
	if payURL == "" {
		return nil, fmt.Errorf("gmpay create: missing cashier URL")
	}
	return &payment.CreatePaymentResponse{
		TradeNo:   tradeID,
		PayURL:    payURL,
		Currency:  g.currency,
		ExpiresAt: expiresAt,
	}, nil
}

// cashierURL builds the browser-facing cashier URL for a trade.
func (g *GMPay) cashierURL(tradeID, returnedPaymentURL string) string {
	escapedTradeID := url.PathEscape(tradeID)
	if g.cashierOrigin != "" {
		return g.cashierOrigin + gmpayCashierPath + escapedTradeID
	}
	if returned, err := gmpayParseHTTPURL(strings.TrimSpace(returnedPaymentURL)); err == nil && returned != "" {
		return returned
	}
	if g.apiOrigin != "" {
		return g.apiOrigin + gmpayCashierPath + escapedTradeID
	}
	return ""
}

// QueryOrder queries the GM Pay order status. A paid order is additionally
// enriched from the cashier checkout response to recover fiat/crypto amounts.
func (g *GMPay) QueryOrder(ctx context.Context, tradeNo string) (*payment.QueryOrderResponse, error) {
	tradeID := strings.TrimSpace(tradeNo)
	if err := gmpayValidateTradeID(tradeID); err != nil {
		return nil, fmt.Errorf("gmpay query: %w", err)
	}
	status, err := g.fetchStatus(ctx, tradeID)
	if err != nil {
		return nil, fmt.Errorf("gmpay query: %w", err)
	}
	switch status.Status {
	case gmpayOrderStatusPaid:
		info, err := g.fetchCheckout(ctx, tradeID)
		if err != nil {
			return nil, fmt.Errorf("gmpay query: %w", err)
		}
		metadata := map[string]string{
			"pid":      g.pid,
			"trade_id": tradeID,
			"currency": g.currency,
		}
		if info.ActualAmountText != "" {
			metadata["crypto_amount"] = info.ActualAmountText
		}
		if info.Token != "" {
			metadata["crypto_currency"] = info.Token
		}
		if info.Network != "" {
			metadata["crypto_network"] = info.Network
		}
		if info.ReceiveAddress != "" {
			metadata["crypto_address"] = info.ReceiveAddress
		}
		return &payment.QueryOrderResponse{
			TradeNo:  tradeID,
			Status:   payment.ProviderStatusPaid,
			Amount:   info.Amount,
			Metadata: metadata,
		}, nil
	case gmpayOrderStatusWaitPay, gmpayOrderStatusWaitSelect,
		gmpayOrderStatusConfirming, gmpayOrderStatusManualReview:
		return &payment.QueryOrderResponse{
			TradeNo:  tradeID,
			Status:   payment.ProviderStatusPending,
			Metadata: map[string]string{"pid": g.pid, "trade_id": tradeID},
		}, nil
	case gmpayOrderStatusExpired:
		return &payment.QueryOrderResponse{
			TradeNo:  tradeID,
			Status:   payment.ProviderStatusFailed,
			Metadata: map[string]string{"pid": g.pid, "trade_id": tradeID},
		}, nil
	default:
		return nil, fmt.Errorf("gmpay query: unknown order status %d", status.Status)
	}
}

func (g *GMPay) fetchStatus(ctx context.Context, tradeID string) (*gmpayStatusData, error) {
	var data gmpayStatusData
	endpoint := g.apiBase + gmpayCheckStatusPath + url.PathEscape(tradeID)
	if err := g.doAPI(ctx, http.MethodGet, endpoint, nil, &data); err != nil {
		return nil, fmt.Errorf("check-status: %w", err)
	}
	data.TradeID = strings.TrimSpace(data.TradeID)
	if data.TradeID != tradeID {
		return nil, fmt.Errorf("check-status trade_id mismatch: expected %s, got %s", tradeID, data.TradeID)
	}
	return &data, nil
}

func (g *GMPay) fetchCheckout(ctx context.Context, tradeID string) (*gmpayCheckoutInfo, error) {
	var data gmpayCheckoutData
	endpoint := g.apiBase + gmpayCheckoutPath + url.PathEscape(tradeID)
	if err := g.doAPI(ctx, http.MethodGet, endpoint, nil, &data); err != nil {
		return nil, fmt.Errorf("checkout info: %w", err)
	}
	data.TradeID = strings.TrimSpace(data.TradeID)
	if data.TradeID != tradeID {
		return nil, fmt.Errorf("checkout info trade_id mismatch: expected %s, got %s", tradeID, data.TradeID)
	}
	if data.Status != gmpayOrderStatusPaid {
		return nil, fmt.Errorf("checkout info: expected paid status, got %d", data.Status)
	}
	if responseCurrency := strings.TrimSpace(data.Currency); !strings.EqualFold(responseCurrency, g.currency) {
		return nil, fmt.Errorf("checkout info currency mismatch: expected %s, got %s", g.currency, responseCurrency)
	}
	amount, err := gmpayParseDecimal(data.Amount, "amount")
	if err != nil {
		return nil, fmt.Errorf("checkout info: %w", err)
	}
	if !amount.IsPositive() {
		return nil, fmt.Errorf("checkout info: amount must be positive")
	}
	info := &gmpayCheckoutInfo{
		Amount:         amount.InexactFloat64(),
		Token:          strings.TrimSpace(data.Token),
		Network:        strings.TrimSpace(data.Network),
		ReceiveAddress: strings.TrimSpace(data.ReceiveAddress),
	}
	if actualRaw := strings.TrimSpace(data.ActualAmount.String()); actualRaw != "" {
		actual, err := decimal.NewFromString(actualRaw)
		if err != nil {
			return nil, fmt.Errorf("checkout info: invalid actual_amount")
		}
		if actual.IsPositive() {
			actualFloat := actual.InexactFloat64()
			if !math.IsNaN(actualFloat) && !math.IsInf(actualFloat, 0) {
				info.ActualAmountText = strconv.FormatFloat(actualFloat, 'f', -1, 64)
			}
		}
	}
	return info, nil
}

// VerifyNotification verifies a GMPay JSON callback. It returns (nil, nil) for
// valid notifications whose status is not "paid".
func (g *GMPay) VerifyNotification(_ context.Context, rawBody string, _ map[string]string) (*payment.PaymentNotification, error) {
	fields, err := gmpayDecodeJSONObject(rawBody)
	if err != nil {
		return nil, fmt.Errorf("gmpay webhook: %w", err)
	}
	signature, ok := fields["signature"].(string)
	if !ok || strings.TrimSpace(signature) == "" {
		return nil, fmt.Errorf("gmpay webhook missing signature")
	}
	canonical, err := gmpayCanonicalJSON(fields)
	if err != nil {
		return nil, fmt.Errorf("gmpay webhook: %w", err)
	}
	if !gmpayVerifyHMAC(canonical, signature, g.secretKey) {
		return nil, fmt.Errorf("gmpay webhook invalid signature")
	}

	pid, ok, err := gmpayJSONString(fields, "pid")
	if err != nil {
		return nil, fmt.Errorf("gmpay webhook: %w", err)
	}
	pid = strings.TrimSpace(pid)
	if !ok || pid == "" {
		return nil, fmt.Errorf("gmpay webhook: missing pid")
	}
	if pid != g.pid {
		return nil, fmt.Errorf("gmpay webhook: pid mismatch")
	}

	status, ok, err := gmpayJSONInt(fields, "status")
	if err != nil {
		return nil, fmt.Errorf("gmpay webhook: %w", err)
	}
	if !ok {
		return nil, fmt.Errorf("gmpay webhook: missing status")
	}
	// GMPay only calls back on successful payments; ignore any other status.
	if status != gmpayOrderStatusPaid {
		return nil, nil
	}

	tradeID, err := gmpayWebhookRequiredString(fields, "trade_id")
	if err != nil {
		return nil, err
	}
	orderID, err := gmpayWebhookRequiredString(fields, "order_id")
	if err != nil {
		return nil, err
	}
	amount, ok, err := gmpayJSONNumber(fields, "amount")
	if err != nil {
		return nil, fmt.Errorf("gmpay webhook: %w", err)
	}
	if !ok || amount <= 0 {
		return nil, fmt.Errorf("gmpay webhook: invalid amount")
	}
	actualAmount, ok, err := gmpayJSONNumber(fields, "actual_amount")
	if err != nil {
		return nil, fmt.Errorf("gmpay webhook: %w", err)
	}
	if !ok || actualAmount <= 0 {
		return nil, fmt.Errorf("gmpay webhook: invalid actual_amount")
	}
	token, err := gmpayWebhookRequiredString(fields, "token")
	if err != nil {
		return nil, err
	}
	blockTransactionID, err := gmpayWebhookRequiredString(fields, "block_transaction_id")
	if err != nil {
		return nil, err
	}
	network, err := gmpayWebhookOptionalString(fields, "network")
	if err != nil {
		return nil, err
	}
	receiveAddress, err := gmpayWebhookOptionalString(fields, "receive_address")
	if err != nil {
		return nil, err
	}

	metadata := map[string]string{
		"pid":             pid,
		"crypto_amount":   strconv.FormatFloat(actualAmount, 'f', -1, 64),
		"crypto_currency": token,
		"crypto_tx_hash":  blockTransactionID,
	}
	if network != "" {
		metadata["crypto_network"] = network
	}
	if receiveAddress != "" {
		metadata["crypto_address"] = receiveAddress
	}
	return &payment.PaymentNotification{
		TradeNo:  tradeID,
		OrderID:  orderID,
		Amount:   amount,
		Status:   payment.NotificationStatusSuccess,
		RawData:  rawBody,
		Metadata: metadata,
	}, nil
}

// ConfirmNotification re-checks a verified callback against the upstream order
// before fulfillment. It requires the upstream order to be paid and to match
// the notified trade_id and fiat amount, and refreshes on-chain metadata that
// older callbacks (without network) may not carry.
func (g *GMPay) ConfirmNotification(ctx context.Context, n *payment.PaymentNotification) error {
	if n == nil {
		return fmt.Errorf("gmpay confirm: nil notification")
	}
	if n.Status != payment.NotificationStatusSuccess {
		return nil
	}
	tradeID := strings.TrimSpace(n.TradeNo)
	if err := gmpayValidateTradeID(tradeID); err != nil {
		return fmt.Errorf("gmpay confirm: %w", err)
	}
	if math.IsNaN(n.Amount) || math.IsInf(n.Amount, 0) || n.Amount <= 0 {
		return fmt.Errorf("gmpay confirm: invalid notified amount")
	}
	status, err := g.fetchStatus(ctx, tradeID)
	if err != nil {
		return fmt.Errorf("gmpay confirm: %w", err)
	}
	if status.Status != gmpayOrderStatusPaid {
		return fmt.Errorf("gmpay confirm: upstream reports trade %s as not paid (status %d)", tradeID, status.Status)
	}
	info, err := g.fetchCheckout(ctx, tradeID)
	if err != nil {
		return fmt.Errorf("gmpay confirm: %w", err)
	}
	if math.Abs(info.Amount-n.Amount) > gmpayAmountTolerance {
		return fmt.Errorf(
			"gmpay confirm: amount mismatch: notified %s, upstream %s",
			strconv.FormatFloat(n.Amount, 'f', -1, 64),
			strconv.FormatFloat(info.Amount, 'f', -1, 64),
		)
	}

	if n.Metadata == nil {
		n.Metadata = make(map[string]string)
	}
	if g.pid != "" {
		n.Metadata["pid"] = g.pid
	}
	n.Metadata["currency"] = g.currency
	// A network switch can settle a child while checkout still shows the
	// original parent wallet. The signed notification identifies the payment.
	// Never combine a child's transaction hash with a different parent wallet.
	if n.Metadata["crypto_tx_hash"] == "" {
		n.Metadata["crypto_amount"] = info.ActualAmountText
		n.Metadata["crypto_currency"] = info.Token
		n.Metadata["crypto_network"] = info.Network
		n.Metadata["crypto_address"] = info.ReceiveAddress
	} else if n.Metadata["crypto_network"] == "" && info.ReceiveAddress != "" &&
		n.Metadata["crypto_address"] == info.ReceiveAddress && strings.EqualFold(info.Token, n.Metadata["crypto_currency"]) &&
		n.Metadata["crypto_amount"] == info.ActualAmountText {
		n.Metadata["crypto_network"] = info.Network
	}
	return nil
}

// Refund is not supported by GM Pay's merchant API.
func (g *GMPay) Refund(context.Context, payment.RefundRequest) (*payment.RefundResponse, error) {
	return nil, fmt.Errorf("gmpay does not support automatic refunds")
}

// doAPI performs a GM Pay API request and decodes the unified envelope.
func (g *GMPay) doAPI(ctx context.Context, method, endpoint string, form url.Values, out any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Accept", "application/json")

	client := g.httpClient
	if client == nil {
		client = &http.Client{
			Timeout: gmpayHTTPTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := gmpayReadBody(resp, gmpayMaxResponseSize)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return gmpayHTTPError(resp.StatusCode, raw)
	}
	var envelope gmpayEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	if envelope.StatusCode != http.StatusOK {
		if msg := gmpayErrorSummary(envelope.Message); msg != "" {
			return fmt.Errorf("API error (status_code %d): %s", envelope.StatusCode, msg)
		}
		return fmt.Errorf("API error (status_code %d)", envelope.StatusCode)
	}
	if out == nil {
		return nil
	}
	data := bytes.TrimSpace(envelope.Data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return fmt.Errorf("response missing data")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode response data: %w", err)
	}
	return nil
}

func gmpayReadBody(resp *http.Response, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return body, nil
}

func gmpayHTTPError(status int, raw []byte) error {
	var envelope gmpayEnvelope
	if err := json.Unmarshal(raw, &envelope); err == nil {
		msg := gmpayErrorSummary(envelope.Message)
		switch {
		case envelope.StatusCode != 0 && msg != "":
			return fmt.Errorf("API returned HTTP %d (status_code %d): %s", status, envelope.StatusCode, msg)
		case envelope.StatusCode != 0:
			return fmt.Errorf("API returned HTTP %d (status_code %d)", status, envelope.StatusCode)
		case msg != "":
			return fmt.Errorf("API returned HTTP %d: %s", status, msg)
		}
	}
	return fmt.Errorf("API returned HTTP %d", status)
}

func gmpayErrorSummary(message string) string {
	message = strings.Join(strings.Fields(message), " ")
	if message == "" {
		return ""
	}
	if utf8.RuneCountInString(message) > gmpayMaxErrorSummary {
		message = string([]rune(message)[:gmpayMaxErrorSummary]) + "..."
	}
	return message
}

// gmpayParseDecimal parses a JSON number string as a decimal.
func gmpayParseDecimal(num json.Number, field string) (decimal.Decimal, error) {
	raw := strings.TrimSpace(num.String())
	if raw == "" {
		return decimal.Decimal{}, fmt.Errorf("missing %s", field)
	}
	value, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Decimal{}, fmt.Errorf("invalid %s", field)
	}
	return value, nil
}

// gmpayValidateTradeID rejects empty or path-unsafe trade IDs. GM Pay trade
// IDs are base64url strings (or legacy numeric strings).
func gmpayValidateTradeID(tradeID string) error {
	if tradeID == "" {
		return fmt.Errorf("trade_id is required")
	}
	if len(tradeID) > gmpayMaxTradeIDLength {
		return fmt.Errorf("trade_id is too long")
	}
	if tradeID == "." || tradeID == ".." {
		return fmt.Errorf("trade_id is invalid")
	}
	for _, r := range tradeID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
		default:
			return fmt.Errorf("trade_id contains unsupported characters")
		}
	}
	return nil
}

// gmpayParseAPIBase validates and normalizes the GM Pay API base URL. Query,
// fragment and userinfo components are rejected.
func gmpayParseAPIBase(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" {
		return "", fmt.Errorf("invalid http(s) URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("invalid http(s) URL")
	}
	u.Scheme = scheme
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

// gmpayParseHTTPURL validates an http/https URL used for callbacks and browser
// redirects. Userinfo and fragments are rejected.
func gmpayParseHTTPURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("invalid http(s) URL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.User != nil ||
		u.Fragment != "" || u.RawFragment != "" {
		return "", fmt.Errorf("invalid http(s) URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("invalid http(s) URL")
	}
	u.Scheme = scheme
	return u.String(), nil
}

// gmpayParseOrigin validates an http/https origin (no path, query, fragment or
// userinfo) and normalizes it to scheme://host.
func gmpayParseOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" {
		return "", fmt.Errorf("invalid origin URL (expected scheme://host)")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("invalid origin URL (expected scheme://host)")
	}
	return scheme + "://" + u.Host, nil
}

func gmpayURLOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid http(s) URL")
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host, nil
}

// gmpayCanonicalParams builds the GMPay canonical parameter string: non-empty
// values only, signature excluded, sorted ascending.
func gmpayCanonicalParams(params map[string]string) string {
	pairs := make([]string, 0, len(params))
	for key, value := range params {
		if key == "signature" || value == "" {
			continue
		}
		pairs = append(pairs, key+"="+value)
	}
	sort.Strings(pairs)
	return strings.Join(pairs, "&")
}

func gmpaySignParams(params map[string]string, secretKey string) string {
	return gmpayHMAC(gmpayCanonicalParams(params), secretKey)
}

func gmpayHMAC(payload, secretKey string) string {
	mac := hmac.New(sha256.New, []byte(secretKey))
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func gmpayVerifyHMAC(payload, signature, secretKey string) bool {
	return hmac.Equal([]byte(gmpayHMAC(payload, secretKey)), []byte(signature))
}

// gmpayCanonicalJSON builds the canonical parameter string from a decoded JSON
// callback object, matching epusdt's util/sign.MapToParams: non-empty values only,
// signature excluded, numbers formatted with strconv.FormatFloat(f,'f',-1,64),
// keys sorted.
func gmpayCanonicalJSON(fields map[string]any) (string, error) {
	pairs := make([]string, 0, len(fields))
	for key, raw := range fields {
		if key == "signature" || raw == nil {
			continue
		}
		formatted, err := gmpayCanonicalJSONValue(raw)
		if err != nil {
			return "", fmt.Errorf("unsupported webhook field %s", key)
		}
		if formatted == "" {
			continue
		}
		pairs = append(pairs, key+"="+formatted)
	}
	sort.Strings(pairs)
	return strings.Join(pairs, "&"), nil
}

func gmpayCanonicalJSONValue(raw any) (string, error) {
	switch v := raw.(type) {
	case string:
		return v, nil
	case json.Number:
		f, err := strconv.ParseFloat(v.String(), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", fmt.Errorf("invalid number")
		}
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", fmt.Errorf("invalid number")
		}
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return "", fmt.Errorf("invalid number")
		}
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	default:
		return "", fmt.Errorf("unsupported type")
	}
}

func gmpayDecodeJSONObject(rawBody string) (map[string]any, error) {
	if strings.TrimSpace(rawBody) == "" {
		return nil, fmt.Errorf("empty body")
	}
	dec := json.NewDecoder(strings.NewReader(rawBody))
	dec.UseNumber()
	var fields map[string]any
	if err := dec.Decode(&fields); err != nil {
		return nil, fmt.Errorf("invalid JSON")
	}
	if fields == nil {
		return nil, fmt.Errorf("invalid JSON object")
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("invalid trailing JSON")
	}
	return fields, nil
}

func gmpayJSONString(fields map[string]any, key string) (string, bool, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return "", false, nil
	}
	value, ok := raw.(string)
	if !ok {
		return "", false, fmt.Errorf("%s must be a string", key)
	}
	return value, true, nil
}

func gmpayJSONNumber(fields map[string]any, key string) (float64, bool, error) {
	raw, ok := fields[key]
	if !ok || raw == nil {
		return 0, false, nil
	}
	switch v := raw.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(v.String(), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false, fmt.Errorf("%s must be a number", key)
		}
		return f, true, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false, fmt.Errorf("%s must be a number", key)
		}
		return v, true, nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false, fmt.Errorf("%s must be a number", key)
		}
		return f, true, nil
	default:
		return 0, false, fmt.Errorf("%s must be a number", key)
	}
}

func gmpayJSONInt(fields map[string]any, key string) (int, bool, error) {
	f, ok, err := gmpayJSONNumber(fields, key)
	if err != nil || !ok {
		return 0, ok, err
	}
	if math.Trunc(f) != f || f < math.MinInt32 || f > math.MaxInt32 {
		return 0, false, fmt.Errorf("%s must be an integer", key)
	}
	return int(f), true, nil
}

func gmpayWebhookRequiredString(fields map[string]any, key string) (string, error) {
	value, ok, err := gmpayJSONString(fields, key)
	if err != nil {
		return "", fmt.Errorf("gmpay webhook: %w", err)
	}
	value = strings.TrimSpace(value)
	if !ok || value == "" {
		return "", fmt.Errorf("gmpay webhook: missing %s", key)
	}
	return value, nil
}

func gmpayWebhookOptionalString(fields map[string]any, key string) (string, error) {
	value, ok, err := gmpayJSONString(fields, key)
	if err != nil {
		return "", fmt.Errorf("gmpay webhook: %w", err)
	}
	if !ok {
		return "", nil
	}
	return strings.TrimSpace(value), nil
}
