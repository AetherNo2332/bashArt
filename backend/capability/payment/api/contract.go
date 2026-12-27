// Package api is the only public surface of capability/payment: the top-up
// checkout, the provider callback accounting and the T+1 reconciliation. The
// wallet ledger, usage orders, pricing snapshots and redeem codes stay in
// billing; affiliate binding and commission rules live in capability/affiliate,
// reached through the assembly-injected Creditor and CommissionSink ports.
//
// Money never appears as float64 in this capability. Every amount is an
// integer number of microcredits carried in int64; 1_000_000 microcredits is
// one credit.
package api

import (
	"context"
	"time"
)

// MaxActiveOrdersPerUser is the per-user in-flight checkout cap.
const MaxActiveOrdersPerUser = 5

// Order reversal lifecycle statuses. The paid -> refunding -> refunded axis is
// the administrator refund; the other checkout lifecycle states live with the
// checkout invariant. refunding is the intermediate state while the issued
// entitlement is being reclaimed: a reclaim failure leaves the order there so
// a later retry resumes the reversal instead of starting over.
const (
	OrderStatusRefunding = "refunding"
	OrderStatusRefunded  = "refunded"
)

// MaxNotifyBodyBytes is the callback body cap: anything above it is refused
// before a signature is even checked.
const MaxNotifyBodyBytes = 1 << 20

// MaxExportRows is the CSV export cap shared by the daily reconciliation
// report and the three administrator exports (orders, reconciliation runs and
// reconciliation items): a query matching more rows is refused with
// ErrLimitExceeded instead of writing an unbounded file.
const MaxExportRows = 10000

// Admin list pagination bounds. A zero page or page_size takes the default;
// a negative value or a page_size above MaxPageSize is ErrInvalidRequest.
const (
	DefaultPageSize = 30
	MaxPageSize     = 100
)

// Pay owns the top-up checkout, the provider callback and the T+1
// reconciliation report. It is the contract the module root implements; a use
// case never reaches a payment subpackage directly.
type Pay interface {
	// CreateOrder starts a top-up checkout. At most MaxActiveOrdersPerUser
	// orders may be in flight per user.
	CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (PaymentOrder, error)
	// HandleNotify credits a paid top-up exactly once per payment order.
	HandleNotify(ctx context.Context, notification Notification) (PaymentOrder, error)
	// Reconcile compares one day of provider settlements with the ledger.
	Reconcile(ctx context.Context, day string) (ReconcileReport, error)
}

// AdminRead is the administrator read model of the payment capability: the
// paginated order list, the reconciliation run list, the item rows of one run
// and the paginated top-up product catalogue. It is a separate capability axis
// from Pay (which owns the write and callback path); the module root implements
// both.
type AdminRead interface {
	ListOrders(ctx context.Context, query OrderQuery) (OrderPage, error)
	ListReconciliations(ctx context.Context, query ReconciliationQuery) (ReconciliationPage, error)
	ListReconciliationItems(ctx context.Context, query ReconciliationItemQuery) (ReconciliationItemPage, error)
	// ListProducts returns one page of the stored top-up products. It is the
	// read counterpart of AdminProductWrite and returns the same Product DTO.
	ListProducts(ctx context.Context, query ProductQuery) (ProductPage, error)
}

// AdminExport is the administrator CSV export axis: the unpaged order, run and
// item rows behind the same filters as the paged AdminRead, capped at
// MaxExportRows and rendered formula-injection safe. Page and page_size are
// ignored. The export is a read-only projection: it changes no order and writes
// no audit entry.
type AdminExport interface {
	// ExportOrdersCSV renders the matching payment orders for CSV export.
	ExportOrdersCSV(ctx context.Context, query OrderQuery) ([]byte, error)
	// ExportReconciliationsCSV renders the matching reconciliation runs for CSV export.
	ExportReconciliationsCSV(ctx context.Context, query ReconciliationQuery) ([]byte, error)
	// ExportReconciliationItemsCSV renders the matching reconciliation item rows
	// of one run for CSV export. An unknown run is ErrNotFound and a run whose
	// status is not "done" is ErrIllegalTransition.
	ExportReconciliationItemsCSV(ctx context.Context, query ReconciliationItemQuery) ([]byte, error)
}

// AdminWrite is the administrator write axis of the payment capability: run the
// reconciliation of one day by hand, ask the provider for the current state of
// one order, and close one unpaid order. It is a separate axis from AdminRead
// (paged control plane) and from Pay (trusted in-process checkout/callback
// path): every method takes the live administrator actor resolved by the
// surface, re-validates it, reuses the one set of checkout rules (evidence
// gate, once-only credit, the pending -> paid/closed state machine, stock
// release) and records a governance audit entry for every state change. A
// method that changes nothing (an already terminal order, a provider still
// reporting pending, an unknown provider order) writes no audit entry. No
// client-supplied idempotency key exists: the actions are idempotent by
// construction (day-keyed upsert, payment:<orderID> ledger key, conditional
// status update).
type AdminWrite interface {
	// RunReconciliation compares one day of the settlements of one provider
	// against the stored orders and replaces the day's stored run. The provider
	// selects which channel's settlements are pulled; an empty provider falls
	// back to the configured active provider. It applies the same classification
	// and MaxExportRows bound as Pay.Reconcile; the actor is audited in the same
	// transaction as the run header and its items. The run is claim/finish in
	// two committed transactions: the claim is the committed slot reservation;
	// a finish whose audit callback fails rolls back only the finish's done
	// header, counts and items, leaves the running claim in place (bumped
	// attempt, no restored previous batch), and the row is retaken after the
	// lease expires.
	RunReconciliation(ctx context.Context, actorUserID, day, provider string) (ReconcileReport, error)
	// QueryOrder asks the provider for the current state of one order and
	// applies the same evidence, credit and close rules as the callback. A
	// terminal order is returned unchanged without asking the provider. A
	// provider that is not wired, or a transport failure, fails closed with
	// ErrGatewayUnavailable and leaves the order pending.
	QueryOrder(ctx context.Context, actorUserID, orderID string) (PaymentOrder, error)
	// CloseOrder queries the provider first: paid evidence credits the order,
	// closed evidence closes it, explicit "not paid / unknown to the provider"
	// closes it locally and releases its stock, and an unavailable provider
	// refuses the close (fail-closed) instead of dropping a payment. A terminal
	// order is returned unchanged.
	CloseOrder(ctx context.Context, actorUserID, orderID string) (PaymentOrder, error)
	// RefundOrder reverses one fully paid order. A storage product order has its
	// issued entitlement reclaimed through the storage seam; a credits product
	// order is refused until the billing top-up reversal port exists. The paid ->
	// refunding -> refunded state machine is idempotent: a refunded order replays
	// as the original receipt without a second reclaim or audit entry; a retry of
	// a failed reclaim resumes the order already in refunding. The whole order is
	// refunded; no partial amount is accepted.
	RefundOrder(ctx context.Context, actorUserID, orderID string, req RefundOrderRequest) (PaymentOrder, error)
}

// AdminChannelRead is the channel-configuration read axis: the manifest-derived
// catalog, the masked current configuration of every channel and of one
// channel, and the singleton currency/rate settings. It is a separate axis
// from the order/reconciliation reads (AdminRead) because it owns a different
// invariant: declarations come only from manifests and secrets never leave the
// capability in plaintext.
type AdminChannelRead interface {
	// ListChannelCatalog returns the declarations of the installed channels,
	// derived from their manifests. Field values are never populated.
	ListChannelCatalog(ctx context.Context) ([]ChannelCatalogView, error)
	// ListChannelConfigs returns the masked current configuration of every
	// channel that has a persisted version.
	ListChannelConfigs(ctx context.Context) ([]ChannelConfigView, error)
	// GetChannelConfig returns one channel's masked configuration. An unknown
	// channel is ErrChannelNotFound.
	GetChannelConfig(ctx context.Context, channelID string) (ChannelConfigView, error)
	// GetPaymentSettings returns the singleton currency/rate settings.
	GetPaymentSettings(ctx context.Context) (PaymentSettings, error)
}

// AdminChannelWrite is the channel-configuration write axis: persist a new
// immutable configuration version, flip a channel's enabled flag, probe its
// wiring and update the singleton settings. Every method takes the live
// administrator actor resolved by the surface, validates it, and appends a
// governance audit entry inside the same transaction as the state change.
type AdminChannelWrite interface {
	// SaveChannelConfig persists a new immutable version of one channel's
	// configuration. Secret fields are sealed with a per-field association; an
	// empty secret value keeps the previous version's sealed value.
	SaveChannelConfig(ctx context.Context, actorUserID string, w ChannelConfigWrite) (ChannelConfigView, error)
	// EnableChannel flips a channel's enabled flag in a new version. A
	// channel whose required fields are not configured cannot be enabled.
	EnableChannel(ctx context.Context, actorUserID, channelID string, enabled bool) (ChannelConfigView, error)
	// ProbeChannel tests one channel's wiring. A nil prober fails closed with
	// ErrGatewayUnavailable; the probe never changes stored state.
	ProbeChannel(ctx context.Context, actorUserID, channelID string) (ChannelProbeResult, error)
	// UpdatePaymentSettings validates and stores the singleton currency/rate.
	UpdatePaymentSettings(ctx context.Context, actorUserID string, w PaymentSettingsWrite) (PaymentSettings, error)
}

// AdminProductWrite is the administrator top-up product write axis. It reuses
// the existing topup_products table and Product DTO; it validates the required
// fields and records a governance audit entry for each state change.
type AdminProductWrite interface {
	CreateProduct(ctx context.Context, actorUserID string, p Product) (Product, error)
	UpdateProduct(ctx context.Context, actorUserID string, p Product) (Product, error)
	ActivateProduct(ctx context.Context, actorUserID, id string, active bool) (Product, error)
}

// MaxPrincipalLookupIDs bounds one principal read's IN lookup: a batch above the
// cap is refused instead of building an unbounded statement.
const MaxPrincipalLookupIDs = 1000

// PrincipalReader is the read-only projection of collected order principal
// (money actually collected, in cents) for the affiliate marketing projection.
// It exposes no write surface and no ledger row; the marketing domain projects
// these facts at read time and keeps no principal column of its own.
type PrincipalReader interface {
	// OrderPrincipalByUserIDs aggregates the collected principal of paid orders,
	// grouped by buyer. A user with no paid order has no entry.
	OrderPrincipalByUserIDs(ctx context.Context, userIDs []string) (map[string]int64, error)
	// OrderPrincipalByIDs returns the collected principal of one paid order
	// each, keyed by order id. An unknown or unpaid order has no entry.
	OrderPrincipalByIDs(ctx context.Context, orderIDs []string) (map[string]int64, error)
}

// OrderQuery filters the administrator payment orders list. Status and
// Provider are exact matches; Keyword is a substring match on id, trade_no,
// provider_order_id or user_id; TimeField selects the timestamp range column
// ("created" | "paid" | "credited", empty means "created"); From and To are
// inclusive YYYY-MM-DD business-day bounds.
type OrderQuery struct {
	Status    string `json:"status,omitempty"`
	Keyword   string `json:"keyword,omitempty"`
	Provider  string `json:"provider,omitempty"`
	TimeField string `json:"time_field,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	Page      int    `json:"page,omitempty"`
	PageSize  int    `json:"page_size,omitempty"`
}

// OrderPage is one page of payment orders.
type OrderPage struct {
	Orders   []PaymentOrder `json:"orders"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

// ReconciliationQuery filters the reconciliation runs list. Status and Provider
// are exact matches; From and To are inclusive YYYY-MM-DD bounds on the run day.
type ReconciliationQuery struct {
	Status   string `json:"status,omitempty"`
	Provider string `json:"provider,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
}

// ReconciliationRun is one stored reconciliation run header. The day owns at
// most one row; AttemptCount counts how many claims that row has absorbed, and
// the lease/terminal/failure fields describe the current attempt.
type ReconciliationRun struct {
	ID             string    `json:"id"`
	Day            string    `json:"day"`
	Provider       string    `json:"provider"`
	Status         string    `json:"status"`
	Checked        int64     `json:"checked"`
	Mismatched     int64     `json:"mismatched"`
	AttemptCount   int64     `json:"attempt_count"`
	StartedAt      time.Time `json:"started_at"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
	FinishedAt     time.Time `json:"finished_at"`
	FailureCode    string    `json:"failure_code"`
	FailureSummary string    `json:"failure_summary"`
	CreatedAt      time.Time `json:"created_at"`
}

// ReconciliationPage is one page of reconciliation runs.
type ReconciliationPage struct {
	Runs     []ReconciliationRun `json:"runs"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
}

// ReconciliationItem is one stored reconciliation item row. Kind is one of
// the api.ResultKind closed vocabulary.
type ReconciliationItem struct {
	ID             string    `json:"id"`
	RunID          string    `json:"run_id"`
	PaymentOrderID string    `json:"payment_order_id"`
	Kind           string    `json:"kind"`
	Detail         string    `json:"detail"`
	CreatedAt      time.Time `json:"created_at"`
}

// ReconciliationItemQuery filters the item rows of one run. RunID is required;
// Result is an exact kind filter (empty means every kind), one of api.ResultKind.
type ReconciliationItemQuery struct {
	RunID    string `json:"run_id,omitempty"`
	Result   string `json:"result,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
}

// ReconciliationItemPage is one page of reconciliation items.
type ReconciliationItemPage struct {
	Items    []ReconciliationItem `json:"items"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}

// Maintenance is the narrow operational surface the scheduler reaches. The
// module root keeps the public maintenance methods; internal subpackages do
// not leak their own result types through these signatures.
type Maintenance interface {
	// RetryPaymentNotifications replays due failed callbacks at now, at most
	// limit rows. The first return value is the number of rows processed to a
	// terminal state.
	RetryPaymentNotifications(ctx context.Context, now time.Time, limit int) (int, error)
	// CloseExpiredOrders closes unpaid checkouts older than the payment window
	// and returns their reserved stock. It returns the number closed.
	CloseExpiredOrders(ctx context.Context, now time.Time, limit int) (int, error)
}

// PaymentOrder is one top-up checkout.
type PaymentOrder struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id"`
	ProductID string `json:"product_id"`
	// ProductName is the catalogue product name copied onto the order line at
	// checkout. It is a snapshot: a later catalogue rename never rewrites an
	// existing order, so the order always shows the name the buyer saw.
	ProductName     string `json:"product_name"`
	Provider        string `json:"provider"`
	ProviderOrderID string `json:"provider_order_id"`
	// TradeNo is the provider-side transaction number of a paid top-up. It is
	// required for a paid callback and unique per provider while non-empty.
	TradeNo string `json:"trade_no"`
	// AmountCents is the order price in cents. PaidCents is what the provider
	// actually collected; a paid callback must report exactly AmountCents.
	AmountCents int64  `json:"amount_cents"`
	PaidCents   int64  `json:"paid_cents"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	// CreditedMicrocredits is the microcredit value granted on this product.
	CreditedMicrocredits int64     `json:"credited_microcredits"`
	StockReserved        bool      `json:"stock_reserved"`
	IdempotencyKey       string    `json:"idempotency_key"`
	PayURL               string    `json:"pay_url"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
	// PaidAt is when the order reached the paid state. Zero on rows written
	// before the column existed; the reconciliation PaidOn selector falls back
	// to UpdatedAt for those rows.
	PaidAt time.Time `json:"paid_at"`
	// CreditedAt is when the top-up credit landed in the ledger. It stays zero
	// for a paid product that carries no credits.
	CreditedAt time.Time `json:"credited_at"`
	// RefundedAt is when the order reached the refunded terminal state; zero on a
	// non-refunded order. RefundedBy records the administrator actor that ran the
	// refund; RefundReason is the optional free-form audit note carried on the
	// reversal. They stay empty while the order is refunding.
	RefundedAt   time.Time `json:"refunded_at"`
	RefundedBy   string    `json:"refunded_by"`
	RefundReason string    `json:"refund_reason"`
}

// Product entitlement duration modes. The vocabulary lives here so the
// catalogue, the product write validation and the read DTO share one source.
const (
	// DurationModeDays grants the storage entitlement for StorageDays days. It is
	// the legacy shape: positive bytes and positive days.
	DurationModeDays = "days"
	// DurationModePermanent grants the storage entitlement with no expiry:
	// positive bytes and StorageDays = 0.
	DurationModePermanent = "permanent"
)

// Product is one top-up product. Kind is "credits" (empty means credits for
// rows written before the column existed) or "storage"; storage products carry
// the entitlement bytes, duration in days and the per-user purchase cap.
// PerUserLimit 0 means no extra per-user cap beyond the stock.
type Product struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	DurationMode string `json:"duration_mode"`
	Microcredits int64  `json:"microcredits"`
	PriceCents   int64  `json:"price_cents"`
	Currency     string `json:"currency"`
	Stock        int64  `json:"stock"`
	Active       bool   `json:"active"`
	StorageBytes int64  `json:"storage_bytes"`
	StorageDays  int64  `json:"storage_days"`
	PerUserLimit int64  `json:"per_user_limit"`
}

// ProductQuery filters the administrator product list. Keyword is a literal
// substring match on id or name; Active is an exact flag match when set and nil
// means both the active and the inactive products. Page and PageSize follow the
// shared admin pagination bounds.
type ProductQuery struct {
	Keyword  string `json:"keyword,omitempty"`
	Active   *bool  `json:"active,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
}

// ProductPage is one page of top-up products.
type ProductPage struct {
	Products []Product `json:"products"`
	Total    int64     `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"page_size"`
}

// Notification is a provider callback. Raw is the untouched body; Signature is
// whatever the provider signed with. Status is the normalized provider status
// ("paid", "closed", "failed"), filled by the Gateway parser.
//
// Attempts, NextAttemptAt and LastError are the durable inbox retry state read
// back from payment_notifications. They are zero on a notification as it
// arrives from the provider; the maintenance retry reads a failed inbox row
// into a Notification to replay the same callback body.
type Notification struct {
	Provider        string
	EventID         string
	ProviderOrderID string
	// TradeNo is the provider-side transaction number. It is required on a
	// paid callback.
	TradeNo    string
	Signature  string
	PaidCents  int64
	Currency   string
	Status     string
	Raw        []byte
	ReceivedAt time.Time
	// Attempts is how many delivery attempts have failed for this inbox row.
	Attempts int
	// NextAttemptAt is when a failed row becomes due again. The zero time means
	// no retry remains (the row is exhausted).
	NextAttemptAt time.Time
	// LastError is the truncated text of the most recent failure.
	LastError string
}

// ReconcileReport is the T+1 result. Items are "kind|payment_order_id|detail"
// rows, already classified for the operator. Provider is the channel the run
// compared; it is stored on the run header alongside the report.
type ReconcileReport struct {
	Day        string   `json:"day"`
	Provider   string   `json:"provider"`
	RunID      string   `json:"run_id"`
	Checked    int64    `json:"checked"`
	Mismatched int64    `json:"mismatched"`
	Items      []string `json:"items"`
}

// ReconciliationRunRequest is the administrator body that runs one manual
// reconciliation: the business day and an optional provider. The actor comes
// from the live session, never from the request body. An empty provider falls
// back to the configured active channel.
type ReconciliationRunRequest struct {
	Day      string `json:"day"`
	Provider string `json:"provider,omitempty"`
}

// ProductActiveRequest is the administrator body that flips one product's
// active flag. The product id comes from the path, never from the body.
type ProductActiveRequest struct {
	Active bool `json:"active"`
}

// RefundOrderRequest is the administrator body that reverses one fully paid
// order. The actor and the order id come from the live session and the route,
// never from the body. Reason is an optional free-form audit note; the whole
// order is refunded, so no amount field exists.
type RefundOrderRequest struct {
	Reason string `json:"reason,omitempty"`
}

// TopupCredit is the idempotent ledger landing point a paid top-up calls
// through. The reference key is "payment:<orderID>": a repeat call with the
// same key returns the already-credited result and never writes a second row.
//
// This DTO is payment-owned: the billing adapter translates it onto the
// billing ledger entry. Payment does not reference billing api types.
type TopupCredit struct {
	UserID       string
	OrderID      string
	ReferenceKey string
	// AmountMicrocredits is the credited microcredit value (product value).
	AmountMicrocredits int64
	Memo               string
}

// CreditResult is the outcome of a top-up credit. AlreadyCredited is true when
// the reference key was recorded by an earlier call.
type CreditResult struct {
	AvailableMicrocredits int64
	AlreadyCredited       bool
}

// CommissionRequest is one affiliate commission to record after a paid credits
// order. The seam is injected by assembly, which adapts this port onto the
// affiliate capability; payment never imports affiliate, and the affiliate
// rule (binding lookup, rate, idempotency) stays there.
type CommissionRequest struct {
	ReferredUserID   string
	OrderID          string
	BaseMicrocredits int64
}

// StorageGrantRequest is one storage-capacity entitlement to land after a paid
// storage product order. Its field vocabulary mirrors the storagequota
// IssueGrantRequest contract; the assembly seam maps it onto the storagequota
// grant ledger (payment does not import storagequota api types). The reference
// key is "payment:<orderID>": a repeat call with the same key finds the
// already issued grant and writes nothing a second time, so a callback retry or
// a reconciliation repair cannot double-issue capacity.
type StorageGrantRequest struct {
	UserID         string
	Source         string
	PaymentOrderID string
	ProductID      string
	ProductName    string
	Bytes          int64
	DurationDays   int64
	Note           string
	ReferenceKey   string
	CreatedBy      string
}

// StorageGrantResult reports whether the entitlement was already issued under
// the same reference key.
type StorageGrantResult struct {
	AlreadyIssued bool
}

// StorageGrantReclaimRequest identifies one issued entitlement to reclaim
// after a refund or order reversal. The reference key mirrors the issuance key
// ("payment:<orderID>"); RevokedBy and Reason record the reclaim actor. This
// DTO is payment-owned: the assembly adapter translates it onto the
// storagequota by-reference revoke contract; payment does not import
// storagequota api types.
type StorageGrantReclaimRequest struct {
	ReferenceKey string
	RevokedBy    string
	Reason       string
}
