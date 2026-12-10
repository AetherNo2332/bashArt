package payment

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/model"
)

// StoreTxPort exposes atomic payment operations, never a transaction handle.
// Each write retains the repository's existing lock/CAS/unique-key boundary.
type StoreTxPort interface {
	NotificationStore
	SettingsStore
	ProviderConfigStore
	ExportStore
	TopupProducts(bool) ([]model.TopupProduct, error)
	TopupProduct(string) (*model.TopupProduct, error)
	CreateTopupProduct(*model.TopupProduct) error
	UpdateTopupProduct(string, func(*model.TopupProduct) (*model.TopupProduct, error)) error
	PaymentOrderByIdempotency(string, string) (*model.PaymentOrder, error)
	PaymentOrderForUser(string, string) (*model.PaymentOrder, error)
	CreatePaymentOrderWithProductReservation(*model.PaymentOrder) (*model.PaymentOrder, bool, error)
	SetPaymentOrderCheckout(string, string, string, time.Time) error
	SetPaymentOrderCreateFailure(string, string) error
	ActivePaymentOrderCount(string) (int64, error)
	AdminPaymentOrders(OrderFilter, int, int) ([]model.PaymentOrder, int64, error)
	UsersByIDs([]string) (map[string]model.User, error)
	PendingPaymentNotifications(int) ([]model.PaymentNotification, error)
	ClaimExpiredPaymentOrders(int) ([]model.PaymentOrder, error)
	RestoreClosingPaymentOrder(string, string) error
	PaymentOrdersNeedingQuery(time.Time, int) ([]model.PaymentOrder, error)
	BeginPaymentReconciliation(*model.PaymentReconciliationRun) (*model.PaymentReconciliationRun, bool, error)
	CompletePaymentReconciliation(string, []model.PaymentReconciliationItem, int, int, int) error
	FailPaymentReconciliation(string, string) error
	PaymentReconciliationRun(string) (*model.PaymentReconciliationRun, error)
	PaymentReconciliationRunByDate(string, string) (*model.PaymentReconciliationRun, error)
	AdminPaymentReconciliationRuns(ReconciliationFilter, int, int) ([]model.PaymentReconciliationRun, int64, error)
	PaymentReconciliationItems(string, string, int, int) ([]model.PaymentReconciliationItem, int64, error)
	CreditedPaymentOrdersBetween(string, time.Time, time.Time) ([]model.PaymentOrder, error)
	UnresolvedPaymentOrderCandidateCountOverlapping(string, time.Time, time.Time) (int64, error)
}

// AppDeps are separate host effects. No host service or persistence handle escapes.
type AppDeps struct {
	ExportError         func(error) error
	Store               StoreTxPort
	Registry            *Registry
	RequireAdmin        func(*model.User) error
	AppendAudit         func(*model.User, AuditRecord) error
	CreditsEnabled      func() (bool, error)
	RequireCredits      func() error
	Encrypt             func(string) (string, error)
	Decrypt             func(string) (string, error)
	PluginState         func(string) (bool, error)
	PluginManifest      func(string) (json.RawMessage, bool)
	AfterStorageGranted func(*model.PaymentOrder)
	ReferralCommission  func(*model.PaymentOrder)
	StartWorker         func(func(context.Context)) bool
}

// AuditRecord is the payment audit envelope; Metadata is serialized at the boundary.
type AuditRecord struct {
	Action     string
	TargetType string
	TargetID   string
	Summary    string
	Metadata   json.RawMessage
}
