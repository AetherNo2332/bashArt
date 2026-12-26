// Package zhifufm implements the zhifufm-pay (支付FM) protocol in process.
package zhifufm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/assembly/paymentproviders/common"
	"bashart/backend/assembly/paymentproviders/config"
)

const (
	// Provider is the manifest channel id.
	Provider = "zhifufm-pay"
	defaultGateway = "https://api-5a0zvlcbi80.zhifu.fm.it88168.com/api"
	startOrderPath = "/startOrder"
)

// Deps is the constructor dependency statement of the ZhiFuFM adapter.
type Deps = config.Deps

type gateway struct {
	creds        config.Credentials
	merchantNum  string
	secretKey    string
	payType      string
	checkoutMode string
	origin       string
	now          func() time.Time
	client       *http.Client
}

// New validates the decrypted credentials and returns an api.Gateway.
func New(deps Deps) (api.Gateway, error) {
	creds := config.New(deps.Credentials)
	merchantNum, err := creds.Required("merchantNum")
	if err != nil {
		return nil, err
	}
	secretKey, err := creds.Secret("secretKey")
	if err != nil {
		return nil, err
	}
	payType, err := creds.Select("payType", "alipay", "alipay", "wechat", "aloop", "tloop")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	checkoutMode, err := creds.Select("checkoutMode", "redirect", "redirect", "qr_code")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	rawGateway := creds.Optional("gateway", defaultGateway)
	parsed, err := config.ValidateGatewayURLWithSchemes(rawGateway, []string{"http", "https"}, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	if parsed.Path != "" && parsed.Path != "/" && parsed.Path != "/api" {
		return nil, fmt.Errorf("%s: gateway must be a bare origin or end in /api", Provider)
	}
	if _, err := config.NotificationURL(creds.Optional("publicBaseUrl", ""), "probe"); err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	return &gateway{
		creds:        creds,
		merchantNum:  merchantNum,
		secretKey:    secretKey,
		payType:      payType,
		checkoutMode: checkoutMode,
		origin:       strings.TrimRight(parsed.String(), "/"),
		now:          deps.Clock(),
		client:       deps.HTTPClientOr(),
	}, nil
}

// startOrderSign is md5(merchantNum + orderNo + amountYuan + notifyUrl + secretKey):
// a pure concatenation with no separators and no sorting.
func startOrderSign(merchantNum, orderNo, amountYuan, notifyURL, secretKey string) string {
	return common.MD5Hex(merchantNum + orderNo + amountYuan + notifyURL + secretKey)
}

// notifySign is md5(state + merchantNum + orderNo + amount + secretKey).
func notifySign(state, merchantNum, orderNo, amount, secretKey string) string {
	return common.MD5Hex(state + merchantNum + orderNo + amount + secretKey)
}

type startOrderResponse struct {
	Success   bool   `json:"success"`
	Code      int    `json:"code"`
	Msg       string `json:"msg"`
	Timestamp int64  `json:"timestamp"`
	Data      struct {
		PayURL string `json:"payUrl"`
	} `json:"data"`
}

// Open posts the form-urlencoded startOrder request and returns data.payUrl.
func (g *gateway) Open(ctx context.Context, order api.PaymentOrder) (string, string, error) {
	no, err := common.ValidateOrderParams(order, "CNY")
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", Provider, err)
	}
	notifyURL, err := config.NotificationURL(g.creds.Optional("publicBaseUrl", ""), no)
	if err != nil {
		return "", "", err
	}
	amountYuan := common.FormatFen(order.AmountCents)
	form := url.Values{}
	form.Set("merchantNum", g.merchantNum)
	form.Set("orderNo", no)
	form.Set("amount", amountYuan)
	form.Set("notifyUrl", notifyURL)
	form.Set("payType", g.payType)
	form.Set("sign", startOrderSign(g.merchantNum, no, amountYuan, notifyURL, g.secretKey))
	form.Set("returnType", "json")
	form.Set("apiMode", "post_form")
	if returnURL, err := config.ReturnURL(g.creds.Optional("publicBaseUrl", ""), no); err == nil {
		form.Set("returnUrl", returnURL)
	}
	form.Set("subject", common.TruncateUTF8Bytes("订单 "+no, 127))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.origin+startOrderPath, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := g.client.Do(req)
	if err != nil {
		return "", "", common.GatewayUnavailable("zhifufm transport failed", err)
	}
	defer resp.Body.Close()
	body, err := common.ReadLimited(resp.Body, common.MaxResponseBytes)
	if err != nil {
		return "", "", common.GatewayUnavailable("zhifufm response unreadable", err)
	}
	var result startOrderResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return "", "", common.GatewayUnavailable("zhifufm response is not valid JSON", err)
	}
	if !result.Success || result.Code != 200 || strings.TrimSpace(result.Data.PayURL) == "" {
		return "", "", common.GatewayUnavailable("zhifufm order creation failed "+strings.TrimSpace(result.Msg), nil)
	}
	return no, strings.TrimSpace(result.Data.PayURL), nil
}

// Parse verifies the MD5 signature in constant time and normalizes state=1.
func (g *gateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	values, err := common.ParseBodyValues(notification.Raw)
	if err != nil {
		return api.Notification{}, common.SignatureInvalid("malformed zhifufm notification")
	}
	params := common.ValuesToMap(values)
	merchantNum := strings.TrimSpace(params["merchantNum"])
	if merchantNum != g.merchantNum {
		return api.Notification{}, fmt.Errorf("%w: zhifufm merchantNum mismatch", api.ErrInvalidRequest)
	}
	state := strings.TrimSpace(params["state"])
	orderNo := strings.TrimSpace(params["orderNo"])
	amount := strings.TrimSpace(params["amount"])
	expected := notifySign(state, merchantNum, orderNo, amount, g.secretKey)
	if !common.ConstantTimeEquals(strings.TrimSpace(params["sign"]), expected) {
		return api.Notification{}, common.SignatureInvalid("zhifufm MD5 signature invalid")
	}
	target := common.FirstNonEmpty(params["actualPayAmount"], amount)
	paidCents, err := common.ParseYuanToFen(target)
	if err != nil || paidCents <= 0 {
		return api.Notification{}, fmt.Errorf("%w: invalid zhifufm amount", api.ErrInvalidRequest)
	}
	tradeNo := strings.TrimSpace(params["platformOrderNo"])
	status := "closed"
	if state == "1" {
		status = "paid"
		if tradeNo == "" {
			return api.Notification{}, fmt.Errorf("%w: paid zhifufm notification lacks platformOrderNo", api.ErrInvalidRequest)
		}
	}
	return api.Notification{
		Provider:        Provider,
		EventID:         common.FirstNonEmpty(tradeNo, orderNo+":"+state),
		ProviderOrderID: orderNo,
		TradeNo:         tradeNo,
		Signature:       params["sign"],
		PaidCents:       paidCents,
		Currency:        "CNY",
		Status:          status,
		Raw:             notification.Raw,
		ReceivedAt:      notification.ReceivedAt,
	}, nil
}

// Query fails closed: ZhiFuFM offers no upstream query endpoint and the legacy
// stub returned only the merchant order id, which must never become paid
// evidence in the new capability.
func (g *gateway) Query(context.Context, api.PaymentOrder) (api.PaymentOrder, error) {
	return api.PaymentOrder{}, common.Unsupported("zhifufm-pay has no query endpoint")
}

// Close: ZhiFuFM exposes no cancel endpoint; the old stub fabricated a closed
// state without calling upstream, which this adapter never does. The operation
// is reported unsupported so the capability proceeds with the local close.
func (g *gateway) Close(context.Context, api.PaymentOrder) error {
	return common.UnsupportedOperation("zhifufm-pay has no cancel endpoint")
}

// Settlements fails closed: ZhiFuFM offers no trade bill endpoint.
func (g *gateway) Settlements(context.Context, string) ([]api.PaymentOrder, error) {
	return nil, common.Unsupported("zhifufm-pay has no trade bill endpoint")
}

var _ api.Gateway = (*gateway)(nil)
