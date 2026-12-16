package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

const (
	gmpayTestPID       = "1000"
	gmpayTestSecret    = "epusdt_secret_key"
	gmpayTestOrderID   = "ORD202605230001"
	gmpayTestTradeID   = "20260523171652123456001"
	gmpayTestNotifyURL = "https://merchant.example/notify"
	gmpayTestReturnURL = "https://merchant.example/return"
)

const gmpayOfficialNotifyBody = `{
  "pid": "1000",
  "trade_id": "20260523171652123456001",
  "order_id": "ORD202605230001",
  "amount": 100,
  "actual_amount": 14.29,
  "receive_address": "TTestTronAddress001",
  "token": "USDT",
  "block_transaction_id": "0xabc123...",
  "signature": "498975a97bc34563bdb14df53fc18054645df9684d6c67d9b9dd90ec62be1018",
  "status": 2
}`

func newGMPayTestProvider(t *testing.T, apiBase string, overrides map[string]string) *GMPay {
	t.Helper()
	config := map[string]string{
		"apiBase":   apiBase,
		"pid":       gmpayTestPID,
		"secretKey": gmpayTestSecret,
		"notifyUrl": gmpayTestNotifyURL,
	}
	for key, value := range overrides {
		config[key] = value
	}
	provider, err := NewGMPay("test-instance", config)
	require.NoError(t, err)
	return provider
}

func gmpayTestCreateRequest() payment.CreatePaymentRequest {
	return payment.CreatePaymentRequest{
		OrderID:     gmpayTestOrderID,
		Amount:      "100.00",
		PaymentType: payment.TypeUSDT,
		Subject:     "VIP",
		ReturnURL:   gmpayTestReturnURL,
	}
}

func gmpaySuccessEnvelope(data any) map[string]any {
	return map[string]any{
		"status_code": 200,
		"message":     "success",
		"data":        data,
	}
}

func writeGMPayJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeGMPayRawJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func gmpayCreateResponseData(mutate func(map[string]any)) map[string]any {
	data := map[string]any{
		"trade_id":        gmpayTestTradeID,
		"order_id":        gmpayTestOrderID,
		"amount":          100,
		"currency":        "CNY",
		"actual_amount":   0,
		"receive_address": "",
		"token":           "",
		"status":          4,
		"expiration_time": time.Now().Add(10 * time.Minute).Unix(),
		"payment_url":     "https://cashier.example/pay/checkout-counter/" + gmpayTestTradeID,
	}
	if mutate != nil {
		mutate(data)
	}
	return data
}

func gmpayPaidCheckoutData(mutate func(map[string]any)) map[string]any {
	data := map[string]any{
		"trade_id":        gmpayTestTradeID,
		"amount":          100,
		"actual_amount":   14.29,
		"token":           "USDT",
		"currency":        "CNY",
		"receive_address": "TTestTronAddress001",
		"network":         "tron",
		"status":          2,
		"payment_type":    "gmpay",
		"expiration_time": 1779530812000,
		"redirect_url":    gmpayTestReturnURL,
		"payment_url":     "",
		"created_at":      1779530212000,
		"is_selected":     true,
	}
	if mutate != nil {
		mutate(data)
	}
	return data
}

func gmpayTestNotifyFields() map[string]any {
	return map[string]any{
		"pid":                  gmpayTestPID,
		"trade_id":             gmpayTestTradeID,
		"order_id":             gmpayTestOrderID,
		"amount":               100,
		"actual_amount":        14.29,
		"receive_address":      "TTestTronAddress001",
		"token":                "USDT",
		"block_transaction_id": "0xabc123...",
		"status":               2,
	}
}

// gmpayTestSignedNotify builds a callback body signed with the production
// canonical helper. The official vector tests below anchor that helper to the
// documented epusdt signature.
func gmpayTestSignedNotify(t *testing.T, fields map[string]any, secret string) string {
	t.Helper()
	stringFields := make(map[string]string, len(fields))
	for key, value := range fields {
		switch v := value.(type) {
		case string:
			stringFields[key] = v
		case int:
			stringFields[key] = strconv.Itoa(v)
		case float64:
			stringFields[key] = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			t.Fatalf("unsupported test callback field %s: %T", key, value)
		}
	}
	payload := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		payload[key] = value
	}
	payload["signature"] = gmpaySignParams(stringFields, secret)
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	return string(raw)
}

type gmpayCreateCapture struct {
	Method      string
	Path        string
	ContentType string
	Form        url.Values
}

func newGMPayCreateServer(t *testing.T, status int, payload any) (*httptest.Server, <-chan gmpayCreateCapture) {
	t.Helper()
	captures := make(chan gmpayCreateCapture, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		captures <- gmpayCreateCapture{
			Method:      r.Method,
			Path:        r.URL.Path,
			ContentType: r.Header.Get("Content-Type"),
			Form:        r.PostForm,
		}
		if raw, ok := payload.(string); ok {
			writeGMPayRawJSON(w, status, raw)
			return
		}
		writeGMPayJSON(w, status, payload)
	}))
	t.Cleanup(server.Close)
	return server, captures
}

func receiveGMPayCreateCapture(t *testing.T, captures <-chan gmpayCreateCapture) gmpayCreateCapture {
	t.Helper()
	select {
	case capture := <-captures:
		return capture
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for GM Pay create request")
		return gmpayCreateCapture{}
	}
}

// gmpayRouteServer records every requested path so tests can assert which
// upstream endpoints were called.
func gmpayRouteServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, <-chan string) {
	t.Helper()
	paths := make(chan string, 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return server, paths
}

func gmpayDrainPaths(paths <-chan string) []string {
	var result []string
	for {
		select {
		case path := <-paths:
			result = append(result, path)
		default:
			return result
		}
	}
}

func TestGMPayOfficialRequestSignatureVector(t *testing.T) {
	params := map[string]string{
		"pid":          "1000",
		"order_id":     "ORD202605230001",
		"currency":     "cny",
		"token":        "usdt",
		"network":      "tron",
		"amount":       "100",
		"notify_url":   "https://merchant.example/notify",
		"redirect_url": "https://merchant.example/return",
		"name":         "VIP",
	}

	require.Equal(t,
		"amount=100&currency=cny&name=VIP&network=tron&notify_url=https://merchant.example/notify&order_id=ORD202605230001&pid=1000&redirect_url=https://merchant.example/return&token=usdt",
		gmpayCanonicalParams(params),
	)
	require.Equal(t,
		"6f874b1919d95081835e2809b620e354a5866f5a6dbb2e432d1627f1eb10059d",
		gmpaySignParams(params, "epusdt_secret_key"),
	)

	// signature and empty values must not participate in the canonical string.
	withNoise := map[string]string{}
	for key, value := range params {
		withNoise[key] = value
	}
	withNoise["signature"] = "ignored"
	withNoise["empty"] = ""
	require.Equal(t,
		"6f874b1919d95081835e2809b620e354a5866f5a6dbb2e432d1627f1eb10059d",
		gmpaySignParams(withNoise, "epusdt_secret_key"),
	)
}

func TestGMPayOfficialCallbackSignatureVector(t *testing.T) {
	provider := newGMPayTestProvider(t, "https://pay.example.com", nil)

	fields, err := gmpayDecodeJSONObject(gmpayOfficialNotifyBody)
	require.NoError(t, err)
	canonical, err := gmpayCanonicalJSON(fields)
	require.NoError(t, err)
	require.Equal(t,
		"actual_amount=14.29&amount=100&block_transaction_id=0xabc123...&order_id=ORD202605230001&pid=1000&receive_address=TTestTronAddress001&status=2&token=USDT&trade_id=20260523171652123456001",
		canonical,
	)

	notification, err := provider.VerifyNotification(context.Background(), gmpayOfficialNotifyBody, nil)
	require.NoError(t, err)
	require.NotNil(t, notification)
	require.Equal(t, gmpayTestTradeID, notification.TradeNo)
	require.Equal(t, gmpayTestOrderID, notification.OrderID)
	require.Equal(t, 100.0, notification.Amount)
	require.Equal(t, payment.NotificationStatusSuccess, notification.Status)
	require.Equal(t, gmpayOfficialNotifyBody, notification.RawData)
	require.Equal(t, map[string]string{
		"pid":             "1000",
		"crypto_amount":   "14.29",
		"crypto_currency": "USDT",
		"crypto_address":  "TTestTronAddress001",
		"crypto_tx_hash":  "0xabc123...",
	}, notification.Metadata)

	// epusdt canonicalizes JSON numbers as float64, so 100.0/14.290/2.0 must
	// produce the same signature as 100/14.29/2.
	normalizedNumbers := `{
	  "pid": "1000",
	  "trade_id": "20260523171652123456001",
	  "order_id": "ORD202605230001",
	  "amount": 100.0,
	  "actual_amount": 14.290,
	  "receive_address": "TTestTronAddress001",
	  "token": "USDT",
	  "block_transaction_id": "0xabc123...",
	  "signature": "498975a97bc34563bdb14df53fc18054645df9684d6c67d9b9dd90ec62be1018",
	  "status": 2.0
	}`
	notification, err = provider.VerifyNotification(context.Background(), normalizedNumbers, nil)
	require.NoError(t, err)
	require.NotNil(t, notification)
	require.Equal(t, "14.29", notification.Metadata["crypto_amount"])
	require.Equal(t, 100.0, notification.Amount)

	// callback_version=2 adds a signed network field.
	v2Fields := gmpayTestNotifyFields()
	v2Fields["network"] = "tron"
	v2Body := gmpayTestSignedNotify(t, v2Fields, gmpayTestSecret)
	notification, err = provider.VerifyNotification(context.Background(), v2Body, nil)
	require.NoError(t, err)
	require.NotNil(t, notification)
	require.Equal(t, "tron", notification.Metadata["crypto_network"])

	tamperedNetwork := strings.Replace(v2Body, `"network":"tron"`, `"network":"solana"`, 1)
	_, err = provider.VerifyNotification(context.Background(), tamperedNetwork, nil)
	require.ErrorContains(t, err, "invalid signature")
}

func TestGMPayVerifyNotificationRejectsInvalidSignaturesAndPIDs(t *testing.T) {
	provider := newGMPayTestProvider(t, "https://pay.example.com", nil)
	ctx := context.Background()

	tamperedAmount := strings.Replace(gmpayOfficialNotifyBody, `"amount": 100`, `"amount": 100.01`, 1)
	_, err := provider.VerifyNotification(ctx, tamperedAmount, nil)
	require.ErrorContains(t, err, "invalid signature")
	require.NotContains(t, err.Error(), gmpayTestSecret)

	wrongKeyProvider := newGMPayTestProvider(t, "https://pay.example.com", map[string]string{
		"secretKey": "another_secret",
	})
	_, err = wrongKeyProvider.VerifyNotification(ctx, gmpayOfficialNotifyBody, nil)
	require.ErrorContains(t, err, "invalid signature")
	require.NotContains(t, err.Error(), "another_secret")

	// Valid signature but for another merchant PID.
	otherPIDProvider := newGMPayTestProvider(t, "https://pay.example.com", map[string]string{
		"pid": "2000",
	})
	_, err = otherPIDProvider.VerifyNotification(ctx, gmpayOfficialNotifyBody, nil)
	require.ErrorContains(t, err, "pid mismatch")

	missingSignature := strings.Replace(gmpayOfficialNotifyBody,
		`"signature": "498975a97bc34563bdb14df53fc18054645df9684d6c67d9b9dd90ec62be1018",`, "", 1)
	_, err = provider.VerifyNotification(ctx, missingSignature, nil)
	require.ErrorContains(t, err, "missing signature")

	nonStringSignature := `{"pid":"1000","status":2,"signature":123}`
	_, err = provider.VerifyNotification(ctx, nonStringSignature, nil)
	require.ErrorContains(t, err, "missing signature")
}

func TestGMPayVerifyNotificationIgnoresNonPaidStatus(t *testing.T) {
	provider := newGMPayTestProvider(t, "https://pay.example.com", nil)
	ctx := context.Background()

	for _, status := range []int{1, 3} {
		fields := gmpayTestNotifyFields()
		fields["status"] = status
		body := gmpayTestSignedNotify(t, fields, gmpayTestSecret)
		notification, err := provider.VerifyNotification(ctx, body, nil)
		require.NoError(t, err)
		require.Nil(t, notification)
	}

	// A non-paid notification is ignored even when optional paid fields are absent.
	ignored := map[string]any{
		"pid":    gmpayTestPID,
		"status": 1,
	}
	body := gmpayTestSignedNotify(t, ignored, gmpayTestSecret)
	notification, err := provider.VerifyNotification(ctx, body, nil)
	require.NoError(t, err)
	require.Nil(t, notification)

	missingStatus := gmpayTestNotifyFields()
	delete(missingStatus, "status")
	body = gmpayTestSignedNotify(t, missingStatus, gmpayTestSecret)
	_, err = provider.VerifyNotification(ctx, body, nil)
	require.ErrorContains(t, err, "missing status")

	invalidStatus := gmpayTestNotifyFields()
	invalidStatus["status"] = "paid"
	body = gmpayTestSignedNotify(t, invalidStatus, gmpayTestSecret)
	_, err = provider.VerifyNotification(ctx, body, nil)
	require.ErrorContains(t, err, "status must be a number")

	fractionalStatus := gmpayTestNotifyFields()
	fractionalStatus["status"] = 2.5
	body = gmpayTestSignedNotify(t, fractionalStatus, gmpayTestSecret)
	_, err = provider.VerifyNotification(ctx, body, nil)
	require.ErrorContains(t, err, "status must be an integer")
}

func TestGMPayVerifyNotificationRequiredFields(t *testing.T) {
	provider := newGMPayTestProvider(t, "https://pay.example.com", nil)
	ctx := context.Background()

	tests := []struct {
		name    string
		mutate  func(map[string]any)
		wantErr string
	}{
		{name: "missing pid", mutate: func(f map[string]any) { delete(f, "pid") }, wantErr: "missing pid"},
		{name: "empty trade_id", mutate: func(f map[string]any) { f["trade_id"] = "  " }, wantErr: "missing trade_id"},
		{name: "missing trade_id", mutate: func(f map[string]any) { delete(f, "trade_id") }, wantErr: "missing trade_id"},
		{name: "missing order_id", mutate: func(f map[string]any) { delete(f, "order_id") }, wantErr: "missing order_id"},
		{name: "missing amount", mutate: func(f map[string]any) { delete(f, "amount") }, wantErr: "invalid amount"},
		{name: "zero amount", mutate: func(f map[string]any) { f["amount"] = 0 }, wantErr: "invalid amount"},
		{name: "negative amount", mutate: func(f map[string]any) { f["amount"] = -1 }, wantErr: "invalid amount"},
		{name: "missing actual_amount", mutate: func(f map[string]any) { delete(f, "actual_amount") }, wantErr: "invalid actual_amount"},
		{name: "zero actual_amount", mutate: func(f map[string]any) { f["actual_amount"] = 0 }, wantErr: "invalid actual_amount"},
		{name: "missing token", mutate: func(f map[string]any) { delete(f, "token") }, wantErr: "missing token"},
		{name: "empty token", mutate: func(f map[string]any) { f["token"] = "" }, wantErr: "missing token"},
		{name: "missing block_transaction_id", mutate: func(f map[string]any) { delete(f, "block_transaction_id") }, wantErr: "missing block_transaction_id"},
		{name: "non-string token", mutate: func(f map[string]any) { f["token"] = 5 }, wantErr: "token must be a string"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fields := gmpayTestNotifyFields()
			tc.mutate(fields)
			body := gmpayTestSignedNotify(t, fields, gmpayTestSecret)
			notification, err := provider.VerifyNotification(ctx, body, nil)
			require.Nil(t, notification)
			require.ErrorContains(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), gmpayTestSecret)
		})
	}
}

func TestGMPayVerifyNotificationRejectsMalformedBodies(t *testing.T) {
	provider := newGMPayTestProvider(t, "https://pay.example.com", nil)
	ctx := context.Background()

	tests := []struct {
		name    string
		body    string
		wantErr string
	}{
		{name: "empty body", body: "", wantErr: "empty body"},
		{name: "invalid JSON", body: "not-json", wantErr: "invalid JSON"},
		{name: "JSON array", body: `[1,2,3]`, wantErr: "invalid JSON"},
		{name: "JSON null", body: `null`, wantErr: "invalid JSON object"},
		{name: "trailing JSON", body: gmpayOfficialNotifyBody + `{}`, wantErr: "invalid trailing JSON"},
		{name: "boolean field", body: `{"pid":"1000","extra":true,"signature":"deadbeef"}`, wantErr: "unsupported webhook field"},
		{name: "object field", body: `{"pid":"1000","extra":{"a":1},"signature":"deadbeef"}`, wantErr: "unsupported webhook field"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			notification, err := provider.VerifyNotification(ctx, tc.body, nil)
			require.Nil(t, notification)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestGMPayConfigValidation(t *testing.T) {
	validConfig := func() map[string]string {
		return map[string]string{
			"apiBase":       "https://pay.example.com",
			"pid":           gmpayTestPID,
			"secretKey":     gmpayTestSecret,
			"notifyUrl":     gmpayTestNotifyURL,
			"returnUrl":     gmpayTestReturnURL,
			"cashierOrigin": "https://cashier.example",
		}
	}

	t.Run("valid config is normalized", func(t *testing.T) {
		config := validConfig()
		config["apiBase"] = "  https://pay.example.com/base/  "
		config["pid"] = " 1000 "
		config["secretKey"] = " epusdt_secret_key "
		config["cashierOrigin"] = "https://cashier.example/"
		provider, err := NewGMPay("inst-1", config)
		require.NoError(t, err)
		require.Equal(t, "inst-1", provider.instanceID)
		require.Equal(t, "https://pay.example.com/base", provider.apiBase)
		require.Equal(t, "https://pay.example.com", provider.apiOrigin)
		require.Equal(t, gmpayTestPID, provider.pid)
		require.Equal(t, gmpayTestSecret, provider.secretKey)
		require.Equal(t, gmpayTestNotifyURL, provider.notifyURL)
		require.Equal(t, gmpayTestReturnURL, provider.returnURL)
		require.Equal(t, "https://cashier.example", provider.cashierOrigin)
		require.Positive(t, provider.httpClient.Timeout)
		require.LessOrEqual(t, provider.httpClient.Timeout, 15*time.Second)
		req, err := http.NewRequest(http.MethodGet, "https://pay.example.com", nil)
		require.NoError(t, err)
		require.ErrorIs(t, provider.httpClient.CheckRedirect(req, nil), http.ErrUseLastResponse)
	})

	t.Run("valid minimal config with http URLs", func(t *testing.T) {
		provider, err := NewGMPay("inst-2", map[string]string{
			"apiBase":   "http://127.0.0.1:8000",
			"pid":       "1000",
			"secretKey": "secret",
			"notifyUrl": "http://merchant.example/notify",
		})
		require.NoError(t, err)
		require.Equal(t, "http://127.0.0.1:8000", provider.apiBase)
		require.Equal(t, "http://127.0.0.1:8000", provider.apiOrigin)
		require.Empty(t, provider.returnURL)
		require.Empty(t, provider.cashierOrigin)
	})

	tests := []struct {
		name    string
		mutate  func(map[string]string)
		wantErr string
	}{
		{name: "missing apiBase", mutate: func(c map[string]string) { delete(c, "apiBase") }, wantErr: "apiBase"},
		{name: "blank apiBase", mutate: func(c map[string]string) { c["apiBase"] = "   " }, wantErr: "apiBase"},
		{name: "apiBase ftp scheme", mutate: func(c map[string]string) { c["apiBase"] = "ftp://pay.example.com" }, wantErr: "apiBase"},
		{name: "apiBase userinfo", mutate: func(c map[string]string) { c["apiBase"] = "https://user:pass@pay.example.com" }, wantErr: "apiBase"},
		{name: "apiBase query", mutate: func(c map[string]string) { c["apiBase"] = "https://pay.example.com?token=1" }, wantErr: "apiBase"},
		{name: "apiBase fragment", mutate: func(c map[string]string) { c["apiBase"] = "https://pay.example.com#frag" }, wantErr: "apiBase"},
		{name: "apiBase missing host", mutate: func(c map[string]string) { c["apiBase"] = "https://" }, wantErr: "apiBase"},
		{name: "apiBase relative", mutate: func(c map[string]string) { c["apiBase"] = "pay.example.com" }, wantErr: "apiBase"},
		{name: "missing pid", mutate: func(c map[string]string) { delete(c, "pid") }, wantErr: "pid"},
		{name: "blank pid", mutate: func(c map[string]string) { c["pid"] = "  " }, wantErr: "pid"},
		{name: "missing secretKey", mutate: func(c map[string]string) { delete(c, "secretKey") }, wantErr: "secretKey"},
		{name: "blank secretKey", mutate: func(c map[string]string) { c["secretKey"] = "  " }, wantErr: "secretKey"},
		{name: "missing notifyUrl", mutate: func(c map[string]string) { delete(c, "notifyUrl") }, wantErr: "notifyUrl"},
		{name: "notifyUrl ftp scheme", mutate: func(c map[string]string) { c["notifyUrl"] = "ftp://merchant.example/notify" }, wantErr: "notifyUrl"},
		{name: "notifyUrl userinfo", mutate: func(c map[string]string) { c["notifyUrl"] = "https://user:pass@merchant.example/notify" }, wantErr: "notifyUrl"},
		{name: "notifyUrl fragment", mutate: func(c map[string]string) { c["notifyUrl"] = "https://merchant.example/notify#frag" }, wantErr: "notifyUrl"},
		{name: "returnUrl javascript scheme", mutate: func(c map[string]string) { c["returnUrl"] = "javascript:alert(1)" }, wantErr: "returnUrl"},
		{name: "returnUrl userinfo", mutate: func(c map[string]string) { c["returnUrl"] = "https://user:pass@merchant.example/return" }, wantErr: "returnUrl"},
		{name: "returnUrl fragment", mutate: func(c map[string]string) { c["returnUrl"] = "https://merchant.example/return#frag" }, wantErr: "returnUrl"},
		{name: "cashierOrigin with path", mutate: func(c map[string]string) { c["cashierOrigin"] = "https://cashier.example/pay" }, wantErr: "cashierOrigin"},
		{name: "cashierOrigin with query", mutate: func(c map[string]string) { c["cashierOrigin"] = "https://cashier.example?x=1" }, wantErr: "cashierOrigin"},
		{name: "cashierOrigin with fragment", mutate: func(c map[string]string) { c["cashierOrigin"] = "https://cashier.example#frag" }, wantErr: "cashierOrigin"},
		{name: "cashierOrigin userinfo", mutate: func(c map[string]string) { c["cashierOrigin"] = "https://user:pass@cashier.example" }, wantErr: "cashierOrigin"},
		{name: "cashierOrigin protocol relative", mutate: func(c map[string]string) { c["cashierOrigin"] = "//cashier.example" }, wantErr: "cashierOrigin"},
		{name: "cashierOrigin ftp scheme", mutate: func(c map[string]string) { c["cashierOrigin"] = "ftp://cashier.example" }, wantErr: "cashierOrigin"},
		{name: "currency unsupported", mutate: func(c map[string]string) { c["currency"] = "EUR" }, wantErr: "currency"},
		{name: "currency invalid", mutate: func(c map[string]string) { c["currency"] = "US" }, wantErr: "currency"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			config := validConfig()
			tc.mutate(config)
			provider, err := NewGMPay("inst", config)
			require.Nil(t, provider)
			require.ErrorContains(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), gmpayTestSecret)
		})
	}
}

func TestGMPayProviderMetadataAndRefund(t *testing.T) {
	provider := newGMPayTestProvider(t, "https://pay.example.com", nil)
	require.Equal(t, "GM Pay", provider.Name())
	require.Equal(t, payment.TypeGMPay, provider.ProviderKey())
	require.Equal(t, []payment.PaymentType{payment.TypeUSDT}, provider.SupportedTypes())
	require.Equal(t, map[string]string{"pid": gmpayTestPID}, provider.MerchantIdentityMetadata())
	require.Nil(t, (*GMPay)(nil).MerchantIdentityMetadata())

	response, err := provider.Refund(context.Background(), payment.RefundRequest{
		TradeNo: gmpayTestTradeID,
		OrderID: gmpayTestOrderID,
		Amount:  "100.00",
	})
	require.Nil(t, response)
	require.ErrorContains(t, err, "not support")
	require.ErrorContains(t, err, "refund")
}

func TestGMPayCreatePaymentPlaceholderOrder(t *testing.T) {
	expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	server, captures := newGMPayCreateServer(t, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
		data["status"] = 4
		data["expiration_time"] = expiresAt.Unix()
		data["payment_url"] = "https://cashier.example/pay/checkout-counter/" + gmpayTestTradeID
	})))
	provider := newGMPayTestProvider(t, server.URL, nil)

	response, err := provider.CreatePayment(context.Background(), gmpayTestCreateRequest())
	require.NoError(t, err)
	require.NotNil(t, response)
	require.Equal(t, gmpayTestTradeID, response.TradeNo)
	require.Equal(t, "https://cashier.example/pay/checkout-counter/"+gmpayTestTradeID, response.PayURL)
	require.Equal(t, payment.DefaultPaymentCurrency, response.Currency)
	require.Equal(t, expiresAt.Unix(), response.ExpiresAt.Unix())
	require.True(t, response.ExpiresAt.Equal(time.Unix(expiresAt.Unix(), 0)))

	capture := receiveGMPayCreateCapture(t, captures)
	require.Equal(t, http.MethodPost, capture.Method)
	require.Equal(t, "/payments/gmpay/v1/order/create-transaction", capture.Path)
	require.Contains(t, capture.ContentType, "application/x-www-form-urlencoded")

	form := capture.Form
	require.Equal(t, gmpayTestPID, form.Get("pid"))
	require.Equal(t, gmpayTestOrderID, form.Get("order_id"))
	require.Equal(t, "cny", form.Get("currency"))
	require.Equal(t, "100.00", form.Get("amount"))
	require.Equal(t, gmpayTestNotifyURL, form.Get("notify_url"))
	require.Equal(t, gmpayTestReturnURL, form.Get("redirect_url"))
	require.Equal(t, "VIP", form.Get("name"))
	require.Equal(t, "2", form.Get("callback_version"))
	signature := form.Get("signature")
	require.Len(t, signature, 64)

	for _, omitted := range []string{"token", "network", "payment_type"} {
		_, present := form[omitted]
		require.False(t, present, "%s must be omitted for a placeholder order", omitted)
	}

	signedParams := make(map[string]string, len(form))
	for key, values := range form {
		if key == "signature" || len(values) == 0 {
			continue
		}
		signedParams[key] = values[0]
	}
	require.Equal(t, gmpaySignParams(signedParams, gmpayTestSecret), signature)
}

func TestGMPayCreatePaymentUSDCurrency(t *testing.T) {
	expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	server, captures := newGMPayCreateServer(t, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
		data["status"] = 4
		data["currency"] = "USD"
		data["expiration_time"] = expiresAt.Unix()
		data["payment_url"] = "https://cashier.example/pay/checkout-counter/" + gmpayTestTradeID
	})))
	provider := newGMPayTestProvider(t, server.URL, map[string]string{"currency": "usd"})

	response, err := provider.CreatePayment(context.Background(), gmpayTestCreateRequest())
	require.NoError(t, err)
	require.Equal(t, "USD", response.Currency)

	capture := receiveGMPayCreateCapture(t, captures)
	require.Equal(t, "usd", capture.Form.Get("currency"))
	signedParams := make(map[string]string, len(capture.Form))
	for key, values := range capture.Form {
		if key == "signature" || len(values) == 0 {
			continue
		}
		signedParams[key] = values[0]
	}
	require.Equal(t, gmpaySignParams(signedParams, gmpayTestSecret), capture.Form.Get("signature"))
}

func TestGMPayCreatePaymentRejectsCurrencyMismatch(t *testing.T) {
	expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	server, _ := newGMPayCreateServer(t, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
		data["currency"] = "CNY"
		data["expiration_time"] = expiresAt.Unix()
		data["payment_url"] = "https://cashier.example/pay/checkout-counter/" + gmpayTestTradeID
	})))
	provider := newGMPayTestProvider(t, server.URL, map[string]string{"currency": "USD"})

	response, err := provider.CreatePayment(context.Background(), gmpayTestCreateRequest())
	require.Nil(t, response)
	require.ErrorContains(t, err, "currency mismatch")
}

func TestGMPayCreatePaymentAcceptsWaitingStatuses(t *testing.T) {
	for _, status := range []int{gmpayOrderStatusWaitPay, gmpayOrderStatusWaitSelect} {
		t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
			expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
			server, _ := newGMPayCreateServer(t, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["status"] = status
				data["expiration_time"] = expiresAt.Unix()
				data["token"] = "USDT"
				data["network"] = "tron"
				data["actual_amount"] = 14.29
				data["receive_address"] = "TTestTronAddress001"
			})))
			provider := newGMPayTestProvider(t, server.URL, nil)
			response, err := provider.CreatePayment(context.Background(), gmpayTestCreateRequest())
			require.NoError(t, err)
			require.Equal(t, gmpayTestTradeID, response.TradeNo)
			require.Equal(t, expiresAt.Unix(), response.ExpiresAt.Unix())
		})
	}
}

func TestGMPayCreatePaymentReturnURLFallbackAndOptionalFields(t *testing.T) {
	expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	tests := []struct {
		name         string
		reqReturnURL string
		configReturn string
		subject      string
		wantRedirect string
		wantName     string
	}{
		{
			name:         "request return URL overrides config",
			reqReturnURL: "https://merchant.example/request-return",
			configReturn: "https://merchant.example/config-return",
			subject:      "VIP",
			wantRedirect: "https://merchant.example/request-return",
			wantName:     "VIP",
		},
		{
			name:         "config return URL fallback",
			configReturn: "https://merchant.example/config-return",
			subject:      "VIP",
			wantRedirect: "https://merchant.example/config-return",
			wantName:     "VIP",
		},
		{
			name: "redirect and name omitted",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, captures := newGMPayCreateServer(t, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["expiration_time"] = expiresAt.Unix()
			})))
			overrides := map[string]string{}
			if tc.configReturn != "" {
				overrides["returnUrl"] = tc.configReturn
			}
			provider := newGMPayTestProvider(t, server.URL, overrides)
			req := gmpayTestCreateRequest()
			req.ReturnURL = tc.reqReturnURL
			req.Subject = tc.subject

			_, err := provider.CreatePayment(context.Background(), req)
			require.NoError(t, err)

			form := receiveGMPayCreateCapture(t, captures).Form
			if tc.wantRedirect != "" {
				require.Equal(t, tc.wantRedirect, form.Get("redirect_url"))
			} else {
				_, present := form["redirect_url"]
				require.False(t, present, "redirect_url must be omitted")
			}
			if tc.wantName != "" {
				require.Equal(t, tc.wantName, form.Get("name"))
			} else {
				_, present := form["name"]
				require.False(t, present, "name must be omitted")
			}
		})
	}
}

func TestGMPayCreatePaymentCashierOriginOverride(t *testing.T) {
	expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	tests := []struct {
		name          string
		cashierOrigin string
		wantOrigin    string
		returnedURL   string
	}{
		{
			name:          "configured origin overrides internal payment_url",
			cashierOrigin: "https://cashier.example/",
			wantOrigin:    "https://cashier.example",
			returnedURL:   "http://internal:8080/pay/checkout-counter/" + gmpayTestTradeID,
		},
		{
			name:          "configured origin works when payment_url is empty",
			cashierOrigin: "https://cashier.example:8443",
			wantOrigin:    "https://cashier.example:8443",
			returnedURL:   "",
		},
		{
			name:          "configured origin works when payment_url is unsafe",
			cashierOrigin: "http://localhost:8080",
			wantOrigin:    "http://localhost:8080",
			returnedURL:   "javascript:alert(1)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := newGMPayCreateServer(t, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["expiration_time"] = expiresAt.Unix()
				data["payment_url"] = tc.returnedURL
			})))
			provider := newGMPayTestProvider(t, server.URL, map[string]string{
				"cashierOrigin": tc.cashierOrigin,
			})
			response, err := provider.CreatePayment(context.Background(), gmpayTestCreateRequest())
			require.NoError(t, err)
			require.Equal(t, tc.wantOrigin+"/cashier/"+gmpayTestTradeID, response.PayURL)
		})
	}
}

func TestGMPayCreatePaymentCashierFallbacks(t *testing.T) {
	expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	tests := []struct {
		name        string
		returnedURL string
		want        string // empty means apiBase origin fallback
	}{
		{name: "empty payment_url falls back to apiBase origin", returnedURL: ""},
		{name: "relative payment_url falls back to apiBase origin", returnedURL: "/pay/checkout-counter/" + gmpayTestTradeID},
		{name: "javascript payment_url falls back to apiBase origin", returnedURL: "javascript:alert(1)"},
		{name: "userinfo payment_url falls back to apiBase origin", returnedURL: "https://user:pass@pay.example.com/pay/checkout-counter/" + gmpayTestTradeID},
		{name: "fragment payment_url falls back to apiBase origin", returnedURL: "https://pay.example.com/pay/checkout-counter/" + gmpayTestTradeID + "#frag"},
		{name: "valid payment_url is used", returnedURL: "https://pay.example.com/pay/checkout-counter/" + gmpayTestTradeID, want: "https://pay.example.com/pay/checkout-counter/" + gmpayTestTradeID},
		{name: "valid http payment_url is used", returnedURL: "http://pay.example.com/pay/checkout-counter/" + gmpayTestTradeID, want: "http://pay.example.com/pay/checkout-counter/" + gmpayTestTradeID},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := newGMPayCreateServer(t, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["expiration_time"] = expiresAt.Unix()
				data["payment_url"] = tc.returnedURL
			})))
			provider := newGMPayTestProvider(t, server.URL, nil)
			response, err := provider.CreatePayment(context.Background(), gmpayTestCreateRequest())
			require.NoError(t, err)
			want := tc.want
			if want == "" {
				want = server.URL + "/cashier/" + gmpayTestTradeID
			}
			require.Equal(t, want, response.PayURL)
		})
	}
}

func TestGMPayCreatePaymentAPIBaseSubpath(t *testing.T) {
	expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	server, captures := newGMPayCreateServer(t, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
		data["expiration_time"] = expiresAt.Unix()
		data["payment_url"] = ""
	})))
	provider := newGMPayTestProvider(t, server.URL+"/sub/", nil)

	response, err := provider.CreatePayment(context.Background(), gmpayTestCreateRequest())
	require.NoError(t, err)
	require.Equal(t, server.URL+"/cashier/"+gmpayTestTradeID, response.PayURL)
	require.Equal(t, "/sub/payments/gmpay/v1/order/create-transaction", receiveGMPayCreateCapture(t, captures).Path)
}

func TestGMPayCreatePaymentValidatesResponse(t *testing.T) {
	tests := []struct {
		name       string
		httpStatus int
		payload    any
		wantErr    string
	}{
		{
			name:       "HTTP 401 signature rejected",
			httpStatus: http.StatusUnauthorized,
			payload:    map[string]any{"status_code": 401, "message": "signature verification failed"},
			wantErr:    "HTTP 401",
		},
		{
			name:       "HTTP 400 business error",
			httpStatus: http.StatusBadRequest,
			payload:    map[string]any{"status_code": 10009, "message": "failed to parse request params"},
			wantErr:    "HTTP 400",
		},
		{
			name:       "envelope error on HTTP 200",
			httpStatus: http.StatusOK,
			payload:    map[string]any{"status_code": 10004, "message": "invalid payment amount"},
			wantErr:    "status_code 10004",
		},
		{
			name:       "invalid JSON body",
			httpStatus: http.StatusOK,
			payload:    "not-json",
			wantErr:    "decode response",
		},
		{
			name:       "null data",
			httpStatus: http.StatusOK,
			payload:    map[string]any{"status_code": 200, "data": nil},
			wantErr:    "missing data",
		},
		{
			name:       "missing trade_id",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				delete(data, "trade_id")
			})),
			wantErr: "trade_id",
		},
		{
			name:       "unsafe trade_id",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["trade_id"] = "../escape"
			})),
			wantErr: "trade_id",
		},
		{
			name:       "order_id mismatch",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["order_id"] = "ORD_OTHER"
			})),
			wantErr: "order_id mismatch",
		},
		{
			name:       "status paid is unexpected",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["status"] = 2
			})),
			wantErr: "unexpected order status",
		},
		{
			name:       "status missing",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				delete(data, "status")
			})),
			wantErr: "unexpected order status",
		},
		{
			name:       "amount mismatch",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["amount"] = 99.99
			})),
			wantErr: "amount mismatch",
		},
		{
			name:       "amount missing",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				delete(data, "amount")
			})),
			wantErr: "amount",
		},
		{
			name:       "expiration in the past",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["expiration_time"] = time.Now().Add(-time.Minute).Unix()
			})),
			wantErr: "expiration",
		},
		{
			name:       "expiration too far in the future",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["expiration_time"] = time.Now().Add(25 * time.Hour).Unix()
			})),
			wantErr: "expiration",
		},
		{
			name:       "expiration missing",
			httpStatus: http.StatusOK,
			payload: gmpaySuccessEnvelope(gmpayCreateResponseData(func(data map[string]any) {
				data["expiration_time"] = 0
			})),
			wantErr: "expiration",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := newGMPayCreateServer(t, tc.httpStatus, tc.payload)
			provider := newGMPayTestProvider(t, server.URL, nil)
			response, err := provider.CreatePayment(context.Background(), gmpayTestCreateRequest())
			require.Nil(t, response)
			require.Error(t, err)
			require.ErrorContains(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), gmpayTestSecret)
		})
	}
}

func TestGMPayCreatePaymentRejectsInvalidRequests(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	provider := newGMPayTestProvider(t, server.URL, nil)

	tests := []struct {
		name    string
		mutate  func(*payment.CreatePaymentRequest)
		wantErr string
	}{
		{name: "empty order ID", mutate: func(r *payment.CreatePaymentRequest) { r.OrderID = "  " }, wantErr: "order ID"},
		{name: "order ID too long", mutate: func(r *payment.CreatePaymentRequest) { r.OrderID = strings.Repeat("A", 33) }, wantErr: "order ID"},
		{name: "empty amount", mutate: func(r *payment.CreatePaymentRequest) { r.Amount = "  " }, wantErr: "amount"},
		{name: "non numeric amount", mutate: func(r *payment.CreatePaymentRequest) { r.Amount = "abc" }, wantErr: "amount"},
		{name: "zero amount", mutate: func(r *payment.CreatePaymentRequest) { r.Amount = "0" }, wantErr: "amount"},
		{name: "minimum boundary amount", mutate: func(r *payment.CreatePaymentRequest) { r.Amount = "0.01" }, wantErr: "amount"},
		{name: "negative amount", mutate: func(r *payment.CreatePaymentRequest) { r.Amount = "-1" }, wantErr: "amount"},
		{name: "javascript return URL", mutate: func(r *payment.CreatePaymentRequest) { r.ReturnURL = "javascript:alert(1)" }, wantErr: "return URL"},
		{name: "return URL userinfo", mutate: func(r *payment.CreatePaymentRequest) { r.ReturnURL = "https://user:pass@merchant.example/return" }, wantErr: "return URL"},
		{name: "return URL fragment", mutate: func(r *payment.CreatePaymentRequest) { r.ReturnURL = "https://merchant.example/return#frag" }, wantErr: "return URL"},
		{name: "return URL ftp scheme", mutate: func(r *payment.CreatePaymentRequest) { r.ReturnURL = "ftp://merchant.example/return" }, wantErr: "return URL"},
		{name: "unsupported payment type", mutate: func(r *payment.CreatePaymentRequest) { r.PaymentType = "alipay" }, wantErr: "payment type"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := gmpayTestCreateRequest()
			tc.mutate(&req)
			response, err := provider.CreatePayment(context.Background(), req)
			require.Nil(t, response)
			require.ErrorContains(t, err, tc.wantErr)
			require.Zero(t, calls.Load())
		})
	}
}

func TestGMPayQueryOrderPendingAndFailed(t *testing.T) {
	tests := []struct {
		status int
		want   string
	}{
		{status: gmpayOrderStatusWaitPay, want: payment.ProviderStatusPending},
		{status: gmpayOrderStatusWaitSelect, want: payment.ProviderStatusPending},
		{status: gmpayOrderStatusConfirming, want: payment.ProviderStatusPending},
		{status: gmpayOrderStatusManualReview, want: payment.ProviderStatusPending},
		{status: gmpayOrderStatusExpired, want: payment.ProviderStatusFailed},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("status_%d", tc.status), func(t *testing.T) {
			statusPath := "/pay/check-status/" + gmpayTestTradeID
			server, paths := gmpayRouteServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != statusPath {
					t.Errorf("unexpected path: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
					"trade_id": gmpayTestTradeID,
					"status":   tc.status,
				}))
			})
			provider := newGMPayTestProvider(t, server.URL, nil)
			response, err := provider.QueryOrder(context.Background(), gmpayTestTradeID)
			require.NoError(t, err)
			require.NotNil(t, response)
			require.Equal(t, gmpayTestTradeID, response.TradeNo)
			require.Equal(t, tc.want, response.Status)
			require.Zero(t, response.Amount)
			require.Equal(t, gmpayTestPID, response.Metadata["pid"])
			require.Equal(t, []string{statusPath}, gmpayDrainPaths(paths))
		})
	}
}

func TestGMPayQueryOrderUnknownStatusAndErrors(t *testing.T) {
	statusPath := "/pay/check-status/" + gmpayTestTradeID
	tests := []struct {
		name    string
		handler func(w http.ResponseWriter, r *http.Request)
		wantErr string
	}{
		{
			name: "unknown status",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
					"trade_id": gmpayTestTradeID,
					"status":   9,
				}))
			},
			wantErr: "unknown order status",
		},
		{
			name: "missing status",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
					"trade_id": gmpayTestTradeID,
				}))
			},
			wantErr: "unknown order status",
		},
		{
			name: "check-status trade_id mismatch",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
					"trade_id": "another-trade",
					"status":   1,
				}))
			},
			wantErr: "trade_id mismatch",
		},
		{
			name: "envelope error on HTTP 200",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusOK, map[string]any{
					"status_code": 10008,
					"message":     "order does not exist",
				})
			},
			wantErr: "status_code 10008",
		},
		{
			name: "HTTP 400 order not found",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusBadRequest, map[string]any{
					"status_code": 10008,
					"message":     "order does not exist",
				})
			},
			wantErr: "HTTP 400",
		},
		{
			name: "invalid JSON",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayRawJSON(w, http.StatusOK, "not-json")
			},
			wantErr: "decode response",
		},
		{
			name: "missing data",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusOK, map[string]any{"status_code": 200, "data": nil})
			},
			wantErr: "missing data",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, paths := gmpayRouteServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != statusPath {
					t.Errorf("unexpected path: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				tc.handler(w, r)
			})
			provider := newGMPayTestProvider(t, server.URL, nil)
			response, err := provider.QueryOrder(context.Background(), gmpayTestTradeID)
			require.Nil(t, response)
			require.ErrorContains(t, err, tc.wantErr)
			require.Equal(t, []string{statusPath}, gmpayDrainPaths(paths))
		})
	}
}

func TestGMPayQueryOrderPaid(t *testing.T) {
	statusPath := "/pay/check-status/" + gmpayTestTradeID
	checkoutPath := "/pay/checkout-counter-resp/" + gmpayTestTradeID
	server, paths := gmpayRouteServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case statusPath:
			writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
				"trade_id": gmpayTestTradeID,
				"status":   gmpayOrderStatusPaid,
			}))
		case checkoutPath:
			writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(gmpayPaidCheckoutData(nil)))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	provider := newGMPayTestProvider(t, server.URL, nil)

	response, err := provider.QueryOrder(context.Background(), gmpayTestTradeID)
	require.NoError(t, err)
	require.NotNil(t, response)
	require.Equal(t, gmpayTestTradeID, response.TradeNo)
	require.Equal(t, payment.ProviderStatusPaid, response.Status)
	require.Equal(t, 100.0, response.Amount)
	require.Equal(t, map[string]string{
		"pid":             gmpayTestPID,
		"trade_id":        gmpayTestTradeID,
		"currency":        "CNY",
		"crypto_amount":   "14.29",
		"crypto_currency": "USDT",
		"crypto_network":  "tron",
		"crypto_address":  "TTestTronAddress001",
	}, response.Metadata)
	require.Equal(t, []string{statusPath, checkoutPath}, gmpayDrainPaths(paths))
}

func TestGMPayQueryOrderPaidErrors(t *testing.T) {
	statusPath := "/pay/check-status/" + gmpayTestTradeID
	checkoutPath := "/pay/checkout-counter-resp/" + gmpayTestTradeID
	statusEnvelope := gmpaySuccessEnvelope(map[string]any{
		"trade_id": gmpayTestTradeID,
		"status":   gmpayOrderStatusPaid,
	})

	tests := []struct {
		name             string
		checkoutStatus   int
		checkoutEnvelope any
		wantErr          string
	}{
		{
			name:           "paid status without a matching paid checkout",
			checkoutStatus: http.StatusOK,
			checkoutEnvelope: gmpaySuccessEnvelope(gmpayPaidCheckoutData(func(data map[string]any) {
				data["status"] = gmpayOrderStatusConfirming
			})),
			wantErr: "expected paid status",
		},
		{
			name:           "paid checkout without currency",
			checkoutStatus: http.StatusOK,
			checkoutEnvelope: gmpaySuccessEnvelope(gmpayPaidCheckoutData(func(data map[string]any) {
				delete(data, "currency")
			})),
			wantErr: "currency mismatch",
		},
		{
			name:           "zero fiat amount",
			checkoutStatus: http.StatusOK,
			checkoutEnvelope: gmpaySuccessEnvelope(gmpayPaidCheckoutData(func(data map[string]any) {
				data["amount"] = 0
			})),
			wantErr: "amount",
		},
		{
			name:           "missing fiat amount",
			checkoutStatus: http.StatusOK,
			checkoutEnvelope: gmpaySuccessEnvelope(gmpayPaidCheckoutData(func(data map[string]any) {
				delete(data, "amount")
			})),
			wantErr: "amount",
		},
		{
			name:           "checkout trade_id mismatch",
			checkoutStatus: http.StatusOK,
			checkoutEnvelope: gmpaySuccessEnvelope(gmpayPaidCheckoutData(func(data map[string]any) {
				data["trade_id"] = "another-trade"
			})),
			wantErr: "trade_id mismatch",
		},
		{
			name:           "checkout envelope error",
			checkoutStatus: http.StatusOK,
			checkoutEnvelope: map[string]any{
				"status_code": 10008,
				"message":     "order does not exist",
			},
			wantErr: "status_code 10008",
		},
		{
			name:           "checkout HTTP error",
			checkoutStatus: http.StatusBadRequest,
			checkoutEnvelope: map[string]any{
				"status_code": 10008,
				"message":     "order does not exist",
			},
			wantErr: "HTTP 400",
		},
		{
			name:             "checkout invalid JSON",
			checkoutStatus:   http.StatusOK,
			checkoutEnvelope: "not-json",
			wantErr:          "decode response",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, paths := gmpayRouteServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case statusPath:
					writeGMPayJSON(w, http.StatusOK, statusEnvelope)
				case checkoutPath:
					if raw, ok := tc.checkoutEnvelope.(string); ok {
						writeGMPayRawJSON(w, tc.checkoutStatus, raw)
						return
					}
					writeGMPayJSON(w, tc.checkoutStatus, tc.checkoutEnvelope)
				default:
					t.Errorf("unexpected path: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			})
			provider := newGMPayTestProvider(t, server.URL, nil)
			response, err := provider.QueryOrder(context.Background(), gmpayTestTradeID)
			require.Nil(t, response)
			require.ErrorContains(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), gmpayTestSecret)
			require.Equal(t, []string{statusPath, checkoutPath}, gmpayDrainPaths(paths))
		})
	}
}

func TestGMPayQueryOrderRejectsUnsafeTradeIDs(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	provider := newGMPayTestProvider(t, server.URL, nil)

	for _, tradeID := range []string{"", "   ", "../etc", "bad/id", "bad id", "..", strings.Repeat("a", 129)} {
		response, err := provider.QueryOrder(context.Background(), tradeID)
		require.Nil(t, response, tradeID)
		require.Error(t, err, tradeID)
		require.Zero(t, calls.Load(), tradeID)
	}
}

func TestGMPayConfirmNotificationRefreshesMetadata(t *testing.T) {
	statusPath := "/pay/check-status/" + gmpayTestTradeID
	checkoutPath := "/pay/checkout-counter-resp/" + gmpayTestTradeID
	server, paths := gmpayRouteServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case statusPath:
			writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
				"trade_id": gmpayTestTradeID,
				"status":   gmpayOrderStatusPaid,
			}))
		case checkoutPath:
			writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(gmpayPaidCheckoutData(nil)))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	provider := newGMPayTestProvider(t, server.URL, nil)
	ctx := context.Background()
	expectedPaths := []string{statusPath, checkoutPath}

	t.Run("signed settlement wins after switching the payment network", func(t *testing.T) {
		notification := &payment.PaymentNotification{
			TradeNo: gmpayTestTradeID,
			OrderID: gmpayTestOrderID,
			Amount:  100,
			Status:  payment.NotificationStatusSuccess,
			Metadata: map[string]string{
				"pid":             "9999",
				"crypto_amount":   "1",
				"crypto_currency": "USDT",
				"crypto_network":  "binance",
				"crypto_address":  "settled-address",
				"crypto_tx_hash":  "0xabc123...",
			},
		}
		require.NoError(t, provider.ConfirmNotification(ctx, notification))
		require.Equal(t, map[string]string{
			"pid":             gmpayTestPID,
			"currency":        "CNY",
			"crypto_amount":   "1",
			"crypto_currency": "USDT",
			"crypto_network":  "binance",
			"crypto_address":  "settled-address",
			"crypto_tx_hash":  "0xabc123...",
		}, notification.Metadata)
		require.Equal(t, expectedPaths, gmpayDrainPaths(paths))
	})

	t.Run("initializes nil metadata", func(t *testing.T) {
		notification := &payment.PaymentNotification{
			TradeNo: gmpayTestTradeID,
			OrderID: gmpayTestOrderID,
			Amount:  100,
			Status:  payment.NotificationStatusSuccess,
		}
		require.NoError(t, provider.ConfirmNotification(ctx, notification))
		require.Equal(t, map[string]string{
			"pid":             gmpayTestPID,
			"currency":        "CNY",
			"crypto_amount":   "14.29",
			"crypto_currency": "USDT",
			"crypto_network":  "tron",
			"crypto_address":  "TTestTronAddress001",
		}, notification.Metadata)
		require.Equal(t, expectedPaths, gmpayDrainPaths(paths))
	})
}

func TestGMPayConfirmNotificationAmountTolerance(t *testing.T) {
	statusPath := "/pay/check-status/" + gmpayTestTradeID
	checkoutPath := "/pay/checkout-counter-resp/" + gmpayTestTradeID
	server, _ := gmpayRouteServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case statusPath:
			writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
				"trade_id": gmpayTestTradeID,
				"status":   gmpayOrderStatusPaid,
			}))
		case checkoutPath:
			writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(gmpayPaidCheckoutData(nil)))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	provider := newGMPayTestProvider(t, server.URL, nil)

	tests := []struct {
		name    string
		amount  float64
		wantErr bool
	}{
		{name: "exact match", amount: 100},
		{name: "one cent above invoice", amount: 100.01, wantErr: true},
		{name: "one cent below invoice", amount: 99.99, wantErr: true},
		{name: "above tolerance", amount: 100.02, wantErr: true},
		{name: "below tolerance", amount: 99.98, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			notification := &payment.PaymentNotification{
				TradeNo: gmpayTestTradeID,
				OrderID: gmpayTestOrderID,
				Amount:  tc.amount,
				Status:  payment.NotificationStatusSuccess,
			}
			err := provider.ConfirmNotification(context.Background(), notification)
			if tc.wantErr {
				require.ErrorContains(t, err, "amount mismatch")
				require.NotContains(t, err.Error(), gmpayTestSecret)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestGMPayConfirmNotificationRejectsUpstreamStates(t *testing.T) {
	statusPath := "/pay/check-status/" + gmpayTestTradeID
	checkoutPath := "/pay/checkout-counter-resp/" + gmpayTestTradeID

	tests := []struct {
		name       string
		handler    func(w http.ResponseWriter, r *http.Request)
		wantErr    string
		wantPaths  []string
		checkoutOK bool
	}{
		{
			name: "upstream waiting status",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case statusPath:
					writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
						"trade_id": gmpayTestTradeID,
						"status":   gmpayOrderStatusWaitPay,
					}))
				default:
					t.Errorf("unexpected path: %s", r.URL.Path)
					w.WriteHeader(http.StatusInternalServerError)
				}
			},
			wantErr:   "not paid",
			wantPaths: []string{statusPath},
		},
		{
			name: "upstream unknown status",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
					"trade_id": gmpayTestTradeID,
					"status":   9,
				}))
			},
			wantErr:   "not paid",
			wantPaths: []string{statusPath},
		},
		{
			name: "check-status trade_id mismatch",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
					"trade_id": "another-trade",
					"status":   gmpayOrderStatusPaid,
				}))
			},
			wantErr:   "trade_id mismatch",
			wantPaths: []string{statusPath},
		},
		{
			name: "check-status error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				writeGMPayJSON(w, http.StatusBadRequest, map[string]any{
					"status_code": 10008,
					"message":     "order does not exist",
				})
			},
			wantErr:   "HTTP 400",
			wantPaths: []string{statusPath},
		},
		{
			name: "checkout trade_id mismatch",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case statusPath:
					writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
						"trade_id": gmpayTestTradeID,
						"status":   gmpayOrderStatusPaid,
					}))
				case checkoutPath:
					writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(gmpayPaidCheckoutData(func(data map[string]any) {
						data["trade_id"] = "another-trade"
					})))
				default:
					t.Errorf("unexpected path: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			},
			wantErr:   "trade_id mismatch",
			wantPaths: []string{statusPath, checkoutPath},
		},
		{
			name: "checkout amount zero",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case statusPath:
					writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
						"trade_id": gmpayTestTradeID,
						"status":   gmpayOrderStatusPaid,
					}))
				case checkoutPath:
					writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(gmpayPaidCheckoutData(func(data map[string]any) {
						data["amount"] = 0
					})))
				default:
					t.Errorf("unexpected path: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			},
			wantErr:   "amount",
			wantPaths: []string{statusPath, checkoutPath},
		},
		{
			name: "checkout amount mismatch",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case statusPath:
					writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(map[string]any{
						"trade_id": gmpayTestTradeID,
						"status":   gmpayOrderStatusPaid,
					}))
				case checkoutPath:
					writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(gmpayPaidCheckoutData(func(data map[string]any) {
						data["amount"] = 50
					})))
				default:
					t.Errorf("unexpected path: %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			},
			wantErr:   "amount mismatch",
			wantPaths: []string{statusPath, checkoutPath},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server, paths := gmpayRouteServer(t, tc.handler)
			provider := newGMPayTestProvider(t, server.URL, nil)
			notification := &payment.PaymentNotification{
				TradeNo: gmpayTestTradeID,
				OrderID: gmpayTestOrderID,
				Amount:  100,
				Status:  payment.NotificationStatusSuccess,
			}
			err := provider.ConfirmNotification(context.Background(), notification)
			require.Error(t, err)
			require.ErrorContains(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), gmpayTestSecret)
			require.Equal(t, tc.wantPaths, gmpayDrainPaths(paths))
		})
	}
}

func TestGMPayConfirmNotificationValidatesNotification(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	provider := newGMPayTestProvider(t, server.URL, nil)
	ctx := context.Background()

	err := provider.ConfirmNotification(ctx, nil)
	require.ErrorContains(t, err, "nil notification")

	// Non-success notifications are not confirmed upstream.
	require.NoError(t, provider.ConfirmNotification(ctx, &payment.PaymentNotification{
		TradeNo: gmpayTestTradeID,
		OrderID: gmpayTestOrderID,
		Amount:  100,
		Status:  payment.ProviderStatusFailed,
	}))

	tests := []struct {
		name         string
		notification *payment.PaymentNotification
		wantErr      string
	}{
		{
			name: "missing trade number",
			notification: &payment.PaymentNotification{
				TradeNo: "  ",
				OrderID: gmpayTestOrderID,
				Amount:  100,
				Status:  payment.NotificationStatusSuccess,
			},
			wantErr: "trade_id",
		},
		{
			name: "unsafe trade number",
			notification: &payment.PaymentNotification{
				TradeNo: "../evil",
				OrderID: gmpayTestOrderID,
				Amount:  100,
				Status:  payment.NotificationStatusSuccess,
			},
			wantErr: "trade_id",
		},
		{
			name: "zero amount",
			notification: &payment.PaymentNotification{
				TradeNo: gmpayTestTradeID,
				OrderID: gmpayTestOrderID,
				Amount:  0,
				Status:  payment.NotificationStatusSuccess,
			},
			wantErr: "invalid notified amount",
		},
		{
			name: "negative amount",
			notification: &payment.PaymentNotification{
				TradeNo: gmpayTestTradeID,
				OrderID: gmpayTestOrderID,
				Amount:  -5,
				Status:  payment.NotificationStatusSuccess,
			},
			wantErr: "invalid notified amount",
		},
		{
			name: "NaN amount",
			notification: &payment.PaymentNotification{
				TradeNo: gmpayTestTradeID,
				OrderID: gmpayTestOrderID,
				Amount:  math.NaN(),
				Status:  payment.NotificationStatusSuccess,
			},
			wantErr: "invalid notified amount",
		},
		{
			name: "infinite amount",
			notification: &payment.PaymentNotification{
				TradeNo: gmpayTestTradeID,
				OrderID: gmpayTestOrderID,
				Amount:  math.Inf(1),
				Status:  payment.NotificationStatusSuccess,
			},
			wantErr: "invalid notified amount",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := provider.ConfirmNotification(ctx, tc.notification)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
	require.Zero(t, calls.Load())
}

func TestGMPayDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
		writeGMPayJSON(w, http.StatusOK, gmpaySuccessEnvelope(gmpayCreateResponseData(nil)))
	}))
	t.Cleanup(target.Close)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/redirected", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)

	provider := newGMPayTestProvider(t, server.URL, nil)
	ctx := context.Background()

	response, err := provider.CreatePayment(ctx, gmpayTestCreateRequest())
	require.Nil(t, response)
	require.ErrorContains(t, err, "HTTP 307")

	query, err := provider.QueryOrder(ctx, gmpayTestTradeID)
	require.Nil(t, query)
	require.ErrorContains(t, err, "HTTP 307")

	require.Zero(t, redirected.Load())
}

func TestGMPayResponseBodyLimit(t *testing.T) {
	oversized := `{"status_code":200,"message":"success","data":{},"padding":"` +
		strings.Repeat("a", gmpayMaxResponseSize) + `"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeGMPayRawJSON(w, http.StatusOK, oversized)
	}))
	t.Cleanup(server.Close)

	provider := newGMPayTestProvider(t, server.URL, nil)
	response, err := provider.QueryOrder(context.Background(), gmpayTestTradeID)
	require.Nil(t, response)
	require.ErrorContains(t, err, "response body exceeds")
}
