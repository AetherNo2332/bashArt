package api

import (
	"context"
	"time"

	affiliateapi "bashart/backend/capability/affiliate/api"
	billingapi "bashart/backend/capability/billing/api"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// The interfaces below are the persistence and integration ports of the
// capability. They are declared here so assembly/ can implement them once and
// inject them; every invariant subpackage declares a structurally identical
// local interface instead of importing this file (guard G3).

// Payments is the payment_orders persistence seam. State changes are
// conditional updates, so an illegal transition is rejected by the database
// as well as by the state machine.
//
// The ledger landing no longer shares this store's transaction: after a paid
// callback the credit goes through Creditor (the billing ledger), and the order
// is advanced to paid through Advance. A duplicate reference key credits
// nothing a second time; the callback retry and the reconciliation repair can
// re-run that sequence safely.
type Payments interface {
	// Create stores a checkout and reserves one stock unit of its product,
	// returning the stored row with StockReserved set. A replay of the same
	// (user_id, idempotency_key) returns the stored row with created=false. An
	// empty product stock is ErrLimitExceeded.
	Create(ctx context.Context, order PaymentOrder) (PaymentOrder, bool, error)
	// Find returns the payment order a provider reference points at; an
	// unknown reference is reported as the zero PaymentOrder.
	Find(ctx context.Context, provider, providerOrderID string) (PaymentOrder, error)
	// FindByID returns one payment order by its identity; an unknown id is
	// reported as the zero PaymentOrder, exactly like Find.
	FindByID(ctx context.Context, orderID string) (PaymentOrder, error)
	// Advance writes order if its status is still expectedStatus. When the
	// stored row had StockReserved set and order.StockReserved is false, the
	// adapter returns that stock unit to the product.
	Advance(ctx context.Context, order PaymentOrder, expectedStatus string) (PaymentOrder, error)
	// AdvanceThen is Advance plus a callback run inside the same transaction,
	// after the conditional update and the stock release. A non-nil error from
	// the callback rolls the update and the stock release back; a conditional
	// update that matched no row runs no callback. The governance audit append
	// of an administrator write rides here, so a state change and its audit row
	// commit or roll back together.
	AdvanceThen(ctx context.Context, order PaymentOrder, expectedStatus string, then func(tx.Tx) error) (PaymentOrder, error)
	// AdvanceRefunded closes a refunding order into the refunded terminal state,
	// writing the refunded_at/by/reason facts, conditional on the row still being
	// expectedStatus. The then callback (the completion governance entry) rides the
	// same transaction; a non-nil callback error rolls the terminal write back.
	AdvanceRefunded(ctx context.Context, order PaymentOrder, expectedStatus string, then func(tx.Tx) error) (PaymentOrder, error)
	// PaidOn returns the paid orders whose paid update falls on the UTC day
	// (YYYY-MM-DD); the reconciliation compares them against the provider
	// settlements for the same day.
	PaidOn(ctx context.Context, day string) ([]PaymentOrder, error)
	// Expired returns pending orders created at or before the cutoff, oldest
	// first, at most limit rows. The caller closes them and releases stock.
	Expired(ctx context.Context, before time.Time, limit int) ([]PaymentOrder, error)
	// NotificationAttempts returns how many delivery attempts have already
	// failed for the inbox key (provider, event id). A missing row is 0.
	NotificationAttempts(ctx context.Context, provider, eventID string) (int, error)
	// RecordNotificationFailure upserts the durable inbox row keyed by
	// (notification.Provider, notification.EventID) without creating a second
	// row. The row keeps the first insert's id and created_at; provider order
	// id, signature, raw body, attempts and last error are overwritten. A zero
	// nextAttemptAt marks the row exhausted with an empty next_attempt_at;
	// otherwise the row is failed and due at nextAttemptAt. at is the attempt
	// time used for created_at on the first insert.
	RecordNotificationFailure(ctx context.Context, id string, notification Notification, attempts int, nextAttemptAt time.Time, lastError string, at time.Time) error
	// DueNotifications returns the failed inbox rows whose next_attempt_at is
	// at or before now, oldest due first, at most limit rows. Rows with no
	// next attempt (processed or exhausted) and rows not yet due are excluded.
	DueNotifications(ctx context.Context, now time.Time, limit int) ([]Notification, error)
	// MarkNotificationProcessed marks the inbox row processed and clears its
	// retry state (next_attempt_at and last_error) while keeping the attempt
	// count as history.
	MarkNotificationProcessed(ctx context.Context, provider, eventID string) error
	// ListOrders returns one page of payment orders matching the normalized
	// administrator query.
	ListOrders(ctx context.Context, query PaymentOrderQuery) (PaymentOrderPage, error)
	// ListReconciliations returns one page of reconciliation runs matching the
	// normalized administrator query.
	ListReconciliations(ctx context.Context, query ReconciliationQuery) (ReconciliationPage, error)
	// ListReconciliationItems returns one page of the item rows of one run.
	ListReconciliationItems(ctx context.Context, query ReconciliationItemQuery) (ReconciliationItemPage, error)
	// FindReconciliationRun returns one reconciliation run header by its
	// identity; an unknown run id is reported as the zero ReconciliationRun,
	// exactly like FindByID.
	FindReconciliationRun(ctx context.Context, runID string) (ReconciliationRun, error)
	// ExportOrders returns at most limit matching orders for CSV export,
	// ordered like the paged list. The records facade asks for MaxExportRows+1
	// rows so one extra row detects an over-cap export.
	ExportOrders(ctx context.Context, query PaymentOrderQuery, limit int) ([]PaymentOrder, error)
	// ExportReconciliations returns at most limit matching runs for CSV export.
	ExportReconciliations(ctx context.Context, query ReconciliationQuery, limit int) ([]ReconciliationRun, error)
	// ExportReconciliationItems returns at most limit matching item rows for CSV
	// export.
	ExportReconciliationItems(ctx context.Context, query ReconciliationItemQuery, limit int) ([]ReconciliationItem, error)
	// OrderPrincipalByUserIDs aggregates the collected principal (paid_cents) of
	// paid orders, grouped by buyer, for the affiliate marketing projection. An
	// empty batch returns an empty map; the batch size is capped at
	// MaxPrincipalLookupIDs.
	OrderPrincipalByUserIDs(ctx context.Context, userIDs []string) (map[string]int64, error)
	// OrderPrincipalByIDs returns the collected principal (paid_cents) of paid
	// orders, keyed by order id. An empty batch returns an empty map; the batch
	// size is capped at MaxPrincipalLookupIDs.
	OrderPrincipalByIDs(ctx context.Context, orderIDs []string) (map[string]int64, error)
}

// ShopProduct reads the top-up product catalogue.
type ShopProduct interface {
	// Product returns one top-up product. A missing row is reported as the zero Product.
	Product(ctx context.Context, productID string) (Product, error)
	// ListProducts returns one page of the stored catalogue for the
	// administrator read: the same Product DTO the write routes return.
	ListProducts(ctx context.Context, query ProductQuery) (ProductPage, error)
}

// ShopProductWrite is the administrator write seam of the top-up product
// catalogue. It is a distinct capability axis from the ShopProduct read: the
// store owns the topup_products table and the conditional writes, while the
// capability owns validation and audit. The optional then callback runs inside
// the same transaction as the write, so the governance audit entry commits or
// rolls back together with the product row.
type ShopProductWrite interface {
	// CreateProduct stores a new product. Identity is minted by the capability.
	CreateProduct(ctx context.Context, product Product, then func(tx.Tx) error) (Product, error)
	// UpdateProduct replaces an existing product; an unknown id is ErrNotFound.
	UpdateProduct(ctx context.Context, product Product, then func(tx.Tx) error) (Product, error)
	// ActivateProduct flips only the active flag; an unknown id is ErrNotFound.
	ActivateProduct(ctx context.Context, id string, active bool, then func(tx.Tx) error) (Product, error)
}

// ChannelConfigs is the persistence seam of the channel configuration plane.
// It stores only ciphertext: the capability seals secret fields before Save
// and the store never sees a plaintext secret. Every version is an immutable
// row keyed by (channel_id, version); Save appends the next version and leaves
// older rows untouched. The *Then variants run the governance audit callback
// inside the same transaction as the write.
type ChannelConfigs interface {
	// List returns the newest version of every channel that has one.
	List(ctx context.Context) ([]ChannelConfigRecord, error)
	// Get returns the newest version of one channel; an unknown channel is the
	// zero record (ChannelID == "").
	Get(ctx context.Context, channelID string) (ChannelConfigRecord, error)
	// Save appends one immutable version.
	Save(ctx context.Context, record ChannelConfigRecord) (ChannelConfigRecord, error)
	// SaveThen is Save plus a callback run inside the same transaction.
	SaveThen(ctx context.Context, record ChannelConfigRecord, then func(tx.Tx) error) (ChannelConfigRecord, error)
	// GetSettings returns the singleton settings; an unset row is the zero value.
	GetSettings(ctx context.Context) (PaymentSettings, error)
	// SaveSettings stores the singleton settings.
	SaveSettings(ctx context.Context, settings PaymentSettings) (PaymentSettings, error)
	// SaveSettingsThen is SaveSettings plus a callback in the same transaction.
	SaveSettingsThen(ctx context.Context, settings PaymentSettings, then func(tx.Tx) error) (PaymentSettings, error)
}

// ChannelProber tests one channel's wiring with the given decrypted config.
// The concrete adapter lives in assembly/ (it owns transport and the provider
// SDK); payment owns only the result vocabulary. A nil port makes ProbeChannel
// fail closed so a channel is never reported healthy without a real test.
type ChannelProber interface {
	Probe(ctx context.Context, channelID string, config map[string]string) (ChannelProbeResult, error)
}

// Gateway is the payment provider ABI seam (signature verification, checkout
// creation, settlement pulls). The concrete adapter owns transport and retry;
// this capability owns the accounting.
type Gateway interface {
	// Open starts a checkout and returns the provider order id and pay URL.
	Open(ctx context.Context, order PaymentOrder) (providerOrderID, payURL string, err error)
	// Parse verifies the callback signature and normalizes the wire body. A
	// bad signature is ErrSignatureInvalid.
	Parse(ctx context.Context, notification Notification) (Notification, error)
	// Settlements returns the provider-side paid records of one day, each
	// projected onto the provider fields of PaymentOrder.
	Settlements(ctx context.Context, day string) ([]PaymentOrder, error)
	// Query asks the provider for one checkout order's current state, normalized
	// onto the provider fields of PaymentOrder (Status paid/closed/failed/
	// pending, TradeNo, PaidCents, Currency). "The provider has no such order"
	// is the zero PaymentOrder with a nil error, which the caller treats as
	// "not paid". A transport or upstream failure returns an error; the caller
	// maps it onto ErrGatewayUnavailable. An implementation must never invent
	// "paid" and must never report a different provider order than the one it
	// was asked about.
	Query(ctx context.Context, order PaymentOrder) (PaymentOrder, error)
	// Close cancels the provider-side checkout for one order before the local
	// close releases its reserved stock. A channel that has no cancel endpoint
	// returns ErrUnsupported: the caller then proceeds with the local close, as
	// the order was never collected. A transport or upstream failure returns an
	// error; the caller maps it onto ErrGatewayUnavailable and keeps the order
	// pending rather than dropping a payment that may have been collected.
	Close(ctx context.Context, order PaymentOrder) error
}

// Patrol answers the per-user in-flight count and owns the reconciliation run
// claim/lease/finish/fail state machine.
type Patrol interface {
	// ActivePayments counts the user's in-flight top-up orders.
	ActivePayments(ctx context.Context, userID string) (int64, error)
	// ClaimReconciliation takes the day's single run slot in its own committed
	// transaction: the slot reservation survives a later finish failure. A fresh
	// day inserts a running attempt (attempt_count 1); a done/failed day and an
	// expired-lease running row start a new attempt on the same row, replacing the
	// previous batch (latest-attempt-per-day; no history rows are kept). A running
	// row whose lease is still live refuses with ErrReconciliationRunning. The
	// returned claim carries the run identity and attempt count the terminal
	// writes must match.
	ClaimReconciliation(ctx context.Context, day, provider, runID string) (ReconciliationClaim, error)
	// FinishReconciliation closes a held claim as a successful run in one
	// transaction: it re-verifies the claim still owns the running lease, writes
	// the done header, checked/mismatched counts, finished_at, clears the lease
	// and failure record, stores the item rows, and runs the optional then
	// callback (the administrator audit append) on the same transaction. The
	// atomic range is the done header, counts, items and callback only: a
	// callback error rolls back those writes; the committed claim row stays
	// running with its bumped attempt count, the previous attempt is not
	// restored, and the row is retaken later once its lease expires. A claim that
	// no longer matches the row returns ErrReconciliationFenced and must not
	// overwrite a newer attempt.
	FinishReconciliation(ctx context.Context, claim ReconciliationClaim, report ReconcileReport, then func(tx.Tx) error) error
	// FailReconciliation records a held claim as failed, after the same claim
	// verification as FinishReconciliation: status failed, finished_at, lease
	// cleared, the closed-vocabulary failure_code and a truncated safe
	// failure_summary; attempt_count is kept. A mismatched claim returns
	// ErrReconciliationFenced.
	FailReconciliation(ctx context.Context, claim ReconciliationClaim, failureCode, failureSummary string) error
}

// Creditor is the idempotent ledger landing point owned by billing. Payment
// calls it through the contract edge: the port passes the billing api TopupEntry
// and TopupResult types directly, no payment-owned mirror DTO. A repeat call
// with the same ReferenceKey returns the already-credited result and never
// writes a second row, so a callback retry or a reconciliation repair cannot
// double credit.
type Creditor interface {
	CreditTopup(ctx context.Context, credit billingapi.TopupEntry) (billingapi.TopupResult, error)
}

// Reverser is the idempotent top-up reversal landing point owned by billing.
// Payment calls it through the contract edge: the port passes the billing api
// ReversalEntry and ReversalResult types directly, no payment-owned mirror DTO.
// A repeat call with the same ReferenceKey returns the already-reversed result
// and never writes a second row, so a resume retry or a reconciliation repair
// cannot deduct the balance twice.
type Reverser interface {
	ReverseCredits(ctx context.Context, entry billingapi.ReversalEntry) (billingapi.ReversalResult, error)
}

// CommissionSink records the affiliate commission after a paid credits order.
// It is injected by assembly, which adapts this port onto the affiliate
// capability (commission rule and idempotency stay in affiliate). The port
// passes the affiliate api CommissionForOrderRequest type directly over the
// contract edge.
type CommissionSink interface {
	RecordCommission(ctx context.Context, request affiliateapi.CommissionForOrderRequest) error
}

// StorageGrant is the idempotent storage-capacity ledger seam owned by
// capability/storagequota. Payment calls it through the contract edge: the port
// passes the storagequota api IssueGrantRequest type directly, no payment-owned
// mirror DTO. A repeat call with the same reference key returns the already
// issued grant and never writes a second row. The port may stay nil in a wiring
// that does not sell storage products: checkout then refuses storage products
// fail-closed instead of charging for an entitlement nobody grants.
type StorageGrant interface {
	IssueStorageGrant(ctx context.Context, grant storagequotaapi.IssueGrantRequest) (StorageGrantResult, error)
}

// StorageGrantReclaimer is the reclaim half of the storage-capacity ledger
// seam: it reclaims an issued entitlement after a refund or order reversal,
// addressed by the same reference key used at issuance ("payment:<orderID>").
// The port is optional like StorageGrant. Payment owns no refund state machine
// yet, so no payment flow calls it today; assembly binds it onto the
// storagequota by-reference revoke when that path lands. The request carries
// only payment-owned facts, never a storagequota type.
type StorageGrantReclaimer interface {
	RevokeStorageGrant(ctx context.Context, request StorageGrantReclaimRequest) error
}

// Deps is the complete dependency statement of the payment capability: five
// narrow ports plus the injected pure functions and provider name. There is
// no option bag and no post-construction injection.
type Deps struct {
	Payments Payments
	Shop     ShopProduct
	Gateway  Gateway
	Patrol   Patrol
	Creditor Creditor
	// Reverser is the top-up reversal ledger seam. It is optional like the
	// reclaim seam: a nil port makes credits orders refuse their refund at the
	// use site fail-closed instead of deducting a balance nobody reverses.
	Reverser    Reverser
	Commissions CommissionSink
	// StorageGrant is the storage-capacity ledger seam. It is optional: a nil
	// port means storage products stay refused at checkout; the order completion
	// path only reaches it for a product whose kind is storage.
	StorageGrant StorageGrant
	// StorageGrantReclaimer is the storage entitlement reclaim seam. It is
	// optional: a nil port means the not-yet-built refund path cannot reclaim
	// grants. No payment flow consumes it until the refund state machine lands.
	StorageGrantReclaimer StorageGrantReclaimer
	// Audit receives one governance entry for every administrator write that
	// changes state, inside the same transaction as the write. It is the same
	// sink shape billing uses, and capability/audit.Module satisfies it
	// directly, so assembly injects it without an adapter. Required: New fails
	// when it is nil rather than letting a governance action go unaudited.
	Audit auditmodel.Sink

	// ChannelConfigs is the channel-configuration and settings persistence
	// seam. Required: New fails when it is nil so a management plane can never
	// be mounted without a store.
	ChannelConfigs ChannelConfigs
	// ShopProductWrite is the administrator product-write seam. Required: the
	// product write routes need it, and New fails when it is nil.
	ShopProductWrite ShopProductWrite
	// Prober tests a channel's wiring. Optional: a nil port makes ProbeChannel
	// fail closed with ErrGatewayUnavailable.
	Prober ChannelProber
	// CredentialKey is the 32-byte AES-256 key used to seal channel secrets.
	// Required: New fails when it is nil or not credential.KeySize bytes, so a
	// channel configuration is never stored with a weak or absent key.
	CredentialKey []byte

	// Now is injected so every timestamp is deterministic in tests.
	Now func() time.Time
	// NewID mints order, entry and notification identities (UUIDv7 in prod).
	NewID func() (string, error)
	// Provider is the active payment provider name. It is configuration, read
	// once by assembly/ and injected — never a process environment lookup.
	Provider string
}
