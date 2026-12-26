package xunhupay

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
	base := map[string]string{
		"publicBaseUrl": "https://pay.example.com",
		"appId":         "xunhu-app-1",
		"appSecret":     "xunhu-secret-1",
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

func TestNewValidation(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"gateway", "https://evil.example"},
		{"gateway", "http://api.xunhupay.com"},
		{"checkoutMode", "unknown"},
		{"appSecret", ""},
		{"publicBaseUrl", "https://pay.example.com/api"},
	} {
		if _, err := New(Deps{Credentials: creds(t, map[string]string{tc.key: tc.value})}); err == nil {
			t.Fatalf("New must reject %s=%q", tc.key, tc.value)
		}
	}
}

func TestOpenCanonicalAndCheckoutModes(t *testing.T) {
	var captured map[string]string
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		body, _ := common.ReadLimited(req.Body, common.MaxResponseBytes)
		_ = json.Unmarshal(body, &captured)
		response := map[string]string{
			"errcode": "0", "errmsg": "ok",
			"url_qrcode": "https://qr.xunhupay.com/qr/1.png",
			"url":        "https://pay.xunhupay.com/go/1",
		}
		response["hash"] = xunhupayHash(response, "xunhu-secret-1")
		encoded, _ := json.Marshal(response)
		return testkit.Response(req, 200, encoded, nil), nil
	}
	g := newGateway(t, nil, rt)
	no, payURL, err := g.Open(context.Background(), api.PaymentOrder{ID: "xh-1", AmountCents: 1050, Currency: "CNY"})
	if err != nil || no != "xh-1" || payURL != "https://qr.xunhupay.com/qr/1.png" {
		t.Fatalf("Open = %q, %q, %v", no, payURL, err)
	}
	if captured["version"] != "1.1" || captured["appid"] != "xunhu-app-1" || captured["total_fee"] != "10.50" ||
		captured["plugins"] != pluginName || captured["time"] != "1797933600" || captured["nonce_str"] == "" {
		t.Fatalf("captured = %v", captured)
	}
	wantCanonical := "appid=xunhu-app-1&callback_url=" + captured["callback_url"] +
		"&nonce_str=" + captured["nonce_str"] +
		"&notify_url=https://pay.example.com/api/payment/notify?provider_order_id=xh-1" +
		"&plugins=yingce-xunhupay&return_url=" + captured["return_url"] +
		"&time=1797933600&title=" + captured["title"] + "&total_fee=10.50&trade_order_id=xh-1&version=1.1"
	if captured["hash"] != common.MD5Hex(wantCanonical+"xunhu-secret-1") {
		t.Fatalf("hash = %q, canonical = %q", captured["hash"], wantCanonical)
	}
	redirectGateway := newGateway(t, map[string]string{"checkoutMode": "redirect"}, rt)
	_, payURL, err = redirectGateway.Open(context.Background(), api.PaymentOrder{ID: "xh-1", AmountCents: 1050, Currency: "CNY"})
	if err != nil || payURL != "https://pay.xunhupay.com/go/1" {
		t.Fatalf("redirect Open = %q, %v", payURL, err)
	}
}

func TestParseVerifyAndNormalize(t *testing.T) {
	g := newGateway(t, nil, nil)
	form := map[string]string{
		"appid": "xunhu-app-1", "status": "OD", "trade_order_id": "xh-2",
		"total_fee": "23.40", "transaction_id": "xh-tx-2", "time": "1797938500",
	}
	form["hash"] = xunhupayHash(form, "xunhu-secret-1")
	values := url.Values{}
	for key, value := range form {
		values.Set(key, value)
	}
	parsed, err := g.Parse(context.Background(), api.Notification{Raw: []byte(values.Encode())})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Provider != Provider || parsed.EventID != "xh-tx-2:OD:1797938500" ||
		parsed.ProviderOrderID != "xh-2" || parsed.TradeNo != "xh-tx-2" ||
		parsed.PaidCents != 2340 || parsed.Status != "paid" {
		t.Fatalf("parsed = %+v", parsed)
	}
	// JSON body with aliases and CD status.
	jsonForm := map[string]string{
		"appid": "xunhu-app-1", "status": "CD", "out_trade_order": "xh-3",
		"total_amount": "5.00", "open_order_id": "xh-tx-3", "time": "1797938600",
	}
	jsonForm["hash"] = xunhupayHash(jsonForm, "xunhu-secret-1")
	raw, _ := json.Marshal(jsonForm)
	closed, err := g.Parse(context.Background(), api.Notification{Raw: raw})
	if err != nil || closed.Status != "closed" || closed.ProviderOrderID != "xh-3" || closed.PaidCents != 500 {
		t.Fatalf("closed = %+v, %v", closed, err)
	}
	// Bad signature and empty signature.
	form["hash"] = strings.Repeat("a", 32)
	values.Set("hash", form["hash"])
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(values.Encode())}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("bad hash err = %v", err)
	}
	values.Del("hash")
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(values.Encode())}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("empty hash err = %v", err)
	}
}

func TestQueryAndUnsupportedSettlements(t *testing.T) {
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != queryPath {
			return nil, errors.New("unexpected path " + req.URL.Path)
		}
		body, _ := common.ReadLimited(req.Body, common.MaxResponseBytes)
		var params map[string]string
		_ = json.Unmarshal(body, &params)
		if !xunhupayHashEqual(params, "xunhu-secret-1", params["hash"]) {
			t.Fatal("request hash invalid")
		}
		status := "OD"
		if params["out_trade_order"] == "xh-closed" {
			status = "CD"
		}
		response := map[string]any{
			"errcode": 0, "errmsg": "ok",
			"data": map[string]string{
				"status": status, "transaction_id": "xh-tx-9", "total_fee": "9.90",
				"out_trade_order": params["out_trade_order"],
			},
		}
		encoded, _ := json.Marshal(response)
		return testkit.Response(req, 200, encoded, nil), nil
	}
	g := newGateway(t, nil, rt)
	paid, err := g.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "xh-paid"})
	if err != nil || paid.Status != "paid" || paid.PaidCents != 990 || paid.TradeNo != "xh-tx-9" {
		t.Fatalf("Query paid = %+v, %v", paid, err)
	}
	closed, err := g.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "xh-closed"})
	if err != nil || closed.Status != "closed" {
		t.Fatalf("Query closed = %+v, %v", closed, err)
	}
	if _, err := g.Settlements(context.Background(), "2026-12-21"); !errors.Is(err, api.ErrGatewayUnavailable) || !errors.Is(err, common.ErrUnsupported) {
		t.Fatalf("Settlements must fail closed: %v", err)
	}
}

func TestCloseUnsupported(t *testing.T) {
	g := newGateway(t, nil, nil)
	err := g.Close(context.Background(), api.PaymentOrder{ProviderOrderID: "xh-uns"})
	if !errors.Is(err, api.ErrUnsupportedOperation) || !errors.Is(err, common.ErrUnsupported) {
		t.Fatalf("Close unsupported = %v", err)
	}
}
