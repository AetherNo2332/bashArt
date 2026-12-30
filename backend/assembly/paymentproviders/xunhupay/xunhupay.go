// Package xunhupay implements the xunhupay-aggregate (虎皮椒) protocol in process.
package xunhupay

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/assembly/paymentproviders/common"
	"bashart/backend/assembly/paymentproviders/config"
)

const (
	// Provider is the manifest channel id.
	Provider = "xunhupay-aggregate"
	defaultGateway = "https://api.xunhupay.com"
	apiVersion     = "1.1"
	pluginName     = "yingce-xunhupay"
	payPath        = "/payment/do.html"
	queryPath      = "/payment/query.html"
	qrLifetime     = 5 * time.Minute
)

var allowedHosts = []string{"api.xunhupay.com", "api.dpweixin.com", "api.diypc.com.cn"}

// Deps is the constructor dependency statement of the XunHuPay adapter.
type Deps = config.Deps

type gateway struct {
	creds       config.Credentials
	appID       string
	appSecret   string
	checkoutMode string
	origin      string
	now         func() time.Time
	client      *http.Client
}

// New validates the decrypted credentials and returns an api.Gateway.
func New(deps Deps) (api.Gateway, error) {
	creds := config.New(deps.Credentials)
	appID, err := creds.Required("appId")
	if err != nil {
		return nil, err
	}
	appSecret, err := creds.Secret("appSecret")
	if err != nil {
		return nil, err
	}
	mode, err := creds.Select("checkoutMode", "qr_code", "qr_code", "redirect")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	rawGateway := creds.Optional("gateway", defaultGateway)
	parsed, err := config.ValidateGatewayURL(rawGateway, allowedHosts)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	if parsed.Path != "" && parsed.Path != "/" && !strings.HasPrefix(parsed.Path, "/payment/") {
		return nil, fmt.Errorf("%s: gateway path is invalid", Provider)
	}
	if _, err := config.NotificationURL(creds.Optional("publicBaseUrl", ""), "probe"); err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	return &gateway{
		creds:        creds,
		appID:        appID,
		appSecret:    appSecret,
		checkoutMode: mode,
		origin:       "https://" + parsed.Hostname(),
		now:          deps.Clock(),
		client:       deps.HTTPClientOr(),
	}, nil
}

// xunhupayHash builds canonical + appSecret without any separator and returns
// lowercase hex MD5. The secret sits at the very end of the digest input.
func xunhupayHash(params map[string]string, secret string) string {
	return common.MD5Hex(common.CanonicalSorted(params, "hash") + secret)
}

func xunhupayHashEqual(params map[string]string, secret, actual string) bool {
	return common.ConstantTimeEquals(strings.TrimSpace(actual), xunhupayHash(params, secret))
}

type flexibleCode int

func (code *flexibleCode) UnmarshalJSON(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" || string(raw) == `""` {
		*code = 0
		return nil
	}
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		if strings.TrimSpace(text) == "" {
			*code = 0
			return nil
		}
		value, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return err
		}
		*code = flexibleCode(value)
		return nil
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	*code = flexibleCode(value)
	return nil
}

type envelope struct {
	ErrCode flexibleCode `json:"errcode"`
	ErrMsg  string       `json:"errmsg"`
	Hash    string       `json:"hash"`
}

type payResponse struct {
	envelope
	URLQrcode string `json:"url_qrcode"`
	URL       string `json:"url"`
}

type queryResponse struct {
	envelope
	Data orderData `json:"data"`
}

type orderData struct {
	Status        string `json:"status"`
	OpenOrderID   string `json:"open_order_id"`
	TransactionID string `json:"transaction_id"`
	TotalAmount   string `json:"total_amount"`
	TotalFee      string `json:"total_fee"`
	OutTradeOrder string `json:"out_trade_order"`
	PaidDate      string `json:"paid_date"`
}

func (g *gateway) call(ctx context.Context, path string, params map[string]string, output any) error {
	params["hash"] = xunhupayHash(params, g.appSecret)
	payload, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.origin+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := g.client.Do(req)
	if err != nil {
		return common.GatewayUnavailable("xunhupay transport failed", err)
	}
	defer resp.Body.Close()
	body, err := common.ReadLimited(resp.Body, common.MaxResponseBytes)
	if err != nil {
		return common.GatewayUnavailable("xunhupay response unreadable", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return common.GatewayUnavailable(fmt.Sprintf("xunhupay HTTP %d", resp.StatusCode), nil)
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return common.GatewayUnavailable("xunhupay response is not valid JSON", err)
	}
	if env.Hash != "" {
		values, err := common.ParseBodyValues(body)
		if err != nil {
			return common.GatewayUnavailable("xunhupay response hash unreadable", err)
		}
		if !xunhupayHashEqual(common.ValuesToMap(values), g.appSecret, env.Hash) {
			return common.SignatureInvalid("xunhupay response signature invalid")
		}
	}
	if env.ErrCode != 0 {
		return common.GatewayUnavailable("xunhupay business error "+strings.TrimSpace(env.ErrMsg), nil)
	}
	if output != nil {
		return json.Unmarshal(body, output)
	}
	return nil
}

func xunhupayTitle(description string) string {
	title := strings.ReplaceAll(common.TruncateUTF8Bytes(description, 120), "%", "")
	if title == "" {
		return "积分充值"
	}
	return title
}

// Open posts a payment order and returns url_qrcode (an already rendered QR
// image URL) or url according to checkoutMode.
func (g *gateway) Open(ctx context.Context, order api.PaymentOrder) (string, string, error) {
	no, err := common.ValidateOrderParams(order, "CNY")
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", Provider, err)
	}
	notifyURL, err := config.NotificationURL(g.creds.Optional("publicBaseUrl", ""), no)
	if err != nil {
		return "", "", err
	}
	params := map[string]string{
		"version":        apiVersion,
		"appid":          g.appID,
		"trade_order_id": no,
		"total_fee":      common.FormatFen(order.AmountCents),
		"title":          xunhupayTitle("订单 " + no),
		"time":           strconv.FormatInt(g.now().Unix(), 10),
		"notify_url":     notifyURL,
		"plugins":        pluginName,
		"nonce_str":      common.RandomHex(16),
	}
	if returnURL, err := config.ReturnURL(g.creds.Optional("publicBaseUrl", ""), no); err == nil {
		params["return_url"] = returnURL
		params["callback_url"] = returnURL
	}
	var response payResponse
	if err := g.call(ctx, payPath, params, &response); err != nil {
		return "", "", err
	}
	value := strings.TrimSpace(response.URLQrcode)
	if g.checkoutMode == "redirect" {
		value = strings.TrimSpace(response.URL)
	}
	if value == "" {
		return "", "", common.GatewayUnavailable("xunhupay checkout URL missing", nil)
	}
	return no, value, nil
}

// Parse verifies the MD5 hash in constant time and normalizes OD/CD events.
func (g *gateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	values, err := common.ParseBodyValues(notification.Raw)
	if err != nil {
		return api.Notification{}, common.SignatureInvalid("malformed xunhupay notification")
	}
	params := common.ValuesToMap(values)
	if !xunhupayHashEqual(params, g.appSecret, params["hash"]) {
		return api.Notification{}, common.SignatureInvalid("xunhupay MD5 signature invalid")
	}
	if strings.TrimSpace(params["appid"]) != g.appID {
		return api.Notification{}, fmt.Errorf("%w: xunhupay merchant identity mismatch", api.ErrInvalidRequest)
	}
	status := strings.TrimSpace(params["status"])
	merchantNo := common.FirstNonEmpty(params["trade_order_id"], params["out_trade_order"])
	if merchantNo == "" {
		return api.Notification{}, fmt.Errorf("%w: missing xunhupay merchant order id", api.ErrInvalidRequest)
	}
	tradeNo := common.FirstNonEmpty(params["transaction_id"], params["open_order_id"])
	amount, err := common.ParseYuanToFen(common.FirstNonEmpty(params["total_fee"], params["total_amount"]))
	if err != nil || amount <= 0 {
		return api.Notification{}, fmt.Errorf("%w: invalid xunhupay amount", api.ErrInvalidRequest)
	}
	normalizedStatus := "pending"
	switch status {
	case "OD":
		normalizedStatus = "paid"
		if tradeNo == "" {
			return api.Notification{}, fmt.Errorf("%w: paid xunhupay notification lacks trade_no", api.ErrInvalidRequest)
		}
	case "CD":
		normalizedStatus = "closed"
	}
	eventID := tradeNo + ":" + status + ":" + strings.TrimSpace(params["time"])
	if tradeNo == "" {
		eventID = merchantNo + ":" + status + ":" + strings.TrimSpace(params["time"])
	}
	return api.Notification{
		Provider:        Provider,
		EventID:         eventID,
		ProviderOrderID: merchantNo,
		TradeNo:         tradeNo,
		Signature:       params["hash"],
		PaidCents:       amount,
		Currency:        "CNY",
		Status:          normalizedStatus,
		Raw:             notification.Raw,
		ReceivedAt:      notification.ReceivedAt,
	}, nil
}

// Query calls /payment/query.html; OD is paid and CD is closed.
func (g *gateway) Query(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, error) {
	no := common.MerchantOrderNo(order)
	if no == "" {
		return api.PaymentOrder{}, fmt.Errorf("%w: missing provider order id", api.ErrInvalidRequest)
	}
	params := map[string]string{
		"appid":           g.appID,
		"out_trade_order": no,
		"time":            strconv.FormatInt(g.now().Unix(), 10),
		"nonce_str":       common.RandomHex(16),
	}
	var response queryResponse
	if err := g.call(ctx, queryPath, params, &response); err != nil {
		return api.PaymentOrder{}, err
	}
	status := strings.TrimSpace(response.Data.Status)
	if status == "" {
		return api.PaymentOrder{}, common.GatewayUnavailable("xunhupay query returned no status", nil)
	}
	result := api.PaymentOrder{Provider: Provider, ProviderOrderID: no, Currency: "CNY", Status: "pending"}
	switch status {
	case "OD":
		tradeNo := common.FirstNonEmpty(response.Data.TransactionID, response.Data.OpenOrderID)
		if tradeNo == "" {
			return api.PaymentOrder{}, common.GatewayUnavailable("xunhupay paid order lacks trade_no", nil)
		}
		amount, err := common.ParseYuanToFen(common.FirstNonEmpty(response.Data.TotalFee, response.Data.TotalAmount))
		if err != nil || amount <= 0 {
			return api.PaymentOrder{}, common.GatewayUnavailable("xunhupay paid order amount invalid", nil)
		}
		result.Status = "paid"
		result.TradeNo = tradeNo
		result.PaidCents = amount
	case "CD":
		result.Status = "closed"
	}
	return result, nil
}

// Close: XunHuPay exposes no cancel endpoint; the old adapter only re-queried
// and marked the order locally, which this adapter does not fabricate. The
// operation is reported unsupported so the capability proceeds with the local
// close.
func (g *gateway) Close(context.Context, api.PaymentOrder) error {
	return common.UnsupportedOperation("xunhupay-aggregate has no cancel endpoint")
}

// Settlements fails closed: XunHuPay has no trade bill download endpoint.
func (g *gateway) Settlements(context.Context, string) ([]api.PaymentOrder, error) {
	return nil, common.Unsupported("xunhupay-aggregate has no trade bill endpoint")
}

var _ api.Gateway = (*gateway)(nil)
