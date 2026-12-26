package epay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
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
	platformPriv, platformPub := testkit.OtherKeys(t)
	base := map[string]string{
		"publicBaseUrl":      "https://pay.example.com",
		"pid":                "10001",
		"key":                "epay-key-1",
		"gateway":            "https://epay.example.com",
		"privateKey":         merchantPriv,
		"platformPublicKey":  platformPub,
		"settlementCurrency": "CNY",
	}
	_ = platformPriv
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

func TestNewValidation(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"gateway", ""},
		{"gateway", "http://127.0.0.1:8080"},
		{"gateway", "https://epay.example.com/sub"},
		{"key", ""},
		{"version", "2"},
		{"submitMode", "bad"},
		{"settlementCurrency", "EUR"},
		{"payTypes", "bitcoin"},
		{"publicBaseUrl", "https://pay.example.com/api"},
	} {
		if _, err := New(Deps{Credentials: creds(t, map[string]string{tc.key: tc.value})}); err == nil {
			t.Fatalf("New must reject %s=%q", tc.key, tc.value)
		}
	}
	if _, err := New(Deps{Credentials: creds(t, map[string]string{"version": "1", "privateKey": ""})}); err == nil {
		t.Fatal("V2 requires privateKey")
	}
	if _, err := New(Deps{Credentials: creds(t, map[string]string{"version": "1", "submitMode": "submit"})}); err == nil {
		t.Fatal("submitMode=submit is V1 only")
	}
}

func TestOpenV1Canonical(t *testing.T) {
	var captured url.Values
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://epay.example.com/mapi.php" {
			t.Fatalf("unexpected endpoint %q", req.URL.String())
		}
		body, _ := common.ReadLimited(req.Body, common.MaxResponseBytes)
		captured, _ = url.ParseQuery(string(body))
		return testkit.Response(req, 200, []byte(`{"code":"1","payurl":"https://epay.example.com/cashier/1"}`), nil), nil
	}
	g := newGateway(t, nil, rt)
	no, payURL, err := g.Open(context.Background(), api.PaymentOrder{ID: "ep-1", AmountCents: 6600, Currency: "CNY"})
	if err != nil || no != "ep-1" || payURL != "https://epay.example.com/cashier/1" {
		t.Fatalf("Open = %q, %q, %v", no, payURL, err)
	}
	params := common.ValuesToMap(captured)
	wantCanonical := "clientip=0.0.0.0&device=pc&money=66.00&name=" + params["name"] +
		"&notify_url=https://pay.example.com/api/payment/notify?provider_order_id=ep-1" +
		"&out_trade_no=ep-1&pid=10001&return_url=" + params["return_url"] +
		"&sitename=ep-1&type=alipay"
	if epayCanonical(params) != wantCanonical {
		t.Fatalf("canonical = %q, want %q", epayCanonical(params), wantCanonical)
	}
	if captured.Get("sign") != common.MD5Hex(wantCanonical+"epay-key-1") || captured.Get("sign_type") != "MD5" {
		t.Fatalf("V1 sign = %q", captured.Get("sign"))
	}
}

func TestOpenV2AndSubmitMode(t *testing.T) {
	_, merchantPriv, platformPub := testkit.Keys(t)
	var captured url.Values
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://epay.example.com/api/pay/create" {
			t.Fatalf("unexpected endpoint %q", req.URL.String())
		}
		body, _ := common.ReadLimited(req.Body, common.MaxResponseBytes)
		captured, _ = url.ParseQuery(string(body))
		return testkit.Response(req, 200, []byte(`{"code":"0","pay_info":"https://epay.example.com/v2/go/1"}`), nil), nil
	}
	g := newGateway(t, map[string]string{"version": "1"}, rt)
	no, payURL, err := g.Open(context.Background(), api.PaymentOrder{ID: "ep-2", AmountCents: 100, Currency: "CNY"})
	if err != nil || no != "ep-2" || payURL != "https://epay.example.com/v2/go/1" {
		t.Fatalf("V2 Open = %q, %q, %v", no, payURL, err)
	}
	params := common.ValuesToMap(captured)
	key, _ := common.ParseRSAPrivateKey(merchantPriv)
	wantSig, _ := common.RSASHA256Sign(key, []byte(epayCanonical(params)))
	if captured.Get("sign") != wantSig || captured.Get("sign_type") != "RSA" || captured.Get("method") != "jump" {
		t.Fatalf("V2 sign = %q, sign_type = %q", captured.Get("sign"), captured.Get("sign_type"))
	}
	_ = platformPub
	submit := newGateway(t, map[string]string{"submitMode": "submit"}, testkit.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("submitMode must not call upstream API")
		return nil, nil
	}))
	_, redirect, err := submit.Open(context.Background(), api.PaymentOrder{ID: "ep-3", AmountCents: 200, Currency: "CNY"})
	if err != nil || !strings.HasPrefix(redirect, "https://epay.example.com/submit.php?") || !strings.Contains(redirect, "sign_type=MD5") {
		t.Fatalf("submit redirect = %q, %v", redirect, err)
	}
}

func TestParseV1AndV2(t *testing.T) {
	g := newGateway(t, nil, nil)
	params := map[string]string{
		"pid": "10001", "out_trade_no": "ep-4", "money": "12.30",
		"trade_status": "TRADE_SUCCESS", "trade_no": "epay-tx-4", "notify_id": "evt-epay-4",
	}
	params["sign"] = epayMD5Sign(params, "epay-key-1")
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	parsed, err := g.Parse(context.Background(), api.Notification{Raw: []byte(form.Encode())})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Provider != Provider || parsed.EventID != "evt-epay-4" || parsed.ProviderOrderID != "ep-4" ||
		parsed.TradeNo != "epay-tx-4" || parsed.PaidCents != 1230 || parsed.Currency != "CNY" || parsed.Status != "paid" {
		t.Fatalf("parsed = %+v", parsed)
	}
	// Duplicate parameters rejected.
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(form.Encode() + "&pid=10001")}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("duplicate param err = %v", err)
	}
	// Non-success status must be rejected before idempotency key consumption.
	params["trade_status"] = "TRADE_CLOSED"
	params["sign"] = epayMD5Sign(params, "epay-key-1")
	form.Set("trade_status", "TRADE_CLOSED")
	form.Set("sign", params["sign"])
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(form.Encode())}); err == nil {
		t.Fatal("non-success status must be rejected")
	}
	// Bad signature.
	form.Set("sign", strings.Repeat("0", 32))
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(form.Encode())}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("V1 bad signature err = %v", err)
	}
	// V2 RSA2 notification.
	_, platformPub := testkit.OtherKeys(t)
	g2 := newGateway(t, map[string]string{"version": "1", "platformPublicKey": platformPub}, nil)
	v2 := map[string]string{
		"pid": "10001", "out_trade_no": "ep-5", "money": "8.00",
		"trade_status": "TRADE_SUCCESS", "trade_no": "epay-tx-5", "sign_type": "RSA2",
	}
	pubKey, _ := common.ParseRSAPublicKey(platformPub)
	_ = pubKey
	platformPriv, _ := testkit.OtherKeys(t)
	signer, _ := common.ParseRSAPrivateKey(platformPriv)
	sig, _ := common.RSASHA256Sign(signer, []byte(epayCanonical(v2)))
	v2["sign"] = sig
	raw, _ := json.Marshal(v2)
	v2Parsed, err := g2.Parse(context.Background(), api.Notification{Raw: raw})
	if err != nil || v2Parsed.PaidCents != 800 || v2Parsed.EventID != "epay-tx-5" {
		t.Fatalf("V2 parsed = %+v, %v", v2Parsed, err)
	}
	v2["sign"] = strings.Repeat("A", len(sig))
	rawBad, _ := json.Marshal(v2)
	if _, err := g2.Parse(context.Background(), api.Notification{Raw: rawBad}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("V2 bad signature err = %v", err)
	}
}

func TestQueryAndUnsupported(t *testing.T) {
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/api.php" || req.URL.Query().Get("act") != "order" {
			return nil, errors.New("unexpected query request " + req.URL.String())
		}
		status := "1"
		tradeNo := "epay-tx-6"
		if req.URL.Query().Get("out_trade_no") == "ep-closed" {
			status, tradeNo = "TRADE_CLOSED", ""
		}
		body := []byte(`{"code":"1","pid":"10001","out_trade_no":"` + req.URL.Query().Get("out_trade_no") +
			`","status":"` + status + `","money":"7.50","trade_no":"` + tradeNo + `"}`)
		return testkit.Response(req, 200, body, nil), nil
	}
	g := newGateway(t, nil, rt)
	paid, err := g.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "ep-6"})
	if err != nil || paid.Status != "paid" || paid.PaidCents != 750 || paid.TradeNo != "epay-tx-6" {
		t.Fatalf("Query paid = %+v, %v", paid, err)
	}
	closed, err := g.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "ep-closed"})
	if err != nil || closed.Status != "closed" {
		t.Fatalf("Query closed = %+v, %v", closed, err)
	}
	if _, err := g.Settlements(context.Background(), "2026-12-21"); !errors.Is(err, api.ErrGatewayUnavailable) || !errors.Is(err, common.ErrUnsupported) {
		t.Fatalf("Settlements must fail closed: %v", err)
	}
	g2 := newGateway(t, map[string]string{"version": "1"}, nil)
	if _, err := g2.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "ep-7"}); !errors.Is(err, api.ErrGatewayUnavailable) || !errors.Is(err, common.ErrUnsupported) {
		t.Fatalf("V2 Query must fail closed: %v", err)
	}
}

func TestCloseUnsupported(t *testing.T) {
	g := newGateway(t, nil, nil)
	err := g.Close(context.Background(), api.PaymentOrder{ProviderOrderID: "ep-uns"})
	if !errors.Is(err, api.ErrUnsupportedOperation) || !errors.Is(err, common.ErrUnsupported) {
		t.Fatalf("Close unsupported = %v", err)
	}
}
