// Package epay implements the epay (易支付) V1/V2 protocol in process.
package epay

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/assembly/paymentproviders/common"
	"bashart/backend/assembly/paymentproviders/config"
)

// Provider is the manifest channel id.
const Provider = "epay"

var allowedPayTypes = map[string]struct{}{
	"alipay": {}, "wxpay": {}, "qqpay": {}, "usdt": {},
}

// Deps is the constructor dependency statement of the Epay adapter.
type Deps = config.Deps

type gateway struct {
	creds              config.Credentials
	pid                string
	key                string
	gateway            string
	submitMode         string
	currency           string
	payTypes           []string
	version            string
	checkoutMode       string
	privateKey         *rsa.PrivateKey
	platformPublicKey  *rsa.PublicKey
	now                func() time.Time
	client             *http.Client
}

// New validates the decrypted credentials and returns an api.Gateway.
func New(deps Deps) (api.Gateway, error) {
	creds := config.New(deps.Credentials)
	pid, err := creds.Required("pid")
	if err != nil {
		return nil, err
	}
	version, err := creds.Select("version", "0", "0", "1")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	key := strings.TrimSpace(creds.Optional("key", ""))
	privatePEM := strings.TrimSpace(creds.Optional("privateKey", ""))
	publicPEM := strings.TrimSpace(creds.Optional("platformPublicKey", ""))
	var privateKey *rsa.PrivateKey
	var publicKey *rsa.PublicKey
	if version == "0" {
		if key == "" {
			return nil, fmt.Errorf("%s: V1 requires merchant key", Provider)
		}
	} else {
		if privatePEM == "" || publicPEM == "" {
			return nil, fmt.Errorf("%s: V2 requires privateKey and platformPublicKey", Provider)
		}
		privateKey, err = common.ParseRSAPrivateKey(privatePEM)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", Provider, err)
		}
		publicKey, err = common.ParseRSAPublicKey(publicPEM)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", Provider, err)
		}
	}
	rawGateway, err := creds.Required("gateway")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	parsed, err := config.ValidateGatewayURLWithSchemes(rawGateway, []string{"http", "https"}, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return nil, fmt.Errorf("%s: gateway must be a root address", Provider)
	}
	submitMode, err := creds.Select("submitMode", "api", "api", "submit")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	checkoutMode, err := creds.Select("checkoutMode", "redirect", "redirect", "qr_code")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	if submitMode == "submit" && (version != "0" || checkoutMode != "redirect") {
		return nil, fmt.Errorf("%s: submit.php redirect requires V1 and checkoutMode=redirect", Provider)
	}
	currency, err := creds.Select("settlementCurrency", "CNY", "CNY", "USD")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	payTypes, err := parsePayTypes(creds)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	if _, err := config.NotificationURL(creds.Optional("publicBaseUrl", ""), "probe"); err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	return &gateway{
		creds:             creds,
		pid:               pid,
		key:               key,
		gateway:           strings.TrimRight(parsed.String(), "/"),
		submitMode:        submitMode,
		currency:          currency,
		payTypes:          payTypes,
		version:           version,
		checkoutMode:      checkoutMode,
		privateKey:        privateKey,
		platformPublicKey: publicKey,
		now:               deps.Clock(),
		client:            deps.HTTPClientOr(),
	}, nil
}

func parsePayTypes(creds config.Credentials) ([]string, error) {
	raw := strings.NewReplacer("\n", ",", "\r", ",", "，", ",").Replace(creds.Optional("payTypes", ""))
	types := make([]string, 0, 4)
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, _, _ := strings.Cut(entry, ":")
		id = strings.ToLower(strings.TrimSpace(id))
		if _, ok := allowedPayTypes[id]; !ok {
			return nil, fmt.Errorf("unsupported payType %q", entry)
		}
		types = append(types, id)
	}
	if len(types) > 0 {
		return types, nil
	}
	if legacy := strings.ToLower(strings.TrimSpace(creds.Optional("payType", ""))); legacy != "" {
		if _, ok := allowedPayTypes[legacy]; !ok {
			return nil, fmt.Errorf("unsupported payType %q", legacy)
		}
		return []string{legacy}, nil
	}
	return []string{"alipay", "wxpay"}, nil
}

// epayCanonical excludes sign/sign_type/empty values, sorts keys and joins
// decoded k=v pairs with &, without URL-encoding the values.
func epayCanonical(values map[string]string) string {
	return common.CanonicalSorted(values, "sign", "sign_type")
}

func epayMD5Sign(values map[string]string, key string) string {
	return common.MD5Hex(epayCanonical(values) + key)
}

func epayRSASign(values map[string]string, privateKey *rsa.PrivateKey) (string, error) {
	return common.RSASHA256Sign(privateKey, []byte(epayCanonical(values)))
}

func isEpayURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "weixin", "alipay", "alipays", "mqqapi":
		return true
	default:
		return false
	}
}

func epayTitle(orderNo string) string {
	return strings.ReplaceAll("商品订单号:"+orderNo, "%", "")
}

func jsonStringMap(raw []byte) (map[string]string, error) {
	body := bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF"))
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("trailing content in epay response")
	}
	result := make(map[string]string, len(object))
	for key, value := range object {
		switch typed := value.(type) {
		case string:
			result[key] = strings.TrimSpace(typed)
		case json.Number:
			result[key] = typed.String()
		case bool:
			result[key] = strconv.FormatBool(typed)
		}
	}
	return result, nil
}

func (g *gateway) postForm(ctx context.Context, path string, params map[string]string) (map[string]string, error) {
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.gateway+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, common.GatewayUnavailable("epay transport failed", err)
	}
	defer resp.Body.Close()
	body, err := common.ReadLimited(resp.Body, common.MaxResponseBytes)
	if err != nil {
		return nil, common.GatewayUnavailable("epay response unreadable", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, common.GatewayUnavailable(fmt.Sprintf("epay HTTP %d", resp.StatusCode), nil)
	}
	result, err := jsonStringMap(body)
	if err != nil {
		return nil, common.GatewayUnavailable("epay response is not valid JSON", err)
	}
	return result, nil
}

// Open creates an order via mapi.php (V1), /api/pay/create (V2), or returns a
// submit.php redirect URL (submitMode=submit).
func (g *gateway) Open(ctx context.Context, order api.PaymentOrder) (string, string, error) {
	no, err := common.ValidateOrderParams(order, g.currency)
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", Provider, err)
	}
	notifyURL, err := config.NotificationURL(g.creds.Optional("publicBaseUrl", ""), no)
	if err != nil {
		return "", "", err
	}
	returnURL, err := config.ReturnURL(g.creds.Optional("publicBaseUrl", ""), no)
	if err != nil {
		return "", "", err
	}
	payType := g.payTypes[0]
	params := map[string]string{
		"pid":          g.pid,
		"name":         epayTitle(no),
		"type":         payType,
		"money":        common.FormatFen(order.AmountCents),
		"out_trade_no": no,
		"notify_url":   notifyURL,
		"return_url":   returnURL,
		"sitename":     no,
		"clientip":     "0.0.0.0",
		"device":       "pc",
	}
	if g.submitMode == "submit" {
		query := url.Values{}
		for _, key := range []string{"pid", "type", "out_trade_no", "notify_url", "return_url", "name", "money"} {
			if params[key] != "" {
				query.Set(key, params[key])
			}
		}
		query.Set("sign", epayMD5Sign(params, g.key))
		query.Set("sign_type", "MD5")
		return no, g.gateway + "/submit.php?" + query.Encode(), nil
	}

	path, successCode := "/mapi.php", "1"
	if g.version == "1" {
		params["method"] = "jump"
		params["timestamp"] = strconv.FormatInt(g.now().Unix(), 10)
		signature, err := epayRSASign(params, g.privateKey)
		if err != nil {
			return "", "", common.GatewayUnavailable("epay request signing failed", err)
		}
		params["sign"] = signature
		params["sign_type"] = "RSA"
		path, successCode = "/api/pay/create", "0"
	} else {
		params["sign"] = epayMD5Sign(params, g.key)
		params["sign_type"] = "MD5"
	}
	response, err := g.postForm(ctx, path, params)
	if err != nil {
		return "", "", err
	}
	if response["code"] != successCode {
		return "", "", common.GatewayUnavailable("epay order creation failed "+response["msg"], nil)
	}
	var value string
	mode := g.checkoutMode
	if g.version == "1" {
		value = response["pay_info"]
		mode = "redirect"
	} else {
		qrcode := response["qrcode"]
		if mode == "qr_code" && qrcode != "" {
			value = qrcode
		} else {
			value = common.FirstNonEmpty(response["payurl"], response["urlscheme"], qrcode)
			mode = "redirect"
		}
	}
	if !isEpayURL(value) {
		return "", "", common.GatewayUnavailable("epay returned an invalid checkout URL", nil)
	}
	return no, value, nil
}

// Parse rejects duplicate parameters, verifies the V1 MD5 or V2 RSA2 signature
// in constant time, and accepts only TRADE_SUCCESS notifications.
func (g *gateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	values, err := common.ParseUniqueBodyValues(notification.Raw)
	if err != nil {
		return api.Notification{}, common.SignatureInvalid("duplicate or malformed epay parameters")
	}
	if values["pid"] != g.pid {
		return api.Notification{}, fmt.Errorf("%w: epay pid mismatch", api.ErrInvalidRequest)
	}
	if strings.TrimSpace(values["out_trade_no"]) == "" || strings.TrimSpace(values["money"]) == "" {
		return api.Notification{}, fmt.Errorf("%w: epay order id or money missing", api.ErrInvalidRequest)
	}
	signType := strings.ToUpper(strings.TrimSpace(values["sign_type"]))
	canonical := epayCanonical(values)
	if g.version == "1" {
		if signType != "" && signType != "RSA" && signType != "RSA2" {
			return api.Notification{}, common.SignatureInvalid("unsupported epay RSA sign_type")
		}
		if err := common.RSASHA256Verify(g.platformPublicKey, []byte(canonical), values["sign"]); err != nil {
			return api.Notification{}, common.SignatureInvalid("epay RSA2 signature invalid")
		}
	} else {
		if signType != "" && signType != "MD5" {
			return api.Notification{}, common.SignatureInvalid("unsupported epay MD5 sign_type")
		}
		if !common.ConstantTimeEquals(strings.TrimSpace(values["sign"]), epayMD5Sign(values, g.key)) {
			return api.Notification{}, common.SignatureInvalid("epay MD5 signature invalid")
		}
	}
	amount, err := common.ParseYuanToFen(values["money"])
	if err != nil || amount <= 0 {
		return api.Notification{}, fmt.Errorf("%w: invalid epay amount", api.ErrInvalidRequest)
	}
	status := strings.TrimSpace(values["trade_status"])
	if status != "TRADE_SUCCESS" {
		return api.Notification{}, fmt.Errorf("%w: epay notification is not TRADE_SUCCESS", api.ErrInvalidRequest)
	}
	tradeNo := common.FirstNonEmpty(values["trade_no"], values["api_trade_no"])
	if tradeNo == "" {
		return api.Notification{}, fmt.Errorf("%w: epay paid notification lacks trade_no", api.ErrInvalidRequest)
	}
	eventID := common.FirstNonEmpty(values["notify_id"], tradeNo, values["out_trade_no"]+":"+status)
	return api.Notification{
		Provider:        Provider,
		EventID:         eventID,
		ProviderOrderID: strings.TrimSpace(values["out_trade_no"]),
		TradeNo:         tradeNo,
		Signature:       values["sign"],
		PaidCents:       amount,
		Currency:        g.currency,
		Status:          "paid",
		Raw:             notification.Raw,
		ReceivedAt:      notification.ReceivedAt,
	}, nil
}

// Query is available only for V1; V2 fails closed.
func (g *gateway) Query(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, error) {
	no := common.MerchantOrderNo(order)
	if no == "" {
		return api.PaymentOrder{}, fmt.Errorf("%w: missing provider order id", api.ErrInvalidRequest)
	}
	if g.version == "1" {
		return api.PaymentOrder{}, common.Unsupported("epay V2 has no query endpoint")
	}
	query := url.Values{}
	query.Set("act", "order")
	query.Set("pid", g.pid)
	query.Set("key", g.key)
	query.Set("out_trade_no", no)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.gateway+"/api.php?"+query.Encode(), nil)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return api.PaymentOrder{}, common.GatewayUnavailable("epay query transport failed", err)
	}
	defer resp.Body.Close()
	body, err := common.ReadLimited(resp.Body, common.MaxResponseBytes)
	if err != nil {
		return api.PaymentOrder{}, common.GatewayUnavailable("epay query response unreadable", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return api.PaymentOrder{}, common.GatewayUnavailable(fmt.Sprintf("epay query HTTP %d", resp.StatusCode), nil)
	}
	values, err := jsonStringMap(body)
	if err != nil {
		return api.PaymentOrder{}, common.GatewayUnavailable("epay query response is not valid JSON", err)
	}
	if values["code"] != "1" {
		return api.PaymentOrder{}, common.GatewayUnavailable("epay query failed "+values["msg"], nil)
	}
	if values["pid"] != "" && values["pid"] != g.pid {
		return api.PaymentOrder{}, common.GatewayUnavailable("epay query pid mismatch", nil)
	}
	if values["out_trade_no"] != no {
		return api.PaymentOrder{}, common.GatewayUnavailable("epay query answered for a different order", nil)
	}
	status := common.FirstNonEmpty(values["status"], values["trade_status"])
	amount, err := common.ParseYuanToFen(common.FirstNonEmpty(values["money"], values["total_amount"]))
	if err != nil || amount <= 0 {
		return api.PaymentOrder{}, common.GatewayUnavailable("epay query amount invalid", nil)
	}
	tradeNo := common.FirstNonEmpty(values["trade_no"], values["api_trade_no"])
	result := api.PaymentOrder{
		Provider:        Provider,
		ProviderOrderID: no,
		PaidCents:       amount,
		Currency:        g.currency,
		Status:          "pending",
	}
	switch status {
	case "1", "TRADE_SUCCESS":
		if tradeNo == "" {
			return api.PaymentOrder{}, common.GatewayUnavailable("epay paid order lacks trade_no", nil)
		}
		result.Status = "paid"
		result.TradeNo = tradeNo
	case "TRADE_CLOSED":
		result.Status = "closed"
	case "0", "WAIT_BUYER_PAY":
		// pending
	default:
		return api.PaymentOrder{}, common.GatewayUnavailable("epay query status invalid", nil)
	}
	return result, nil
}

// Close has no upstream cancel endpoint in the epay protocol: the old V1
// "close" re-queried and marked the order locally, which the greenfield
// fail-closed rule does not replicate as an upstream cancel. The operation is
// reported unsupported so the capability proceeds with the local close; V2
// lacks the query endpoint as well.
func (g *gateway) Close(context.Context, api.PaymentOrder) error {
	return common.UnsupportedOperation("epay has no cancel endpoint")
}

// Settlements fails closed: Epay has no unified trade bill endpoint.
func (g *gateway) Settlements(context.Context, string) ([]api.PaymentOrder, error) {
	return nil, common.Unsupported("epay has no trade bill endpoint")
}

var _ api.Gateway = (*gateway)(nil)
