package assembly

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"bashart/backend/capability/audit"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	billingstore "bashart/backend/capability/billing/store"
	billingsurface "bashart/backend/capability/billing/surface/http"
	"bashart/backend/capability/identity"
	paymentapi "bashart/backend/capability/payment/api"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

// wireBilling adapts the billing store and the KV refund backoff, then mounts
// the billing HTTP surface. Order evidence (Facts) is empty in Slice 1 because
// no task or media capability exists yet: absence of evidence never blocks a
// refund.
//
// The billing surface never parses a credential itself: it receives the same
// sessionUserID and adminActor adapters the assets and admin surfaces use, so
// the live identity session is the only source of a caller or an administrator.
func wireBilling(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), auth *identity.Module, policy *policysettings.Module, audit *audit.Module) (*billing.Module, http.Handler, error) {
	facts := deps.Billing.Facts
	if facts == nil {
		facts = noEvidence
	}
	store, err := billingstore.New(billingstore.Deps{
		DB:       handle,
		Now:      now,
		Location: deps.Billing.Location,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.billing.store", "billing store wiring failed", err)
	}
	module, err := billing.New(billingapi.Deps{
		Ledger:     store,
		Orders:     store,
		Patrol:     store,
		Backoff:    billingBackoff{kv: deps.KV, now: now},
		Shop:       store,
		Audit:      audit,
		Now:        now,
		NewID:      newID,
		Thresholds: billingThresholds(policy, deps.Billing.Thresholds),
		Facts:      facts,
		ModelNames: deps.Billing.ModelNames,
		CostSource: deps.Billing.CostSource,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.billing", "billing module wiring failed", err)
	}
	authorizeAdmin := adminActor(auth)
	handler, err := billingsurface.New(billingsurface.Deps{
		Wallet:         module,
		Orders:         module,
		Admin:          module,
		AdminAccounts:  module,
		MetricsReader:  module,
		OverviewReader: module,
		UserID:         sessionUserID(auth),
		AdminActor: func(r *http.Request) (string, error) {
			return authorizeAdmin(r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.billing.surface", "billing http wiring failed", err)
	}
	return module, handler, nil
}

// billingThresholds resolves the billing clocks and the auto-refund switch.
// The switch is read from policysettings on every scan: a missing, false or
// malformed value fails closed to disabled, so automatic refunds stop unless
// an administrator explicitly enabled them. The optional per-capability
// override still supplies the clocks; the switch always comes from policy.
func billingThresholds(policy *policysettings.Module, override func(string) billingapi.Thresholds) func(string) billingapi.Thresholds {
	return func(capability string) billingapi.Thresholds {
		var thresholds billingapi.Thresholds
		if override != nil {
			thresholds = override(capability)
		}
		thresholds.AutoRefundDisabled = !autoRefundEnabled(policy)
		return thresholds.Normalized()
	}
}

// autoRefundEnabled reads the live auto_refund_enabled switch. An unset key, a
// non-boolean value or a store failure all fail closed (false); the policy
// module's Feature is the one boolean reader, so "invalid" is ErrInvalidValue
// rather than a truthy string.
func autoRefundEnabled(policy *policysettings.Module) bool {
	if policy == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	enabled, err := policy.Feature(ctx, policysettingsapi.KeyAutoRefundEnabled)
	if err != nil {
		return false
	}
	return enabled
}

// billingBackoff keeps the refund retry state in the shared KV: Load/Store/Clear
// behave like Redis SET/GET with an absolute expiry, never a process map. The
// stored value carries both the window end and the consecutive-failure attempt;
// the KV TTL outlives the window by backoffRetention so an elapsed window does
// not erase the attempt counter (the next failure continues doubling where it
// left off instead of restarting at the base delay).
type billingBackoff struct {
	kv  KV
	now func() time.Time
}

// backoffRetention keeps an elapsed backoff record around after its window so
// the attempt count survives until a success clears it.
const backoffRetention = 24 * time.Hour

// backoffRecord is the JSON value stored in the KV for one order.
type backoffRecord struct {
	Until    time.Time `json:"until"`
	Attempts int       `json:"attempts"`
}

func (b billingBackoff) Load(ctx context.Context, key string) (time.Time, int, bool, error) {
	raw, ok, err := b.kv.Get(ctx, key)
	if err != nil || !ok {
		return time.Time{}, 0, false, err
	}
	var record backoffRecord
	if parseErr := json.Unmarshal([]byte(raw), &record); parseErr != nil {
		return time.Time{}, 0, false, errclass.Wrap(errclass.ClassInternal, "assembly.billing.backoff", "stored backoff is not a valid record", parseErr)
	}
	return record.Until, record.Attempts, true, nil
}

func (b billingBackoff) Store(ctx context.Context, key string, until time.Time, attempt int) error {
	encoded, err := json.Marshal(backoffRecord{Until: until.UTC(), Attempts: attempt})
	if err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.billing.backoff", "backoff record encoding failed", err)
	}
	ttl := until.Sub(b.now()) + backoffRetention
	if ttl <= 0 {
		ttl = backoffRetention
	}
	return b.kv.Put(ctx, key, string(encoded), ttl)
}

func (b billingBackoff) Clear(ctx context.Context, key string) error {
	return b.kv.Delete(ctx, key)
}

// billingCreditor adapts the payment idempotent ledger port onto the billing
// ledger. The reference key is "payment:<orderID>"; a repeat call applies
// nothing a second time. Payment owns the checkout and callback; billing owns
// the wallet movement.
type billingCreditor struct{ module *billing.Module }

func (c billingCreditor) CreditTopup(ctx context.Context, credit paymentapi.TopupCredit) (paymentapi.CreditResult, error) {
	result, err := c.module.CreditTopup(ctx, billingapi.TopupEntry{
		UserID:             credit.UserID,
		OrderID:            credit.OrderID,
		ReferenceKey:       credit.ReferenceKey,
		AmountMicrocredits: credit.AmountMicrocredits,
		Memo:               credit.Memo,
	})
	if err != nil {
		return paymentapi.CreditResult{}, err
	}
	return paymentapi.CreditResult{
		AvailableMicrocredits: result.AvailableMicrocredits,
		AlreadyCredited:       result.AlreadyCredited,
	}, nil
}

// noEvidence reports no task/media evidence for any order.
func noEvidence(context.Context, []string) ([]billingapi.Incident, error) { return nil, nil }
