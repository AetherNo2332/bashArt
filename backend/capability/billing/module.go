package billing

import (
	"context"
	"encoding/csv"
	"fmt"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/order"
	"bashart/backend/capability/billing/payment"
	"bashart/backend/capability/billing/pricing"
	"bashart/backend/capability/billing/referral"
	"bashart/backend/capability/billing/refund"
	"bashart/backend/capability/billing/wallet"
	"bashart/backend/foundation/errclass"
)

// Module is the billing aggregate. It holds one immutable facade per invariant
// subpackage and implements api.Quoter, api.OrderManager, api.Wallet and
// api.Pay by forwarding, so a use case never reaches a subpackage directly.
type Module struct {
	pricing     *pricing.T
	wallet      *wallet.T
	orders      *order.T
	refunds     *refund.T
	payments    *payment.T
	referrals   *referral.T
	ordersStore api.Orders
}

// New is the only constructor of the billing capability.
func New(deps api.Deps) (*Module, error) {
	if err := validate(deps); err != nil {
		return nil, err
	}
	pricingT, err := pricing.New(pricing.Deps{})
	if err != nil {
		return nil, err
	}
	walletT, err := wallet.New(wallet.Deps{
		Ledger: deps.Ledger,
		Shop:   deps.Shop,
		Now:    deps.Now,
		NewID:  deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	orderT, err := order.New(order.Deps{
		Orders:     deps.Orders,
		Ledger:     deps.Ledger,
		Inspector:  deps.Patrol,
		Now:        deps.Now,
		NewID:      deps.NewID,
		Thresholds: deps.Thresholds,
	})
	if err != nil {
		return nil, err
	}
	refundT, err := refund.New(refund.Deps{
		Orders:     deps.Orders,
		Inspector:  deps.Patrol,
		Refunds:    orderT,
		Backoff:    deps.Backoff,
		Facts:      deps.Facts,
		Now:        deps.Now,
		Thresholds: deps.Thresholds,
	})
	if err != nil {
		return nil, err
	}
	paymentT, err := payment.New(payment.Deps{
		Payments: deps.Payments,
		Shop:     deps.Shop,
		Gateway:  deps.Gateway,
		Patrol:   deps.Patrol,
		Ledger:   deps.Ledger,
		Provider: deps.Provider,
		Now:      deps.Now,
		NewID:    deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	referralT, err := referral.New(referral.Deps{
		Profiles: deps.Profiles,
		Ledger:   deps.Ledger,
		Now:      deps.Now,
		NewID:    deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	return &Module{
		pricing:     pricingT,
		wallet:      walletT,
		orders:      orderT,
		refunds:     refundT,
		payments:    paymentT,
		referrals:   referralT,
		ordersStore: deps.Orders,
	}, nil
}

// validate rejects an incomplete dependency statement before anything is built.
func validate(deps api.Deps) error {
	switch {
	case deps.Ledger == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Ledger is required")
	case deps.Orders == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Orders is required")
	case deps.Patrol == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Patrol is required")
	case deps.Backoff == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Backoff is required")
	case deps.Shop == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Shop is required")
	case deps.Payments == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Payments is required")
	case deps.Gateway == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Gateway is required")
	case deps.Profiles == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Profiles is required")
	case deps.Now == nil || deps.NewID == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Now and api.Deps.NewID are required")
	case deps.Facts == nil:
		return errclass.NewError(errclass.ClassInternal, "billing.wiring", "api.Deps.Facts is required")
	}
	return nil
}

// Quote is the repository-wide pricing entry point; there is no other.
func (m *Module) Quote(ctx context.Context, req api.QuoteRequest) (api.Quote, error) {
	switch req.Capability {
	case "text":
		return m.pricing.QuoteText(req)
	case "video":
		return m.pricing.QuoteVideo(req)
	case "image":
		return m.pricing.QuoteVideo(req)
	default:
		return api.Quote{}, fmt.Errorf("%w: capability %q has no pricing formula", api.ErrInvalidRequest, req.Capability)
	}
}

// Order reads one durable billing order for a consumer's task snapshot. The
// write-side state machine remains OrderManager; this read-only projection lets
// consumers avoid importing billing/store directly.
func (m *Module) Order(ctx context.Context, orderID string) (api.Order, error) {
	if strings.TrimSpace(orderID) == "" {
		return api.Order{}, fmt.Errorf("%w: order_id is required", api.ErrInvalidRequest)
	}
	order, err := m.ordersStore.Get(ctx, orderID)
	if err != nil {
		return api.Order{}, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
	if order.ID == "" {
		return api.Order{}, fmt.Errorf("%w: order %s", api.ErrNotFound, orderID)
	}
	return order, nil
}

// Reserve places a hold and records order_reserve.
func (m *Module) Reserve(ctx context.Context, req api.ReserveRequest) (api.Order, error) {
	cmd := order.Command{
		Kind:           "reserve",
		UserID:         req.UserID,
		Capability:     req.Capability,
		IdempotencyKey: req.IdempotencyKey,
		Microcredits:   req.Microcredits,
		ChargeLimitSet: req.ChargeLimitSet,
		MultiplierBPS:  req.MultiplierBPS,
	}
	cmd.ChargeLimitMicrocredits = req.ChargeLimitMicrocredits
	return m.orders.Apply(ctx, cmd)
}

// MarkRunning records the provider acceptance.
func (m *Module) MarkRunning(ctx context.Context, orderID, providerReqID string) (api.Order, error) {
	return m.orders.Apply(ctx, order.Command{Kind: "running", OrderID: orderID, ProviderReqID: providerReqID})
}

// Settle consumes the actual charge.
func (m *Module) Settle(ctx context.Context, orderID string, actualMicrocredits big.Int) (api.Order, error) {
	return m.orders.Apply(ctx, order.Command{Kind: "settle", OrderID: orderID, Microcredits: actualMicrocredits})
}

// Refund releases part of the held remainder. The order state machine applies
// the transition and enforces the cumulative refund cap; the refund scan can
// only reach the same transition through the same command.
func (m *Module) Refund(ctx context.Context, orderID string, amountMicrocredits big.Int, actorUserID, reason string) (api.Order, error) {
	return m.orders.Refund(ctx, orderID, amountMicrocredits, actorUserID, reason)
}

// MarkUncertain parks the order for human review.
func (m *Module) MarkUncertain(ctx context.Context, orderID, reason string) (api.Order, error) {
	return m.orders.Apply(ctx, order.Command{Kind: "uncertain", OrderID: orderID, Reason: reason})
}

// AdminResolve settles or refunds an uncertain order on an operator's behalf.
func (m *Module) AdminResolve(ctx context.Context, actorUserID, orderID, action string, amountMicrocredits big.Int, note string) (api.Order, error) {
	switch action {
	case "settle":
		return m.orders.Apply(ctx, order.Command{
			Kind:         "settle",
			OrderID:      orderID,
			Microcredits: amountMicrocredits,
			ActorUserID:  actorUserID,
			Reason:       note,
		})
	case "refund":
		return m.Refund(ctx, orderID, amountMicrocredits, actorUserID, note)
	default:
		return api.Order{}, fmt.Errorf("%w: admin action %q is not settle or refund", api.ErrInvalidRequest, action)
	}
}

// Account returns one balance snapshot.
func (m *Module) Account(ctx context.Context, userID string) (api.Account, error) {
	return m.wallet.Account(ctx, userID)
}

// Ledger pages one user's entries; "income" is the seven-type aggregate.
func (m *Module) Ledger(ctx context.Context, userID, entryType string, limit, offset int) ([]api.LedgerEntry, int64, error) {
	return m.wallet.Ledger(ctx, userID, entryType, limit, offset)
}

// Redeem claims one 32-character redeem code.
func (m *Module) Redeem(ctx context.Context, userID, code, clientIP string) (api.Account, error) {
	result, err := m.wallet.Apply(ctx, api.WalletCommand{Kind: "redeem", UserID: userID, Code: code, ClientIP: clientIP})
	if err != nil {
		return api.Account{}, err
	}
	return result.Account, nil
}

// CreateRedeemBatch generates at most 5000 codes.
func (m *Module) CreateRedeemBatch(ctx context.Context, actorUserID string, amountMicrocredits big.Int, count int, note string) (api.RedeemBatch, error) {
	result, err := m.wallet.Apply(ctx, api.WalletCommand{
		Kind:         "batch",
		ActorUserID:  actorUserID,
		Microcredits: amountMicrocredits,
		Count:        count,
		Note:         note,
	})
	if err != nil {
		return api.RedeemBatch{}, err
	}
	return result.Batch, nil
}

// AdminGrant credits (or docks) an administrator adjustment.
func (m *Module) AdminGrant(ctx context.Context, actorUserID, userID string, amountMicrocredits big.Int, memo string) (api.Account, error) {
	result, err := m.wallet.Apply(ctx, api.WalletCommand{
		Kind:         "grant",
		UserID:       userID,
		ActorUserID:  actorUserID,
		Microcredits: amountMicrocredits,
		Note:         memo,
	})
	if err != nil {
		return api.Account{}, err
	}
	return result.Account, nil
}

// CreateOrder starts one top-up checkout.
func (m *Module) CreateOrder(ctx context.Context, userID, productID, idempotencyKey string) (api.PaymentOrder, error) {
	return m.payments.CreateOrder(ctx, userID, productID, idempotencyKey)
}

// HandleNotify credits a paid top-up exactly once.
func (m *Module) HandleNotify(ctx context.Context, notification api.Notification) (api.PaymentOrder, error) {
	return m.payments.HandleNotify(ctx, notification)
}

// Reconcile runs the T+1 comparison of one day.
func (m *Module) Reconcile(ctx context.Context, day string) (api.ReconcileReport, error) {
	return m.payments.Reconcile(ctx, day)
}

// ExportCSV renders the reconciliation rows of one day. Every field is
// sanitized so a spreadsheet cannot evaluate it as a formula.
func (m *Module) ExportCSV(ctx context.Context, day string) ([]byte, error) {
	report, err := m.payments.Reconcile(ctx, day)
	if err != nil {
		return nil, err
	}
	var builder strings.Builder
	writer := csv.NewWriter(&builder)
	rows := make([][]string, 0, len(report.Items)+1)
	rows = append(rows, []string{"day", "kind", "payment_order_id", "detail"})
	for _, item := range report.Items {
		parts := strings.SplitN(item, "|", 3)
		row := []string{report.Day, "", "", ""}
		for i := 0; i < len(parts) && i < 3; i++ {
			row[i+1] = parts[i]
		}
		rows = append(rows, row)
	}
	for _, row := range rows {
		for i := range row {
			row[i] = csvField(row[i])
		}
		if err := writer.Write(row); err != nil {
			return nil, fmt.Errorf("%w: csv row: %v", api.ErrStoreUnavailable, err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("%w: csv flush: %v", api.ErrStoreUnavailable, err)
	}
	return []byte(builder.String()), nil
}

// csvField neutralizes leading characters a spreadsheet would treat as a
// formula (=, +, -, @, tab, carriage return) by prefixing a single quote.
func csvField(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	}
	return value
}

// BindReferral binds one referred user to a referral code.
func (m *Module) BindReferral(ctx context.Context, code, referredUserID string) (string, error) {
	return m.referrals.Bind(ctx, referral.BindRequest{Code: code, ReferredUserID: referredUserID})
}

// ReferralCommission computes and credits the commission of one order.
func (m *Module) ReferralCommission(ctx context.Context, req referral.CommissionRequest) (referral.Amount, error) {
	return m.referrals.Commission(ctx, req)
}

// Patrol is the operations entry point: it counts every in-flight order past
// its capability's patrol clock (15 minutes by default). It is an alarm only.
func (m *Module) Patrol(ctx context.Context, now time.Time) (order.ReviewStats, error) {
	return m.orders.ReviewStale(ctx, now)
}

// ScanRefunds is the automatic refund entry point: it selects orders old
// enough (40 minutes by default), failed without media recovery, not backing
// off and still holding credits.
func (m *Module) ScanRefunds(ctx context.Context, now time.Time) (refund.ScanResult, error) {
	return m.refunds.Scan(ctx, now)
}

// ApplyRefund releases one scanned candidate. Retry state goes to the injected
// Backoff port, so a second instance makes the same decision.
func (m *Module) ApplyRefund(ctx context.Context, req refund.Request) error {
	return m.refunds.Refund(ctx, req)
}
