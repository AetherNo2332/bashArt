// Package alipay implements the alipay-page-pay protocol in process.
package alipay

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/csv"
	"errors"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"bashart/backend/capability/payment/api"
	"bashart/backend/assembly/paymentproviders/common"
	"bashart/backend/assembly/paymentproviders/config"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	// Provider is the manifest channel id.
	Provider = "alipay-page-pay"
	defaultGateway = "https://openapi.alipay.com/gateway.do"
	defaultTimeoutMinutes = 30
)

var allowedGateways = []string{"openapi.alipay.com", "openapi-sandbox.dl.alipaydev.com"}
var billHosts = []string{"dwbillcenter.alipay.com", "dwbillcenter.alipaydev.com"}
var billSuffixes = []string{"alipay.com", "alipayobjects.com", "alipaydev.com"}

var errOrderNotFound = errors.New("alipay: order does not exist")

// Deps is the constructor dependency statement of the Alipay adapter.
type Deps = config.Deps

type gateway struct {
	creds      config.Credentials
	appID      string
	sellerID   string
	privateKey *rsa.PrivateKey
	publicKey  *rsa.PublicKey
	gatewayURL string
	now        func() time.Time
	client     *http.Client
}

// New validates the decrypted credentials and returns an api.Gateway.
func New(deps Deps) (api.Gateway, error) {
	creds := config.New(deps.Credentials)
	appID, err := creds.Required("appId")
	if err != nil {
		return nil, err
	}
	sellerID, err := creds.Required("sellerId")
	if err != nil {
		return nil, err
	}
	privatePEM, err := creds.Secret("merchantPrivateKey")
	if err != nil {
		return nil, err
	}
	publicPEM, err := creds.Secret("alipayPublicKey")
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
	rawGateway := creds.Optional("gateway", defaultGateway)
	parsed, err := config.ValidateGatewayURL(rawGateway, allowedGateways)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	if parsed.Path != "/gateway.do" {
		return nil, fmt.Errorf("%s: gateway path must be /gateway.do", Provider)
	}
	if _, err := config.NotificationURL(creds.Optional("publicBaseUrl", ""), "probe"); err != nil {
		return nil, fmt.Errorf("%s: %w", Provider, err)
	}
	return &gateway{
		creds:      creds,
		appID:      appID,
		sellerID:   sellerID,
		privateKey: privateKey,
		publicKey:  publicKey,
		gatewayURL: parsed.String(),
		now:        deps.Clock(),
		client:     deps.HTTPClientOr(),
	}, nil
}

func (g *gateway) commonParams(method string) map[string]string {
	return map[string]string{
		"app_id":    g.appID,
		"method":    method,
		"format":    "JSON",
		"charset":   "utf-8",
		"sign_type": "RSA2",
		"timestamp": g.now().In(common.CST).Format("2006-01-02 15:04:05"),
		"version":   "1.0",
	}
}

func (g *gateway) sign(params map[string]string) error {
	canonical := common.CanonicalSorted(params, "sign")
	signature, err := common.RSASHA256Sign(g.privateKey, []byte(canonical))
	if err != nil {
		return err
	}
	params["sign"] = signature
	return nil
}

// Open builds the signed redirect URL without calling the gateway.
func (g *gateway) Open(_ context.Context, order api.PaymentOrder) (string, string, error) {
	no, err := common.ValidateOrderParams(order, "CNY")
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", Provider, err)
	}
	base, err := config.NotificationURL(g.creds.Optional("publicBaseUrl", ""), no)
	if err != nil {
		return "", "", err
	}
	returnURL, err := config.ReturnURL(g.creds.Optional("publicBaseUrl", ""), no)
	if err != nil {
		return "", "", err
	}
	bizContent, err := json.Marshal(map[string]string{
		"out_trade_no":    no,
		"total_amount":    common.FormatFen(order.AmountCents),
		"subject":         common.TruncateUTF8Bytes("订单 "+no, 256),
		"product_code":    "FAST_INSTANT_TRADE_PAY",
		"timeout_express": fmt.Sprintf("%dm", defaultTimeoutMinutes),
	})
	if err != nil {
		return "", "", err
	}
	params := g.commonParams("alipay.trade.page.pay")
	params["notify_url"] = base
	params["return_url"] = returnURL
	params["biz_content"] = string(bizContent)
	if err := g.sign(params); err != nil {
		return "", "", err
	}
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	return no, g.gatewayURL + "?" + form.Encode(), nil
}

// Parse verifies the RSA2 callback signature and normalizes a paid event.
func (g *gateway) Parse(_ context.Context, notification api.Notification) (api.Notification, error) {
	values, err := url.ParseQuery(string(notification.Raw))
	if err != nil {
		return api.Notification{}, common.SignatureInvalid("malformed form body")
	}
	signature := strings.TrimSpace(values.Get("sign"))
	if signature == "" || values.Get("sign_type") != "RSA2" {
		return api.Notification{}, common.SignatureInvalid("missing sign or sign_type=RSA2")
	}
	canonical := common.CanonicalSorted(common.ValuesToMap(values), "sign", "sign_type")
	if err := common.RSASHA256Verify(g.publicKey, []byte(canonical), signature); err != nil {
		return api.Notification{}, common.SignatureInvalid("RSA2 verification failed")
	}
	status := strings.TrimSpace(values.Get("trade_status"))
	if values.Get("app_id") != g.appID || values.Get("seller_id") != g.sellerID ||
		(status != "TRADE_SUCCESS" && status != "TRADE_FINISHED") {
		return api.Notification{}, fmt.Errorf("%w: merchant identity or trade status mismatch", api.ErrInvalidRequest)
	}
	amount, err := common.ParseYuanToFen(values.Get("total_amount"))
	if err != nil || amount <= 0 {
		return api.Notification{}, fmt.Errorf("%w: invalid total_amount", api.ErrInvalidRequest)
	}
	tradeNo := strings.TrimSpace(values.Get("trade_no"))
	if tradeNo == "" {
		return api.Notification{}, fmt.Errorf("%w: missing trade_no", api.ErrInvalidRequest)
	}
	eventID := strings.TrimSpace(values.Get("notify_id"))
	if eventID == "" {
		eventID = tradeNo + ":" + status + ":" + strings.TrimSpace(values.Get("gmt_payment"))
	}
	return api.Notification{
		Provider:        Provider,
		EventID:         eventID,
		ProviderOrderID: strings.TrimSpace(values.Get("out_trade_no")),
		TradeNo:         tradeNo,
		Signature:       signature,
		PaidCents:       amount,
		Currency:        "CNY",
		Status:          "paid",
		Raw:             notification.Raw,
		ReceivedAt:      notification.ReceivedAt,
	}, nil
}

type alipayResponse struct {
	Code          string `json:"code"`
	SubCode       string `json:"sub_code"`
	OutTradeNo    string `json:"out_trade_no"`
	TradeNo       string `json:"trade_no"`
	TradeStatus   string `json:"trade_status"`
	TotalAmount   string `json:"total_amount"`
	SendPayDate   string `json:"send_pay_date"`
	BillDownloadURL string `json:"bill_download_url"`
}

// call posts a signed API request and verifies the RSA2 signature of the
// response node before decoding it.
func (g *gateway) call(ctx context.Context, method string, biz any, output any) error {
	bizContent, err := json.Marshal(biz)
	if err != nil {
		return err
	}
	params := g.commonParams(method)
	params["biz_content"] = string(bizContent)
	if err := g.sign(params); err != nil {
		return err
	}
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.gatewayURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	resp, err := g.client.Do(req)
	if err != nil {
		return common.GatewayUnavailable("alipay transport failed", err)
	}
	defer resp.Body.Close()
	body, err := common.ReadLimited(resp.Body, common.MaxResponseBytes)
	if err != nil {
		return common.GatewayUnavailable("alipay response unreadable", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return common.GatewayUnavailable(fmt.Sprintf("alipay HTTP %d", resp.StatusCode), nil)
	}
	responseKey := strings.ReplaceAll(method, ".", "_") + "_response"
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil {
		return common.GatewayUnavailable("alipay response is not valid JSON", err)
	}
	node := envelope[responseKey]
	var signature string
	if len(node) == 0 || json.Unmarshal(envelope["sign"], &signature) != nil || signature == "" {
		return common.SignatureInvalid("alipay response missing business node or sign")
	}
	if err := common.RSASHA256Verify(g.publicKey, node, signature); err != nil {
		return common.SignatureInvalid("alipay response signature invalid")
	}
	var status struct {
		Code    string `json:"code"`
		SubCode string `json:"sub_code"`
	}
	if err := json.Unmarshal(node, &status); err != nil {
		return common.GatewayUnavailable("alipay response node unreadable", err)
	}
	if status.Code != "10000" {
		if status.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return errOrderNotFound
		}
		return common.GatewayUnavailable("alipay business error "+status.SubCode, nil)
	}
	if output != nil {
		return json.Unmarshal(node, output)
	}
	return nil
}

// Query asks alipay.trade.query and normalizes the provider's order state.
func (g *gateway) Query(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, error) {
	no := common.MerchantOrderNo(order)
	if no == "" {
		return api.PaymentOrder{}, fmt.Errorf("%w: missing provider order id", api.ErrInvalidRequest)
	}
	var response alipayResponse
	if err := g.call(ctx, "alipay.trade.query", map[string]string{"out_trade_no": no}, &response); err != nil {
		if errors.Is(err, errOrderNotFound) {
			return api.PaymentOrder{}, nil
		}
		return api.PaymentOrder{}, err
	}
	if response.OutTradeNo != no {
		return api.PaymentOrder{}, common.GatewayUnavailable("alipay query answered for a different order", nil)
	}
	result := api.PaymentOrder{Provider: Provider, ProviderOrderID: no, Currency: "CNY"}
	switch response.TradeStatus {
	case "TRADE_SUCCESS", "TRADE_FINISHED":
		if response.TradeNo == "" {
			return api.PaymentOrder{}, common.GatewayUnavailable("alipay paid order lacks trade_no", nil)
		}
		amount, err := common.ParseYuanToFen(response.TotalAmount)
		if err != nil || amount <= 0 {
			return api.PaymentOrder{}, common.GatewayUnavailable("alipay paid order amount invalid", nil)
		}
		result.Status = "paid"
		result.TradeNo = response.TradeNo
		result.PaidCents = amount
		result.Currency = "CNY"
	case "TRADE_CLOSED":
		result.Status = "closed"
	default:
		result.Status = "pending"
	}
	return result, nil
}

// Close cancels the upstream checkout via alipay.trade.close. An order the
// provider never knew about (TRADE_NOT_EXIST) is treated as already closed;
// any transport or upstream failure propagates through the call helper as
// ErrGatewayUnavailable, and this method never invents a cancelled state.
func (g *gateway) Close(ctx context.Context, order api.PaymentOrder) error {
	no := common.MerchantOrderNo(order)
	if no == "" {
		return fmt.Errorf("%w: missing provider order id", api.ErrInvalidRequest)
	}
	if err := g.call(ctx, "alipay.trade.close", map[string]string{"out_trade_no": no}, nil); err != nil {
		if errors.Is(err, errOrderNotFound) {
			return nil
		}
		return err
	}
	return nil
}

// Settlements downloads the day's trade bill (ZIP CSV in GBK) and filters out
// refund, reversal and closed rows.
func (g *gateway) Settlements(ctx context.Context, day string) ([]api.PaymentOrder, error) {
	var bill alipayResponse
	if err := g.call(ctx, "alipay.data.dataservice.bill.downloadurl.query", map[string]string{
		"bill_type": "trade",
		"bill_date": day,
	}, &bill); err != nil {
		return nil, err
	}
	if _, err := common.TrustedDownloadURL(bill.BillDownloadURL, g.gatewayURL, billHosts, billSuffixes...); err != nil {
		return nil, fmt.Errorf("%w: %v", api.ErrInvalidRequest, err)
	}
	downloadClient := common.ClientWithTrustedRedirects(g.client, g.gatewayURL, billHosts, billSuffixes...)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bill.BillDownloadURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := downloadClient.Do(req)
	if err != nil {
		return nil, common.GatewayUnavailable("alipay bill download failed", err)
	}
	defer resp.Body.Close()
	if err := common.ValidateFinalDownloadURL(resp, g.gatewayURL, billHosts, billSuffixes...); err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, common.GatewayUnavailable(fmt.Sprintf("alipay bill HTTP %d", resp.StatusCode), nil)
	}
	raw, err := common.ReadLimited(resp.Body, common.MaxBillBytes)
	if err != nil {
		return nil, common.GatewayUnavailable("alipay bill too large", err)
	}
	return parseAlipayBill(raw)
}

func parseAlipayBill(raw []byte) ([]api.PaymentOrder, error) {
	files, err := alipayBillFiles(raw)
	if err != nil {
		return nil, err
	}
	byOrder := make(map[string]api.PaymentOrder)
	foundHeader := false
	for _, file := range files {
		rows, err := readCSV(decodeGBK(file))
		if err != nil || len(rows) == 0 {
			continue
		}
		headerIndex, columns := findHeader(rows, []string{"商户订单号", "支付宝交易号"})
		if headerIndex < 0 {
			continue
		}
		foundHeader = true
		amountColumn := firstColumn(columns, "订单金额（元）", "订单金额(元)", "订单金额")
		if amountColumn < 0 {
			continue
		}
		businessColumn := firstColumn(columns, "业务类型", "交易状态")
		for _, row := range rows[headerIndex+1:] {
			business := cell(row, businessColumn)
			if strings.Contains(business, "退款") || strings.Contains(business, "撤销") || strings.Contains(business, "关闭") {
				continue
			}
			merchantNo := cell(row, columns["商户订单号"])
			tradeNo := cell(row, columns["支付宝交易号"])
			if merchantNo == "" || tradeNo == "" {
				continue
			}
			amount, err := common.ParseYuanToFen(cell(row, amountColumn))
			if err != nil || amount <= 0 {
				continue
			}
			byOrder[merchantNo] = api.PaymentOrder{
				Provider:        Provider,
				ProviderOrderID: merchantNo,
				TradeNo:         tradeNo,
				PaidCents:       amount,
				Currency:        "CNY",
				Status:          "paid",
			}
		}
	}
	if !foundHeader {
		return nil, fmt.Errorf("%w: alipay bill header missing", api.ErrGatewayUnavailable)
	}
	orders := make([]api.PaymentOrder, 0, len(byOrder))
	for _, order := range byOrder {
		orders = append(orders, order)
	}
	return orders, nil
}

func alipayBillFiles(raw []byte) ([][]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return [][]byte{raw}, nil
	}
	files := make([][]byte, 0, len(reader.File))
	var total int64
	for _, file := range reader.File {
		if file.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(file.Name), ".csv") {
			continue
		}
		if file.UncompressedSize64 > common.MaxBillBytes || total+int64(file.UncompressedSize64) > common.MaxBillBytes {
			return nil, fmt.Errorf("%w: alipay bill too large", api.ErrGatewayUnavailable)
		}
		stream, err := file.Open()
		if err != nil {
			return nil, err
		}
		data, readErr := common.ReadLimited(stream, common.MaxBillBytes)
		closeErr := stream.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		total += int64(len(data))
		files = append(files, data)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: alipay bill archive has no CSV", api.ErrGatewayUnavailable)
	}
	return files, nil
}

func decodeGBK(raw []byte) []byte {
	if utf8.Valid(raw) {
		return raw
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(raw)
	if err != nil {
		return raw
	}
	return decoded
}

func readCSV(raw []byte) ([][]string, error) {
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	return reader.ReadAll()
}

func findHeader(rows [][]string, required []string) (int, map[string]int) {
	for index, row := range rows {
		columns := make(map[string]int, len(row))
		for column, value := range row {
			columns[normalizeCell(value)] = column
		}
		ok := true
		for _, field := range required {
			if _, exists := columns[field]; !exists {
				ok = false
				break
			}
		}
		if ok {
			return index, columns
		}
	}
	return -1, nil
}

func firstColumn(columns map[string]int, names ...string) int {
	for _, name := range names {
		if column, ok := columns[name]; ok {
			return column
		}
	}
	return -1
}

func cell(row []string, column int) string {
	if column < 0 || column >= len(row) {
		return ""
	}
	return normalizeCell(row[column])
}

func normalizeCell(value string) string {
	value = strings.TrimSpace(strings.TrimPrefix(value, "\ufeff"))
	value = strings.TrimSpace(strings.TrimPrefix(value, "`"))
	return strings.TrimSpace(strings.TrimPrefix(value, "'"))
}

// compile-time interface check
var _ api.Gateway = (*gateway)(nil)
