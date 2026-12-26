package zhifufm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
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
		"merchantNum":   "zf-1001",
		"secretKey":     "zf-secret-1",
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
		{"merchantNum", ""},
		{"secretKey", ""},
		{"payType", "bitcoin"},
		{"checkoutMode", "popup"},
		{"gateway", "http://127.0.0.1:8080/api"},
		{"publicBaseUrl", "https://pay.example.com/api"},
	} {
		if _, err := New(Deps{Credentials: creds(t, map[string]string{tc.key: tc.value})}); err == nil {
			t.Fatalf("New must reject %s=%q", tc.key, tc.value)
		}
	}
}

func TestOpenFormCanonical(t *testing.T) {
	notify := "https://pay.example.com/api/payment/notify?provider_order_id=fm-1"
	var captured url.Values
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != defaultGateway+startOrderPath {
			t.Fatalf("unexpected endpoint %q", req.URL.String())
		}
		body, _ := common.ReadLimited(req.Body, common.MaxResponseBytes)
		captured, _ = url.ParseQuery(string(body))
		response := []byte(`{"success":true,"code":200,"data":{"id":77,"payUrl":"https://pay.zhifu.fm/go/77"}}`)
		return testkit.Response(req, 200, response, nil), nil
	}
	g := newGateway(t, nil, rt)
	no, payURL, err := g.Open(context.Background(), api.PaymentOrder{ID: "fm-1", AmountCents: 12345, Currency: "CNY"})
	if err != nil || no != "fm-1" || payURL != "https://pay.zhifu.fm/go/77" {
		t.Fatalf("Open = %q, %q, %v", no, payURL, err)
	}
	wantSignRaw := "zf-1001" + "fm-1" + "123.45" + notify + "zf-secret-1"
	if captured.Get("sign") != common.MD5Hex(wantSignRaw) {
		t.Fatalf("sign = %q, want md5(%q)", captured.Get("sign"), wantSignRaw)
	}
	if captured.Get("amount") != "123.45" || captured.Get("merchantNum") != "zf-1001" ||
		captured.Get("orderNo") != "fm-1" || captured.Get("notifyUrl") != notify ||
		captured.Get("payType") != "alipay" || captured.Get("returnType") != "json" || captured.Get("apiMode") != "post_form" {
		t.Fatalf("form = %v", captured)
	}
	failRT := testkit.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		return testkit.Response(req, 200, []byte(`{"success":false,"code":500,"msg":"down"}`), nil), nil
	})
	if _, _, err := newGateway(t, nil, failRT).Open(context.Background(), api.PaymentOrder{ID: "fm-1", AmountCents: 100, Currency: "CNY"}); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("failed order creation err = %v", err)
	}
}

func TestParseVerifyAndNormalize(t *testing.T) {
	g := newGateway(t, nil, nil)
	params := map[string]string{
		"merchantNum": "zf-1001", "orderNo": "fm-2", "amount": "30.00",
		"actualPayAmount": "29.50", "state": "1", "platformOrderNo": "zf-tx-2",
	}
	params["sign"] = notifySign("1", "zf-1001", "fm-2", "30.00", "zf-secret-1")
	values := url.Values{}
	for k, v := range params {
		values.Set(k, v)
	}
	parsed, err := g.Parse(context.Background(), api.Notification{Raw: []byte(values.Encode())})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Provider != Provider || parsed.EventID != "zf-tx-2" || parsed.ProviderOrderID != "fm-2" ||
		parsed.TradeNo != "zf-tx-2" || parsed.PaidCents != 2950 || parsed.Status != "paid" {
		t.Fatalf("parsed = %+v", parsed)
	}
	// JSON body with state != 1 (closed).
	jsonParams := map[string]string{
		"merchantNum": "zf-1001", "orderNo": "fm-3", "amount": "10.00", "state": "0",
	}
	jsonParams["sign"] = notifySign("0", "zf-1001", "fm-3", "10.00", "zf-secret-1")
	raw, _ := json.Marshal(jsonParams)
	closed, err := g.Parse(context.Background(), api.Notification{Raw: raw})
	if err != nil || closed.Status != "closed" || closed.PaidCents != 1000 {
		t.Fatalf("closed = %+v, %v", closed, err)
	}
	values.Set("sign", "00000000000000000000000000000000")
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(values.Encode())}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("bad signature err = %v", err)
	}
	values.Del("sign")
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(values.Encode())}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("empty signature err = %v", err)
	}
}

func TestQueryAndSettlementsFailClosed(t *testing.T) {
	g := newGateway(t, nil, nil)
	if _, err := g.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "fm-4"}); !errors.Is(err, api.ErrGatewayUnavailable) || !errors.Is(err, common.ErrUnsupported) {
		t.Fatalf("Query must fail closed: %v", err)
	}
	if _, err := g.Settlements(context.Background(), "2026-12-21"); !errors.Is(err, api.ErrGatewayUnavailable) || !errors.Is(err, common.ErrUnsupported) {
		t.Fatalf("Settlements must fail closed: %v", err)
	}
}

func TestCloseUnsupported(t *testing.T) {
	g := newGateway(t, nil, nil)
	err := g.Close(context.Background(), api.PaymentOrder{ProviderOrderID: "fm-uns"})
	if !errors.Is(err, api.ErrUnsupportedOperation) || !errors.Is(err, common.ErrUnsupported) {
		t.Fatalf("Close unsupported = %v", err)
	}
}
