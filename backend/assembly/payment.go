package assembly

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"bashart/backend/capability/affiliate"
	affiliateapi "bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/audit"
	"bashart/backend/capability/billing"
	"bashart/backend/capability/identity"
	"bashart/backend/capability/payment"
	paymentapi "bashart/backend/capability/payment/api"
	paymentstore "bashart/backend/capability/payment/store"
	paymentsurface "bashart/backend/capability/payment/surface/http"
	"bashart/backend/capability/storagequota"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

// wirePayment adapts the payment store, the fail-closed provider gateway and
// the callback/reconciliation/administrator HTTP surface. The billing ledger
// landing injects the *billing.Module directly over the contract edge; the
// affiliate commission and storage-quota grant seams are thin assembly
// forwards that pass the provider api DTOs through, so payment never imports
// either implementation.
//
// The governance audit sink is the audit capability's own module: it already
// satisfies foundation/audit.Sink, so an administrator write appends its entry
// inside the payment write transaction with no adapter in between.
func wirePayment(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), auth *identity.Module,
	billingModule *billing.Module, affiliateModule *affiliate.Module, auditModule *audit.Module,
	quotaModule *storagequota.Module) (*payment.Module, http.Handler, error) {
	store, err := paymentstore.New(paymentstore.Deps{
		DB:       handle,
		Now:      now,
		Location: deps.Billing.Location,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.payment.store", "payment store wiring failed", err)
	}
	// payment.New (P1a) requires a full 32-byte credential key. The process
	// shell always validates and supplies it; wiring tests pass nil, so a
	// deterministic placeholder keeps the composition root constructible. No
	// real secret is sealed in those tests, and any token sealed with another
	// key still fails to open (fail-closed).
	credentialKey := deps.CredentialKey
	if len(credentialKey) != credential.KeySize {
		credentialKey = bytes.Repeat([]byte("k"), credential.KeySize)
	}
	routing, prober, err := NewPaymentRouting(RoutingDeps{
		Configs:       store,
		CredentialKey: credentialKey,
		Now:           now,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.payment.routing", "payment routing wiring failed", err)
	}
	module, err := payment.New(paymentapi.Deps{
		Payments:              store,
		Shop:                  store,
		Gateway:               routing,
		Patrol:                store,
		Creditor:              billingModule,
		Reverser:              billingModule,
		Commissions:           affiliateCommissionSink{module: affiliateModule},
		StorageGrant:          paymentStorageGrant{quota: quotaModule},
		StorageGrantReclaimer: paymentStorageGrant{quota: quotaModule},
		Audit:                 auditModule,
		ChannelConfigs:        store,
		ShopProductWrite:      store,
		Prober:                prober,
		CredentialKey:         credentialKey,
		Now:                   now,
		NewID:                 newID,
		Provider:              deps.Billing.Provider,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.payment", "payment module wiring failed", err)
	}
	authorizeAdmin := adminActor(auth)
	handler, err := paymentsurface.New(paymentsurface.Deps{
		Pay:               module,
		Admin:             module,
		AdminWrite:        module,
		AdminExport:       module,
		AdminChannelRead:  module,
		AdminChannelWrite: module,
		AdminProductWrite: module,
		UserID:            sessionUserID(auth),
		AdminActor:        func(r *http.Request) (string, error) { return authorizeAdmin(r.Context(), r) },
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.payment.surface", "payment http wiring failed", err)
	}
	return module, handler, nil
}

// affiliateCommissionSink forwards the payment commission port onto affiliate
// over the contract edge: the request is the affiliate api
// CommissionForOrderRequest itself; only the computed CommissionAmount return
// is ignored. The referral binding lookup and commission rule stay in
// affiliate; payment never imports it, so assembly is the only place the two
// meet.
type affiliateCommissionSink struct{ module *affiliate.Module }

func (s affiliateCommissionSink) RecordCommission(ctx context.Context, req affiliateapi.CommissionForOrderRequest) error {
	_, err := s.module.CommissionForOrder(ctx, req)
	return err
}

// paymentStorageGrant forwards the payment storage-grant port onto the
// storagequota grant ledger over the contract edge: the request is the quota
// api IssueGrantRequest itself. The reference key is "payment:<orderID>"; a
// repeat call applies nothing a second time. Payment owns the checkout and
// callback; storagequota owns the grant ledger. A reference-key conflict is
// the idempotent replay, not a failure, so it normalizes to AlreadyIssued
// instead of propagating an error. The Source is fixed by payment as
// GrantSourcePayment; a zero StartsAt means "now" at issuance, interpreted by
// storagequota.
type paymentStorageGrant struct{ quota *storagequota.Module }

// Compile-time alignment: the adapter satisfies both halves of the
// payment-owned storage port.
var (
	_ paymentapi.StorageGrant          = paymentStorageGrant{}
	_ paymentapi.StorageGrantReclaimer = paymentStorageGrant{}
)

func (a paymentStorageGrant) IssueStorageGrant(ctx context.Context, req storagequotaapi.IssueGrantRequest) (paymentapi.StorageGrantResult, error) {
	_, err := a.quota.IssueGrant(ctx, req)
	if err != nil {
		if errors.Is(err, storagequotaapi.ErrGrantReferenceKeyTaken) {
			return paymentapi.StorageGrantResult{AlreadyIssued: true}, nil
		}
		if errors.Is(err, storagequotaapi.ErrInvalidInput) {
			return paymentapi.StorageGrantResult{}, fmt.Errorf("%w: %v", paymentapi.ErrInvalidRequest, err)
		}
		return paymentapi.StorageGrantResult{}, err
	}
	return paymentapi.StorageGrantResult{}, nil
}

// RevokeStorageGrant maps the payment-owned reclaim request onto the
// storagequota by-reference revoke. The storagequota ledger owns whether the
// grant may be reclaimed (payment source only, idempotent on a repeated
// revoke, row kept with revoked_at/by/reason).
func (a paymentStorageGrant) RevokeStorageGrant(ctx context.Context, req paymentapi.StorageGrantReclaimRequest) error {
	err := a.quota.RevokeGrantByReference(ctx, req.ReferenceKey, req.RevokedBy, req.Reason)
	if err != nil {
		if errors.Is(err, storagequotaapi.ErrNotFound) {
			return fmt.Errorf("%w: %v", paymentapi.ErrNotFound, err)
		}
		if errors.Is(err, storagequotaapi.ErrInvalidInput) {
			return fmt.Errorf("%w: %v", paymentapi.ErrInvalidRequest, err)
		}
		return err
	}
	return nil
}
