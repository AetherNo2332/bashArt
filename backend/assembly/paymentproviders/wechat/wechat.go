// Package wechat implements the wechat-native (APIv3) protocol in process.
package wechat

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/assembly/paymentproviders/common"
	"bashart/backend/assembly/paymentproviders/config"
)

const (
	// Provider is the manifest channel id.
	Provider = "wechat-native"
	defaultBaseURL = "https://api.mch.weixin.qq.com"
	checkoutLifetime = 30 * time.Minute
	maxTimestampSkew = 5 * time.Minute
)

var allowedBaseHosts = []string{"api.mch.weixin.qq.com", "api2.mch.weixin.qq.com"}
var billSuffixes = []string{"api.mch.weixin.qq.com", "api2.mch.weixin.qq.com"}
var errOrderNotFound = errors.New("wechat: order does not exist")

// Deps is the constructor dependency statement of the WeChat adapter.
type Deps = config.Deps

type gateway struct {
	creds           config.Credentials
	appID           string
	mchID           string
	serialNo        string
	privateKey      *rsa.PrivateKey
	apiV3Key        string
	wechatPayKeyID  string
	wechatPayKey    *rsa.PublicKey
	baseURL         string
	now             func() time.Time
	client          *http.Client
}

// New validates the decrypted credentials and returns an api.Gateway.
func New(deps Deps) (api.Gateway, error) {
	creds := config.New(deps.Credentials)
	appID, err := creds.Required("appId")
	if err != nil {
		return nil, err
	}
	mchID, err := creds.Required("mchId")
	if err != nil {
		return nil, err
	}
	serialNo, err := creds.Required("merchantSerialNo")
	if err != nil {
		return nil, err
	}
	privatePEM, err := creds.Secret("merchantPrivateKey")
	if err != nil {
		return nil, err
	}
	apiV3Key, err := creds.Secret("apiV3Key")
	if err != nil {
		return nil, err
	}
	if len([]byte(apiV3Key)) != 32 {
		return nil, fmt.Errorf("%s: apiV3Key must be 32 bytes", Provider)
	}
	keyID, err := creds.Required("wechatPayPublicKeyId")
	if err != nil {
		return nil, err
	}
	publicPEM, err := creds.Secret("wechatPayPublicKey")
	if err != nil {
		return nil, err
	}
	privateKey, err := common.ParseRSAPrivateKey(privatePEM)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	publicKey, err := common.ParseRSAPublicKey(publicPEM)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	base := creds.Optional("gateway", defaultBaseURL)
	parsed, err := config.ValidateGatewayURL(base, allowedBaseHosts)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	if _, err := config.NotificationURL(creds.Optional("publicBaseUrl", ""), "probe"); err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	return &gateway{
		creds:          creds,
		appID:          appID,
		mchID:          mchID,
		serialNo:       serialNo,
		privateKey:     privateKey,
		apiV3Key:       apiV3Key,
		wechatPayKeyID: keyID,
		wechatPayKey:   publicKey,
		baseURL:        strings.TrimRight(parsed.String(), "/"),
		now:            deps.Clock(),
		client:         deps.HTTPClientOr(),
	}, nil
}

// authorizationMessage builds METHOD\nRequestURI\ntimestamp\nnonce\nbody\n with
// the mandatory trailing newline.
func authorizationMessage(method, requestURI, timestamp, nonce string, body []byte) string {
	return method + "\n" + requestURI + "\n" + timestamp + "\n" + nonce + "\n" + string(body) + "\n"
}

func (g *gateway) authorization(method, requestURI string, body []byte) string {
	timestamp := strconv.FormatInt(g.now().Unix(), 10)
	nonce := common.RandomHex(16)
	signature, err := common.RSASHA256Sign(g.privateKey, []byte(authorizationMessage(method, requestURI, timestamp, nonce, body)))
	if err != nil {
		return ""
	}
	return fmt.Sprintf(`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",signature="%s",timestamp="%s",serial_no="%s"`,
		g.mchID, nonce, signature, timestamp, g.serialNo)
}

// verifyMessage checks the Wechatpay-Signature headers and the RSA2 signature
// over timestamp\nnonce\nrawBody\n.
func (g *gateway) verifyMessage(headers http.Header, body []byte) error {
	timestamp := strings.TrimSpace(headers.Get("Wechatpay-Timestamp"))
	nonce := headers.Get("Wechatpay-Nonce")
	signature := headers.Get("Wechatpay-Signature")
	serial := headers.Get("Wechatpay-Serial")
	if timestamp == "" || nonce == "" || signature == "" || serial == "" {
		return common.SignatureInvalid("missing Wechatpay-Signature headers")
	}
	if serial != g.wechatPayKeyID {
		return common.SignatureInvalid("Wechatpay-Serial mismatch")
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || absDuration(g.now().Sub(time.Unix(seconds, 0))) > maxTimestampSkew {
		return common.SignatureInvalid("Wechatpay-Timestamp outside tolerance")
	}
	message := timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	if err := common.RSASHA256Verify(g.wechatPayKey, []byte(message), signature); err != nil {
		return common.SignatureInvalid("Wechatpay-Signature verification failed")
	}
	return nil
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

// notificationHeaders is the JSON envelope carried in api.Notification.Signature.
type notificationHeaders struct {
	Timestamp string `json:"timestamp"`
	Nonce     string `json:"nonce"`
	Signature string `json:"signature"`
	Serial    string `json:"serial"`
}

func (g *gateway) do(ctx context.Context, method, path string, payload any, output any) error {
	var body []byte
	var err error
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Wechatpay-Serial", g.wechatPayKeyID)
	req.Header.Set("Authorization", g.authorization(method, req.URL.RequestURI(), body))
	resp, err := g.client.Do(req)
	if err != nil {
		return common.GatewayUnavailable("wechat transport failed", err)
	}
	defer resp.Body.Close()
	responseBody, err := common.ReadLimited(resp.Body, common.MaxResponseBytes)
	if err != nil {
		return common.GatewayUnavailable("wechat response unreadable", err)
	}
	if err := g.verifyMessage(resp.Header, responseBody); err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotFound {
		return errOrderNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var detail struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(responseBody, &detail)
		return common.GatewayUnavailable("wechat HTTP "+strconv.Itoa(resp.StatusCode)+" "+detail.Code, nil)
	}
	if output == nil || len(responseBody) == 0 {
		return nil
	}
	return json.Unmarshal(responseBody, output)
}

// Open posts a Native transaction and returns code_url as the checkout value.
func (g *gateway) Open(ctx context.Context, order api.PaymentOrder) (string, string, error) {
	no, err := common.ValidateOrderParams(order, "CNY")
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", Provider, err)
	}
	notifyURL, err := config.NotificationURL(g.creds.Optional("publicBaseUrl", ""), no)
	if err != nil {
		return "", "", err
	}
	payload := map[string]any{
		"appid":        g.appID,
		"mchid":        g.mchID,
		"description":  common.TruncateUTF8Bytes("订单 "+no, 127),
		"out_trade_no": no,
		"time_expire":  g.now().Add(checkoutLifetime).Format(time.RFC3339),
		"notify_url":   notifyURL,
		"amount":       map[string]any{"total": order.AmountCents, "currency": "CNY"},
	}
	var response struct {
		CodeURL string `json:"code_url"`
	}
	if err := g.do(ctx, http.MethodPost, "/v3/pay/transactions/native", payload, &response); err != nil {
		return "", "", err
	}
	if strings.TrimSpace(response.CodeURL) == "" {
		return "", "", common.GatewayUnavailable("wechat native order missing code_url", nil)
	}
	return no, response.CodeURL, nil
}

type wechatTransaction struct {
	AppID         string `json:"appid"`
	MchID         string `json:"mchid"`
	OutTradeNo    string `json:"out_trade_no"`
	TransactionID string `json:"transaction_id"`
	TradeType     string `json:"trade_type"`
	TradeState    string `json:"trade_state"`
	SuccessTime   string `json:"success_time"`
	Amount        struct {
		Total    int64  `json:"total"`
		Currency string `json:"currency"`
	} `json:"amount"`
}

// Parse verifies the notification headers, decrypts the AES-GCM resource and
// normalizes a TRANSACTION.SUCCESS event.
func (g *gateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	var headers notificationHeaders
	if err := json.Unmarshal([]byte(notification.Signature), &headers); err != nil || headers.Timestamp == "" || headers.Nonce == "" || headers.Signature == "" || headers.Serial == "" {
		return api.Notification{}, common.SignatureInvalid("wechat notification header envelope is missing")
	}
	httpHeaders := http.Header{}
	httpHeaders.Set("Wechatpay-Timestamp", headers.Timestamp)
	httpHeaders.Set("Wechatpay-Nonce", headers.Nonce)
	httpHeaders.Set("Wechatpay-Signature", headers.Signature)
	httpHeaders.Set("Wechatpay-Serial", headers.Serial)
	if err := g.verifyMessage(httpHeaders, notification.Raw); err != nil {
		return api.Notification{}, err
	}
	var envelope struct {
		ID           string `json:"id"`
		EventType    string `json:"event_type"`
		ResourceType string `json:"resource_type"`
		Resource     struct {
			Algorithm      string `json:"algorithm"`
			Ciphertext     string `json:"ciphertext"`
			AssociatedData string `json:"associated_data"`
			Nonce          string `json:"nonce"`
		} `json:"resource"`
	}
	if err := json.Unmarshal(notification.Raw, &envelope); err != nil {
		return api.Notification{}, fmt.Errorf("%w: invalid wechat notification JSON", api.ErrInvalidRequest)
	}
	if envelope.ID == "" || envelope.EventType != "TRANSACTION.SUCCESS" ||
		envelope.ResourceType != "encrypt-resource" || envelope.Resource.Algorithm != "AEAD_AES_256_GCM" {
		return api.Notification{}, fmt.Errorf("%w: unsupported wechat notification event", api.ErrInvalidRequest)
	}
	plaintext, err := decryptResource(g.apiV3Key, envelope.Resource.Nonce, envelope.Resource.AssociatedData, envelope.Resource.Ciphertext)
	if err != nil {
		return api.Notification{}, common.SignatureInvalid("wechat resource decryption failed")
	}
	var transaction wechatTransaction
	if err := json.Unmarshal(plaintext, &transaction); err != nil {
		return api.Notification{}, fmt.Errorf("%w: invalid wechat resource JSON", api.ErrInvalidRequest)
	}
	if transaction.AppID != g.appID || transaction.MchID != g.mchID || transaction.TradeState != "SUCCESS" ||
		(transaction.TradeType != "" && transaction.TradeType != "NATIVE") {
		return api.Notification{}, fmt.Errorf("%w: wechat merchant identity or trade state mismatch", api.ErrInvalidRequest)
	}
	if transaction.TransactionID == "" || transaction.Amount.Total <= 0 {
		return api.Notification{}, fmt.Errorf("%w: wechat notification missing trade_no or amount", api.ErrInvalidRequest)
	}
	currency := strings.ToUpper(strings.TrimSpace(transaction.Amount.Currency))
	if currency == "" {
		currency = "CNY"
	}
	return api.Notification{
		Provider:        Provider,
		EventID:         envelope.ID,
		ProviderOrderID: transaction.OutTradeNo,
		TradeNo:         transaction.TransactionID,
		Signature:       headers.Signature,
		PaidCents:       transaction.Amount.Total,
		Currency:        currency,
		Status:          "paid",
		Raw:             notification.Raw,
		ReceivedAt:      notification.ReceivedAt,
	}, nil
}

func decryptResource(apiV3Key, nonce, associatedData, ciphertext string) ([]byte, error) {
	block, err := aes.NewCipher([]byte(apiV3Key))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len([]byte(nonce)) != gcm.NonceSize() {
		return nil, errors.New("invalid AES-GCM nonce length")
	}
	decoded, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, []byte(nonce), decoded, []byte(associatedData))
}

// Query asks the V3 transaction endpoint and normalizes paid/closed/pending.
func (g *gateway) Query(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, error) {
	no := common.MerchantOrderNo(order)
	if no == "" {
		return api.PaymentOrder{}, fmt.Errorf("%w: missing provider order id", api.ErrInvalidRequest)
	}
	path := "/v3/pay/transactions/out-trade-no/" + url.PathEscape(no) + "?mchid=" + url.QueryEscape(g.mchID)
	var response wechatTransaction
	if err := g.do(ctx, http.MethodGet, path, nil, &response); err != nil {
		if errors.Is(err, errOrderNotFound) {
			return api.PaymentOrder{}, nil
		}
		return api.PaymentOrder{}, err
	}
	if response.AppID != g.appID || response.MchID != g.mchID || response.OutTradeNo != no ||
		(response.TradeType != "" && response.TradeType != "NATIVE") {
		return api.PaymentOrder{}, common.GatewayUnavailable("wechat query mismatch", nil)
	}
	result := api.PaymentOrder{Provider: Provider, ProviderOrderID: no, Currency: "CNY", Status: "pending"}
	switch response.TradeState {
	case "SUCCESS":
		if response.TransactionID == "" || response.Amount.Total <= 0 {
			return api.PaymentOrder{}, common.GatewayUnavailable("wechat paid order lacks trade_no or amount", nil)
		}
		result.Status = "paid"
		result.TradeNo = response.TransactionID
		result.PaidCents = response.Amount.Total
		result.Currency = strings.ToUpper(response.Amount.Currency)
		if result.Currency == "" {
			result.Currency = "CNY"
		}
	case "CLOSED":
		result.Status = "closed"
	}
	return result, nil
}

// Close cancels the upstream Native checkout via the V3 close endpoint. A
// 404 (order already closed or unknown to the provider) is treated as closed;
// transport/upstream failures propagate as ErrGatewayUnavailable and this
// method never invents a cancelled state.
func (g *gateway) Close(ctx context.Context, order api.PaymentOrder) error {
	no := common.MerchantOrderNo(order)
	if no == "" {
		return fmt.Errorf("%w: missing provider order id", api.ErrInvalidRequest)
	}
	path := "/v3/pay/transactions/out-trade-no/" + url.PathEscape(no) + "/close"
	if err := g.do(ctx, http.MethodPost, path, map[string]string{"mchid": g.mchID}, nil); err != nil {
		if errors.Is(err, errOrderNotFound) {
			return nil
		}
		return err
	}
	return nil
}

// Settlements downloads the SUCCESS trade bill for one day and checks SHA1.
func (g *gateway) Settlements(ctx context.Context, day string) ([]api.PaymentOrder, error) {
	path := "/v3/bill/tradebill?bill_date=" + url.QueryEscape(day) + "&bill_type=SUCCESS"
	var bill struct {
		HashType    string `json:"hash_type"`
		HashValue   string `json:"hash_value"`
		DownloadURL string `json:"download_url"`
	}
	if err := g.do(ctx, http.MethodGet, path, nil, &bill); err != nil {
		return nil, err
	}
	if !strings.EqualFold(bill.HashType, "SHA1") || strings.TrimSpace(bill.HashValue) == "" {
		return nil, common.GatewayUnavailable("wechat bill hash metadata invalid", nil)
	}
	if _, err := common.TrustedDownloadURL(bill.DownloadURL, g.baseURL, nil, billSuffixes...); err != nil {
		return nil, fmt.Errorf("%w: %v", api.ErrInvalidRequest, err)
	}
	downloadClient := common.ClientWithTrustedRedirects(g.client, g.baseURL, nil, billSuffixes...)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bill.DownloadURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("Wechatpay-Serial", g.wechatPayKeyID)
	req.Header.Set("Authorization", g.authorization(http.MethodGet, req.URL.RequestURI(), nil))
	resp, err := downloadClient.Do(req)
	if err != nil {
		return nil, common.GatewayUnavailable("wechat bill download failed", err)
	}
	defer resp.Body.Close()
	if err := common.ValidateFinalDownloadURL(resp, g.baseURL, nil, billSuffixes...); err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, common.GatewayUnavailable(fmt.Sprintf("wechat bill HTTP %d", resp.StatusCode), nil)
	}
	raw, err := common.ReadLimited(resp.Body, common.MaxBillBytes)
	if err != nil {
		return nil, common.GatewayUnavailable("wechat bill too large", err)
	}
	digest := sha1.Sum(raw)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), strings.TrimSpace(bill.HashValue)) {
		return nil, common.GatewayUnavailable("wechat bill SHA1 mismatch", nil)
	}
	return parseWechatBill(raw)
}

func parseWechatBill(raw []byte) ([]api.PaymentOrder, error) {
	rows, err := readCSV(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF")))
	if err != nil {
		return nil, common.GatewayUnavailable("wechat bill CSV unreadable", err)
	}
	headerIndex, columns := findHeader(rows, []string{"商户订单号", "微信订单号", "交易状态"})
	if headerIndex < 0 {
		return nil, common.GatewayUnavailable("wechat bill header missing", nil)
	}
	amountColumn := firstColumn(columns, "订单金额", "总金额", "应结订单金额")
	if amountColumn < 0 {
		return nil, common.GatewayUnavailable("wechat bill amount column missing", nil)
	}
	currencyColumn := firstColumn(columns, "货币种类")
	orders := make([]api.PaymentOrder, 0, len(rows)-headerIndex-1)
	for _, row := range rows[headerIndex+1:] {
		if getCell(row, columns["交易状态"]) != "SUCCESS" {
			continue
		}
		merchantNo := getCell(row, columns["商户订单号"])
		tradeNo := getCell(row, columns["微信订单号"])
		if merchantNo == "" || tradeNo == "" {
			continue
		}
		amount, err := common.ParseYuanToFen(getCell(row, amountColumn))
		if err != nil || amount <= 0 {
			return nil, common.GatewayUnavailable("wechat bill amount invalid", nil)
		}
		currency := "CNY"
		if currencyColumn >= 0 {
			if value := getCell(row, currencyColumn); value != "" {
				currency = value
			}
		}
		orders = append(orders, api.PaymentOrder{
			Provider:        Provider,
			ProviderOrderID: merchantNo,
			TradeNo:         tradeNo,
			PaidCents:       amount,
			Currency:        currency,
			Status:          "paid",
		})
	}
	return orders, nil
}

var _ api.Gateway = (*gateway)(nil)
