package alipay

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rsa"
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
	"golang.org/x/text/encoding/simplifiedchinese"
)

var fixedNow = time.Date(2026, 12, 22, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))

func creds(t *testing.T, overrides map[string]string) map[string]string {
	t.Helper()
	_, privPEM, pubPEM := testkit.Keys(t)
	base := map[string]string{
		"publicBaseUrl":      "https://pay.example.com",
		"appId":              "2021000000000001",
		"sellerId":           "2088000000000001",
		"merchantPrivateKey": privPEM,
		"alipayPublicKey":    pubPEM,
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

func mustPrivate(t *testing.T, pem string) *rsa.PrivateKey {
	t.Helper()
	key, err := common.ParseRSAPrivateKey(pem)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func signCanonical(t *testing.T, canonical string, privPEM string) string {
	t.Helper()
	sig, err := common.RSASHA256Sign(mustPrivate(t, privPEM), []byte(canonical))
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

func signForm(t *testing.T, params map[string]string, privPEM string) string {
	t.Helper()
	copied := make(map[string]string, len(params))
	for key, value := range params {
		copied[key] = value
	}
	copied["sign_type"] = "RSA2"
	copied["sign"] = signCanonical(t, common.CanonicalSorted(copied, "sign", "sign_type"), privPEM)
	form := url.Values{}
	for key, value := range copied {
		form.Set(key, value)
	}
	return form.Encode()
}

func signedEnvelope(t *testing.T, key string, node []byte, privPEM string) []byte {
	t.Helper()
	sig := signCanonical(t, string(node), privPEM)
	quoted, _ := json.Marshal(sig)
	envelope := map[string]json.RawMessage{key: node, "sign": quoted}
	out, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNewRejectsBadGatewayAndKeys(t *testing.T) {
	for _, tc := range []struct {
		name, key, value string
	}{
		{"evil gateway", "gateway", "https://evil.example/gateway.do"},
		{"http gateway", "gateway", "http://openapi.alipay.com/gateway.do"},
		{"wrong path", "gateway", "https://openapi.alipay.com/other.do"},
		{"bad private key", "merchantPrivateKey", "not-a-key"},
		{"missing appId", "appId", ""},
		{"bad publicBaseUrl", "publicBaseUrl", "https://pay.example.com/api"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(Deps{Credentials: creds(t, map[string]string{tc.key: tc.value})}); err == nil {
				t.Fatal("expected New to fail")
			}
		})
	}
}

func TestOpenCanonicalAndRedirect(t *testing.T) {
	_, privPEM, pubPEM := testkit.Keys(t)
	g := newGateway(t, nil, nil)
	no, payURL, err := g.Open(context.Background(), api.PaymentOrder{
		ID: "order-1", AmountCents: 1234, Currency: "CNY",
	})
	if err != nil {
		t.Fatal(err)
	}
	if no != "order-1" || !strings.HasPrefix(payURL, "https://openapi.alipay.com/gateway.do?") {
		t.Fatalf("Open = %q, %q", no, payURL)
	}
	parsed, err := url.Parse(payURL)
	if err != nil {
		t.Fatal(err)
	}
	params := common.ValuesToMap(parsed.Query())
	if params["app_id"] != "2021000000000001" || params["method"] != "alipay.trade.page.pay" ||
		params["format"] != "JSON" || params["charset"] != "utf-8" || params["sign_type"] != "RSA2" ||
		params["version"] != "1.0" || params["timestamp"] != "2026-12-22 10:00:00" {
		t.Fatalf("common params = %v", params)
	}
	wantNotify := "https://pay.example.com/api/payment/notify?provider_order_id=order-1"
	if params["notify_url"] != wantNotify {
		t.Fatalf("notify_url = %q", params["notify_url"])
	}
	var biz map[string]string
	if err := json.Unmarshal([]byte(params["biz_content"]), &biz); err != nil {
		t.Fatal(err)
	}
	if biz["out_trade_no"] != "order-1" || biz["total_amount"] != "12.34" ||
		biz["product_code"] != "FAST_INSTANT_TRADE_PAY" || biz["timeout_express"] != "30m" {
		t.Fatalf("biz_content = %v", biz)
	}
	pubKey, _ := common.ParseRSAPublicKey(pubPEM)
	canonical := common.CanonicalSorted(params, "sign")
	if err := common.RSASHA256Verify(pubKey, []byte(canonical), params["sign"]); err != nil {
		t.Fatalf("Open signature invalid: %v", err)
	}
	wantCanonical := "app_id=2021000000000001&biz_content=" + params["biz_content"] +
		"&charset=utf-8&format=JSON&method=alipay.trade.page.pay&notify_url=" + wantNotify +
		"&return_url=" + params["return_url"] + "&sign_type=RSA2&timestamp=2026-12-22 10:00:00&version=1.0"
	if canonical != wantCanonical {
		t.Fatalf("canonical = %q, want %q", canonical, wantCanonical)
	}
	if params["sign"] != signCanonical(t, wantCanonical, privPEM) {
		t.Fatal("Open signature differs from fixed canonical assertion")
	}
}

func TestParseVerifyAndNormalize(t *testing.T) {
	_, privPEM, _ := testkit.Keys(t)
	g := newGateway(t, nil, nil)
	params := map[string]string{
		"app_id": "2021000000000001", "seller_id": "2088000000000001", "trade_status": "TRADE_SUCCESS",
		"total_amount": "19.90", "out_trade_no": "order-2", "trade_no": "ali-999",
		"notify_id": "evt-42", "gmt_payment": "2026-12-22 10:01:00",
	}
	body := signForm(t, params, privPEM)
	parsed, err := g.Parse(context.Background(), api.Notification{Raw: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Provider != Provider || parsed.EventID != "evt-42" || parsed.ProviderOrderID != "order-2" ||
		parsed.TradeNo != "ali-999" || parsed.PaidCents != 1990 || parsed.Currency != "CNY" || parsed.Status != "paid" {
		t.Fatalf("parsed = %+v", parsed)
	}
	delete(params, "notify_id")
	fallback, err := g.Parse(context.Background(), api.Notification{Raw: []byte(signForm(t, params, privPEM))})
	if err != nil || fallback.EventID != "ali-999:TRADE_SUCCESS:2026-12-22 10:01:00" {
		t.Fatalf("fallback event id = %q, %v", fallback.EventID, err)
	}
	bad := strings.Replace(body, "sign=", "sign=X", 1)
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(bad)}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("bad signature err = %v", err)
	}
	params["app_id"] = "other"
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(signForm(t, params, privPEM))}); err == nil {
		t.Fatal("wrong app_id must fail")
	}
	params["app_id"] = "2021000000000001"
	params["trade_status"] = "WAIT_BUYER_PAY"
	if _, err := g.Parse(context.Background(), api.Notification{Raw: []byte(signForm(t, params, privPEM))}); err == nil {
		t.Fatal("non-paid status must fail")
	}
}

func TestQueryAndBill(t *testing.T) {
	_, privPEM, _ := testkit.Keys(t)
	csvGBK, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(
		"商户订单号,支付宝交易号,订单金额（元）,业务类型\n" +
			"order-3,ali-3,18.50,交易\n" +
			"order-4,ali-4,20.00,退款\n" +
			"order-5,ali-5,30.00,交易关闭\n"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zipper := zip.NewWriter(&buf)
	entry, _ := zipper.Create("bill.csv")
	_, _ = entry.Write(csvGBK)
	_ = zipper.Close()

	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Host == "openapi.alipay.com" && req.FormValue("method") == "alipay.trade.query":
			node := []byte(`{"code":"10000","out_trade_no":"order-3","trade_no":"ali-3","trade_status":"TRADE_SUCCESS","total_amount":"18.50"}`)
			return testkit.Response(req, 200, signedEnvelope(t, "alipay_trade_query_response", node, privPEM), nil), nil
		case req.URL.Host == "openapi.alipay.com" && req.FormValue("method") == "alipay.data.dataservice.bill.downloadurl.query":
			node := []byte(`{"code":"10000","bill_download_url":"https://dwbillcenter.alipay.com/download/bill.zip"}`)
			return testkit.Response(req, 200, signedEnvelope(t, "alipay_data_dataservice_bill_downloadurl_query_response", node, privPEM), nil), nil
		case req.URL.Host == "dwbillcenter.alipay.com":
			return testkit.Response(req, 200, buf.Bytes(), nil), nil
		default:
			return nil, errors.New("unexpected request " + req.URL.String())
		}
	}
	g := newGateway(t, nil, rt)
	settled, err := g.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "order-3"})
	if err != nil || settled.Status != "paid" || settled.PaidCents != 1850 || settled.TradeNo != "ali-3" || settled.ProviderOrderID != "order-3" {
		t.Fatalf("Query = %+v, %v", settled, err)
	}
	bills, err := g.Settlements(context.Background(), "2026-12-21")
	if err != nil || len(bills) != 1 || bills[0].ProviderOrderID != "order-3" || bills[0].PaidCents != 1850 || bills[0].TradeNo != "ali-3" {
		t.Fatalf("Settlements = %+v, %v", bills, err)
	}
}

func TestQueryBadResponseSignatureAndNotExist(t *testing.T) {
	_, _, pubPEM := testkit.Keys(t)
	otherPriv, _ := testkit.OtherKeys(t)
	node := []byte(`{"code":"10000","out_trade_no":"order-3","trade_no":"ali-3","trade_status":"TRADE_SUCCESS","total_amount":"18.50"}`)
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		return testkit.Response(req, 200, signedEnvelope(t, "alipay_trade_query_response", node, otherPriv), nil), nil
	}
	g := newGateway(t, map[string]string{"alipayPublicKey": pubPEM}, rt)
	if _, err := g.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "order-3"}); !errors.Is(err, api.ErrSignatureInvalid) {
		t.Fatalf("bad response signature err = %v", err)
	}
	notExistRT := testkit.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := []byte(`{"code":"40004","sub_code":"ACQ.TRADE_NOT_EXIST"}`)
		return testkit.Response(req, 200, signedEnvelope(t, "alipay_trade_query_response", body, creds(t, nil)["merchantPrivateKey"]), nil), nil
	})
	g2 := newGateway(t, nil, notExistRT)
	settled, err := g2.Query(context.Background(), api.PaymentOrder{ProviderOrderID: "order-missing"})
	if err != nil || settled.Status != "" || settled.TradeNo != "" {
		t.Fatalf("unknown query = %+v, %v", settled, err)
	}
}

func TestCloseCancelsUpstream(t *testing.T) {
	_, privPEM, _ := testkit.Keys(t)
	var rt testkit.RoundTripFunc = func(req *http.Request) (*http.Response, error) {
		if req.FormValue("method") != "alipay.trade.close" {
			return nil, errors.New("unexpected request " + req.URL.String())
		}
		node := []byte(`{"code":"10000","out_trade_no":"order-7"}`)
		return testkit.Response(req, 200, signedEnvelope(t, "alipay_trade_close_response", node, privPEM), nil), nil
	}
	g := newGateway(t, nil, rt)
	if err := g.Close(context.Background(), api.PaymentOrder{ProviderOrderID: "order-7"}); err != nil {
		t.Fatalf("Close = %v", err)
	}
	// An order unknown to the provider is treated as already closed.
	notExistRT := testkit.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := []byte(`{"code":"40004","sub_code":"ACQ.TRADE_NOT_EXIST"}`)
		return testkit.Response(req, 200, signedEnvelope(t, "alipay_trade_close_response", body, privPEM), nil), nil
	})
	if err := newGateway(t, nil, notExistRT).Close(context.Background(), api.PaymentOrder{ProviderOrderID: "order-missing"}); err != nil {
		t.Fatalf("Close not-exist = %v", err)
	}
	failRT := testkit.RoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("boom")
	})
	if err := newGateway(t, nil, failRT).Close(context.Background(), api.PaymentOrder{ProviderOrderID: "order-8"}); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("Close transport err = %v", err)
	}
}
