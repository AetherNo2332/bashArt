package payment

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/model"
)

type PaymentProviderView struct {
	ID                string `json:"id"`
	PluginID          string `json:"pluginId"`
	Name              string `json:"name"`
	Icon              string `json:"icon"`
	CheckoutMode      string `json:"checkoutMode"`
	Enabled           bool   `json:"enabled"`
	PluginEnabled     bool   `json:"pluginEnabled"`
	Configured        bool   `json:"configured"`
	CloseAfterMinutes int    `json:"closeAfterMinutes"`
	// SettlementCurrency 和 Methods 只在用户端渠道列表中返回。
	SettlementCurrency string              `json:"settlementCurrency,omitempty"`
	Methods            []PaymentMethodView `json:"methods,omitempty"`
}

type PaymentMethodView = Method

type AdminPaymentProviderView struct {
	PaymentProviderView
	ConfigID         string            `json:"configId,omitempty"`
	ConfigEnabled    bool              `json:"configEnabled"`
	Version          int64             `json:"version"`
	Values           map[string]string `json:"values"`
	SecretConfigured map[string]bool   `json:"secretConfigured"`
	ConfigFields     json.RawMessage   `json:"configFields"`
	UpdatedAt        *time.Time        `json:"updatedAt,omitempty"`
}

type UpdatePaymentProviderConfigRequest struct {
	Enabled           bool              `json:"enabled"`
	CloseAfterMinutes int               `json:"closeAfterMinutes"`
	Values            map[string]string `json:"values"`
}

type CreatePaymentOrderRequest struct {
	ProductID  string `json:"productId"`
	ProviderID string `json:"providerId"`
	// Method 是渠道内的支付方式 ID；渠道只启用一种方式时可留空。
	Method         string `json:"method"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type PaymentCheckoutView struct {
	Mode      string     `json:"mode"`
	Value     string     `json:"value,omitempty"`
	URL       string     `json:"url,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

type PaymentOrderView struct {
	ID                  string                   `json:"id"`
	UserID              string                   `json:"userId,omitempty"`
	MerchantOrderNo     string                   `json:"merchantOrderNo"`
	ProductID           string                   `json:"productId"`
	ProductName         string                   `json:"productName"`
	ProductKind         model.TopupProductKind   `json:"productKind"`
	ProviderID          string                   `json:"providerId"`
	PaymentMethod       string                   `json:"paymentMethod,omitempty"`
	AmountFen           int64                    `json:"amountFen"`
	Currency            string                   `json:"currency"`
	ChargeAmountFen     int64                    `json:"chargeAmountFen"`
	ChargeCurrency      string                   `json:"chargeCurrency"`
	ExchangeRate        string                   `json:"exchangeRate,omitempty"`
	CreditsMicrocredits int64                    `json:"creditsMicrocredits"`
	StorageBytes        int64                    `json:"storageBytes,omitempty"`
	StorageDurationDays int                      `json:"storageDurationDays,omitempty"`
	Status              model.PaymentOrderStatus `json:"status"`
	ProviderStatus      string                   `json:"providerStatus,omitempty"`
	ProviderTradeNo     string                   `json:"providerTradeNo,omitempty"`
	Checkout            PaymentCheckoutView      `json:"checkout"`
	ExpiresAt           time.Time                `json:"expiresAt"`
	ProviderPaidAt      *time.Time               `json:"providerPaidAt,omitempty"`
	CreditedAt          *time.Time               `json:"creditedAt,omitempty"`
	ClosedAt            *time.Time               `json:"closedAt,omitempty"`
	CreatedAt           time.Time                `json:"createdAt"`
	UpdatedAt           time.Time                `json:"updatedAt"`
}

type AdminPaymentOrderPage struct {
	Orders []AdminPaymentOrderView `json:"orders"`
	Total  int64                   `json:"total"`
	Page   int                     `json:"page"`
	Limit  int                     `json:"pageSize"`
}

type AdminPaymentOrderUser struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

type AdminPaymentOrderView struct {
	PaymentOrderView
	User *AdminPaymentOrderUser `json:"user"`
}

const (
	PaymentPluginWeChatNative = PluginWeChatNative
	PaymentPluginAlipayPage   = PluginAlipayPage
	PaymentPluginXunHuPay     = PluginXunHuPay
	PaymentPluginZhiFuFM      = PluginZhiFuFM
	PaymentPluginEpay         = PluginEpay
	PaymentProviderWeChat     = ProviderWeChat
	PaymentProviderAlipay     = ProviderAlipay
	PaymentProviderXunHuPay   = ProviderXunHuPay
	PaymentProviderZhiFuFM    = ProviderZhiFuFM
	PaymentProviderEpay       = ProviderEpay
)
