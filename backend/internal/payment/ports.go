package payment

import (
	"context"
	"time"

	"yingce/backend/internal/model"
)

// Evidence is the normalized, provider-neutral payment proof persisted with a
// credited order. It mirrors the repository contract without importing the
// persistence layer.
type Evidence struct {
	ProviderTradeNo string
	ProviderStatus  string
	AmountFen       int64
	Currency        string
	PaidAt          time.Time
}

// Runtime is the resolved provider execution context pinned by an order: the
// adapter instance plus the decrypted configuration snapshot whose version
// must match the order.
type Runtime struct {
	Provider Provider
	Config   *model.PaymentProviderConfig
	Values   Config
}

// CreditHooks are the follow-up effects owned by billing consumers. They are
// invoked after the credit transaction commits, never before, and must
// themselves be idempotent because duplicate notifications replay them.
type CreditHooks struct {
	// AfterStorageGranted extends the account storage quota for storage orders.
	AfterStorageGranted func(*model.PaymentOrder)
	// ReferralCommission grants the referral commission for credited orders.
	ReferralCommission func(*model.PaymentOrder)
}

func (h CreditHooks) storage(order *model.PaymentOrder) {
	if h.AfterStorageGranted != nil && order != nil {
		h.AfterStorageGranted(order)
	}
}

func (h CreditHooks) referral(order *model.PaymentOrder) {
	if h.ReferralCommission != nil && order != nil {
		h.ReferralCommission(order)
	}
}

// WalletCreditPort is the single entry point that grants the purchased credits
// or storage after evidence validation. The repository transaction that owns
// the wallet ledger and the storage grant implements it; this package never
// keeps a balance of its own.
type WalletCreditPort interface {
	CompletePaymentOrder(providerID, merchantOrderNo string, evidence Evidence) (*model.PaymentOrder, bool, error)
}

// ResultStore persists order state transitions and provider query evidence.
// internal/repository implements it through an adapter at the composition root.
type ResultStore interface {
	WalletCreditPort
	PaymentOrder(id string) (*model.PaymentOrder, error)
	PaymentOrderByMerchant(providerID, merchantOrderNo string) (*model.PaymentOrder, error)
	MarkPaymentOrderClosed(id, providerStatus string) error
	RecordPaymentQuery(id, providerStatus string) error
}

// OrderStore is the persistence port of order creation.
type OrderStore interface {
	ResultStore
	TopupProduct(id string) (*model.TopupProduct, error)
	ActivePaymentOrderCount(userID string) (int64, error)
}

// NotificationStore is the persistence port of the verified callback inbox.
type NotificationStore interface {
	ResultStore
	PaymentProviderConfig(id string) (*model.PaymentProviderConfig, error)
	SaveVerifiedPaymentNotification(notification *model.PaymentNotification) (bool, error)
	CompletePaymentNotification(id string) error
	RetryPaymentNotification(id, message string, next time.Time) error
}

// SettingsStore persists the payment settings singleton.
type SettingsStore interface {
	SystemSetting(key string) (*model.SystemSetting, error)
	SaveSystemSetting(setting *model.SystemSetting) error
}

// ProviderConfigStore persists immutable provider configuration versions.
type ProviderConfigStore interface {
	LatestPaymentProviderConfig(providerID string) (*model.PaymentProviderConfig, error)
	PaymentOrderCountForProvider(providerID string) (int64, error)
	CreatePaymentProviderConfig(config *model.PaymentProviderConfig) error
}

// OrderFilter is the normalized, validated admin order export filter.
type OrderFilter struct {
	Status     string
	Keyword    string
	ProviderID string
	TimeField  string
	From       time.Time
	Until      time.Time
}

// ReconciliationFilter is the normalized admin reconciliation filter. Dates
// stay as strings because the repository compares the stored bill_date text.
type ReconciliationFilter struct {
	ProviderID string
	Status     string
	From       string
	To         string
}

// ExportStore is the read-only port used by CSV exports. Implementations must
// run each export in a single consistent snapshot.
type ExportStore interface {
	PaymentOrders(ctx context.Context, filter OrderFilter, limit int) ([]model.PaymentOrder, map[string]model.User, error)
	ReconciliationRuns(ctx context.Context, filter ReconciliationFilter, limit int) ([]model.PaymentReconciliationRun, error)
	ReconciliationItems(ctx context.Context, runID, result string, limit int) (model.PaymentReconciliationRun, []model.PaymentReconciliationItem, error)
}

// ReconciliationStore persists reconciliation recovery transitions.
type ReconciliationStore interface {
	PaymentOrderByMerchant(providerID, merchantOrderNo string) (*model.PaymentOrder, error)
	CompletePaymentOrder(providerID, merchantOrderNo string, evidence Evidence) (*model.PaymentOrder, bool, error)
}
