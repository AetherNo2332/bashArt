package wechat

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/assembly/paymentproviders/common"
	"bashart/backend/assembly/paymentproviders/internal/testkit"
)

var fixedNow = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

func creds(t *testing.T, overrides map[string]string) map[string]string {
	t.Helper()
	_, merchantPriv, _ := testkit.Keys(t)
	_, platformPub := testkit.OtherKeys(t)
	base := map[string]string{
		"publicBaseUrl":         "https://pay.example.com",
		"appId":                 "wx-app-1",
		"mchId":                 "1900000001",
		"merchantSerialNo":      "merchant-serial-1",
		"merchantPrivateKey":    merchantPriv,
		"apiV3Key":              "0123456789abcdef0123456789abcdef",
		"wechatPayPublicKeyId":  "platform-serial-1",
		"wechatPayPublicKey":    platformPub,
	}
	for key, value := range overrides {
		base[key] = value
	}
	return base
}

func newGateway(t *testing.T, overrides map[string]string, rt http.RoundTripper) api.Gateway {
	t.Helper()
	g, err := New(Deps{Credentials: creds(t, overrides), Now: testkit.Clock(fixedNow), HTTPClient: &http.Client{Transport: rt}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return g
}

func mustSign(t *testing.T, pem string, content []byte) string {
	t.Helper()
	key, err := common.ParseRSAPrivateKey(pem)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := common.RSASHA256Sign(key, content)
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

func signHeaders(t *testing.T, body []byte, at time.Time) http.Header {
	t.Helper()
	platformPriv, _ := testkit.OtherKeys(t)
	h := http.Header{}
	ts := strconv.FormatInt(at.Unix(), 10)
	nonce := "fixednonce123456"
	h.Set("Wechatpay-Timestamp", ts)
	h.Set("Wechatpay-Nonce", nonce)
	h.Set("Wechatpay-Serial", "platform-serial-1")
	h.Set("Wechatpay-Signature", mustSign(t, platformPriv, []byte(ts+"\n"+nonce+"\n"+string(body)+"\n")))
	return h
}

func encryptResource(t *testing.T, plaintext string) (string, string, string) {
	t.Helper()
	block, err := aes.NewCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := "123456789012"
	aad := "transaction"
	ciphertext := gcm.Seal(nil, []byte(nonce), []byte(plaintext), []byte(aad))
	return base64.StdEncoding.EncodeToString(ciphertext), nonce, aad
}

func notificationBody(t *testing.T, transaction string) []byte {
	t.Helper()
	ciphertext, nonce, aad := encryptResource(t, transaction)
	body, err := json.Marshal(map[string]any{
		"id": "evt-wechat-1", "event_type": "TRANSACTION.SUCCESS", "resource_type": "encrypt-resource",
		"resource": map[string]string{
			"algorithm": "AEAD_AES_256_GCM", "ciphertext": ciphertext, "associated_data": aad, "nonce": nonce,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestNewValidation(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"apiV3Key", "short"},
		{"gateway", "https://evil.example"},
		{"merchantPrivateKey", "invalid"},
		{"wechatPayPublicKey", "invalid"},
		{"publicBaseUrl", "https://pay.example.com/api"},
	} {
		if _, err := New(Deps{Credentials: creds(t, map[string]string{tc.key: tc.value})}); err == nil {
			t.Fatalf("New must reject %s=%q", tc.key, tc.value)
		}
	}
}

func TestOpenAuthorizationCanonical(t *testing.T) {
	_, merchantPriv, _ := testkit.Keys(t)
	var captured *http.Request
	var capturedBody []byte
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		captured = req
		capturedBody, _ = common.ReadLimited(req.Body, common.MaxResponseBytes)
		respBody := []byte(`{"code_url":"weixin://wxpay/bizpayurl?pr=abc123"}`)
		return testkit.Response(req, 200, respBody, signHeaders(t, respBody, fixedNow)), nil
	}
	g := newGateway(t, nil, rt)
	no, payURL, err := g.Open(context.Background(), api.PaymentOrder{ID: "order-wx-1", AmountCents: 1880, Currency: "CNY"})
	if err != nil || no != "order-wx-1" || payURL != "weixin://wxpay/bizpayurl?pr=abc123" {
		t.Fatalf("Open = %q, %q, %v", no, payURL, err)
	}
	if captured.Method != http.MethodPost || captured.URL.RequestURI() != "/v3/pay/transactions/native" {
		t.Fatalf("request = %s %s", captured.Method, captured.URL.RequestURI())
	}
	var payload map[string]any
	if err := json.Unmarshal(capturedBody, &payload); err != nil {
		t.Fatal(err)
	}
	amount := payload["amount"].(map[string]any)
	if amount["total"] != float64(1880) || payload["out_trade_no"] != "order-wx-1" ||
		payload["appid"] != "wx-app-1" || payload["mchid"] != "1900000001" ||
		payload["notify_url"] != "https://pay.example.com/api/payment/notify?provider_order_id=order-wx-1" {
		t.Fatalf("payload = %v", payload)
	}
	auth := captured.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "WECHATPAY2-SHA256-RSA2048 ") {
		t.Fatalf("Authorization = %q", auth)
	}
	parts := map[string]string{}
	for _, piece := range strings.Split(strings.TrimPrefix(auth, "WECHATPAY2-SHA256-RSA2048 "), ",") {
		k, v, _ := strings.Cut(piece, "=")
		parts[strings.TrimSpace(k)] = strings.Trim(v, `"`)
	}
	message := authorizationMessage(http.MethodPost, "/v3/pay/transactions/native", parts["timestamp"], parts["nonce_str"], capturedBody)
	if parts["timestamp"] != strconv.FormatInt(fixedNow.Unix(), 10) || !strings.HasSuffix(message, "\n") {
		t.Fatalf("Authorization timestamp/message = %q / %q", parts["timestamp"], message)
	}
	if parts["signature"] != mustSign(t, merchantPriv, []byte(message)) {
		t.Fatal("Authorization signature does not match canonical string with trailing newline")
	}
}

func TestParseVerifyDecryptAndNormalize(t *testing.T) {
	g := newGateway(t, nil, nil)
	raw := notificationBody(t, `{"appid":"wx-app-1","mchid":"1900000001","out_trade_no":"order-wx-2","transaction_id":"wx-tx-2","trade_type":"NATIVE","trade_state":"SUCCESS","amount":{"total":2500,"currency":"CNY"}}`)
	headers := signHeaders(t, raw, fixedNow)
	envelope, _ := json.Marshal(notificationHeaders{
		Timestamp: headers.Get("Wechatpay-Timestamp"), Nonce: headers.Get("Wechatpay-Nonce"),
		Signature: headers.Get("Wechatpay-Signature"), Serial: headers.Get("Wechatpay-Serial"),
	})
	parsed, err := g.Parse(context.Background(), api.Notification{Raw: raw, Signature: string(envelope)})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Provider != Provider || parsed.EventID != "evt-wechat-1" || parsed.ProviderOrderID != "order-wx-2" ||
		parsed.TradeNo != "wx-tx-2" || parsed.PaidCents != 2500 || parsed.Currency != "CNY" || parsed.Status != "paid" {
		t.Fatalf("parsed = %+v", parsed)
	}
	if _, err := g.Parse(context.Background(), api.Notification{Raw: raw}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("missing header envelope must fail closed: %v", err)
	}
	badBody := append([]byte(nil), raw...)
	badBody[len(badBody)-1] = ' '
	if _, err := g.Parse(context.Background(), api.Notification{Raw: badBody, Signature: string(envelope)}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("tampered body must fail signature: %v", err)
	}
	stale := signHeaders(t, raw, fixedNow.Add(-6*time.Minute))
	staleEnv, _ := json.Marshal(notificationHeaders{
		Timestamp: stale.Get("Wechatpay-Timestamp"), Nonce: stale.Get("Wechatpay-Nonce"),
		Signature: stale.Get("Wechatpay-Signature"), Serial: stale.Get("Wechatpay-Serial"),
	})
	if _, err := g.Parse(context.Background(), api.Notification{Raw: raw, Signature: string(staleEnv)}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("stale timestamp must fail: %v", err)
	}
}

func TestQueryAndSettlements(t *testing.T) {
	csvBody := []byte("商户订单号,微信订单号,交易状态,订单金额,货币种类\n" +
		"order-3,wx-tx-3,SUCCESS,12.34,CNY\n" +
		"order-4,wx-tx-4,REFUND,50.00,CNY\n")
	digest := sha1.Sum(csvBody)
	hash := hex.EncodeToString(digest[:])
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.HasPrefix(req.URL.Path, "/v3/pay/transactions/out-trade-no/"):
			body := []byte(`{"appid":"wx-app-1","mchid":"1900000001","out_trade_no":"order-3","transaction_id":"wx-tx-3","trade_type":"NATIVE","trade_state":"SUCCESS","amount":{"total":1234,"currency":"CNY"}}`)
			return testkit.Response(req, 200, body, signHeaders(t, body, fixedNow)), nil
		case req.URL.Path == "/v3/bill/tradebill":
			body := []byte(fmt.Sprintf(`{"hash_type":"SHA1","hash_value":%q,"download_url":"https://api.mch.weixin.qq.com/v3/bill/download?bill_date=2026-12-21"}`, hash))
			return testkit.Response(req, 200, body, signHeaders(t, body, fixedNow)), nil
		case req.URL.Host == "api.mch.weixin.qq.com" && strings.HasPrefix(req.URL.Path, "/v3/bill/download"):
			return testkit.Response(req, 200, csvBody, nil), nil
		default:
			return nil, errors.New("unexpected request " + req.URL.String())
		}
	}
	g := newGateway(t, nil, rt)
	settled, err := g.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "order-3"})
	if err != nil || settled.Status != "paid" || settled.PaidCents != 1234 || settled.TradeNo != "wx-tx-3" {
		t.Fatalf("Query = %+v, %v", settled, err)
	}
	orders, err := g.Settlements(context.Background(), "2026-12-21")
	if err != nil || len(orders) != 1 || orders[0].ProviderOrderID != "order-3" || orders[0].PaidCents != 1234 {
		t.Fatalf("Settlements = %+v, %v", orders, err)
	}
	notFoundRT := testkit.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := []byte(`{"code":"ORDER_NOT_EXIST","message":"order not exist"}`)
		return testkit.Response(req, 404, body, signHeaders(t, body, fixedNow)), nil
	})
	g2 := newGateway(t, nil, notFoundRT)
	zero, err := g2.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "order-missing"})
	if err != nil || zero.Status != "" || zero.TradeNo != "" {
		t.Fatalf("404 query = %+v, %v", zero, err)
	}
}

func TestCloseCancelsUpstream(t *testing.T) {
	var capturedBody []byte
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/out-trade-no/order-7/close") {
			return nil, errors.New("unexpected request " + req.URL.String())
		}
		capturedBody, _ = common.ReadLimited(req.Body, common.MaxResponseBytes)
		return testkit.Response(req, 200, nil, signHeaders(t, nil, fixedNow)), nil
	}
	g := newGateway(t, nil, rt)
	if err := g.Close(context.Background(), api.PaymentOrder{ProviderOrderID: "order-7"}); err != nil {
		t.Fatalf("Close = %v", err)
	}
	var payload map[string]string
	if err := json.Unmarshal(capturedBody, &payload); err != nil || payload["mchid"] != "1900000001" {
		t.Fatalf("close payload = %v, err = %v", payload, err)
	}
	// A 404 (already closed or unknown to the provider) is treated as closed.
	notExistRT := testkit.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := []byte(`{"code":"ORDER_NOT_EXIST","message":"x"}`)
		return testkit.Response(req, 404, body, signHeaders(t, body, fixedNow)), nil
	})
	if err := newGateway(t, nil, notExistRT).Close(context.Background(), api.PaymentOrder{ProviderOrderID: "order-missing"}); err != nil {
		t.Fatalf("Close 404 = %v", err)
	}
	failRT := testkit.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("boom")
	})
	if err := newGateway(t, nil, failRT).Close(context.Background(), api.PaymentOrder{ProviderOrderID: "order-8"}); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("Close transport err = %v", err)
	}
}
