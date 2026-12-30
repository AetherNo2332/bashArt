// Package storagequota is the storage-capacity capability: the grant ledger,
// effective/used capacity, reservation admission, the grace clock and the
// user/admin read models. It never imports assets, payment, account or admin
// implementations; every external fact arrives through the api.Deps ports.
package storagequota

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/capability/storagequota/grant"
	"bashart/backend/capability/storagequota/policy"
	"bashart/backend/capability/storagequota/quota"
	"bashart/backend/foundation/id"
)

// Module is the capability facade. It composes the quota invariant, the policy
// facade and the ledger persistence port; mutable facts stay behind the
// injected store.
type Module struct {
	quota  *quota.T
	store  api.Store
	policy *policy.T
	grant  *grant.T
	now    func() time.Time
	newID  func() (string, error)
}

// Compile-time contract assertions.
var (
	_ api.QuotaReader       = (*Module)(nil)
	_ api.GrantReader       = (*Module)(nil)
	_ api.GrantAdmin        = (*Module)(nil)
	_ api.ReservationBooker = (*Module)(nil)
	_ api.StorageQuotaPolicyAdmin = (*Module)(nil)
)

// New validates the dependency statement and freezes the module.
func New(deps api.Deps) (*Module, error) {
	if deps.Store == nil {
		return nil, fmt.Errorf("storagequota: Store port is required")
	}
	if deps.Now == nil {
		return nil, fmt.Errorf("storagequota: Now clock is required")
	}
	pf, err := policy.New(policy.Deps{
		Store:        deps.Policy,
		PlanResolver: deps.PlanResolver,
	})
	if err != nil {
		return nil, err
	}
	gt, err := grant.New(grant.Deps{})
	if err != nil {
		return nil, err
	}
	newID := deps.NewID
	if newID == nil {
		gen, err := id.New(id.Deps{Now: deps.Now, Rand: rand.Reader})
		if err != nil {
			return nil, fmt.Errorf("storagequota: id generator: %w", err)
		}
		newID = gen.UUIDv4
	}
	var exclusion func(ctx context.Context, userID string) (int64, error)
	if deps.Exclusion != nil {
		exclusion = deps.Exclusion.UserScopeBoundBytes
	}
	q, err := quota.New(quota.Deps{
		Rows:           deps.Store,
		Now:            deps.Now,
		NewID:          newID,
		Policy:         pf,
		ExcludedBytes:  exclusion,
	})
	if err != nil {
		return nil, err
	}
	return &Module{
		quota:  q,
		store:  deps.Store,
		policy: pf,
		grant:  gt,
		now:    deps.Now,
		newID:  newID,
	}, nil
}

// Status reads the quota read model for one account.
func (m *Module) Status(ctx context.Context, userID string) (api.QuotaStatus, error) {
	return m.quota.Status(ctx, userID)
}

// ListMyGrants reads the caller's own ledger.
func (m *Module) ListMyGrants(ctx context.Context, userID string) ([]api.StorageGrant, error) {
	if userID == "" {
		return nil, api.ErrInvalidInput
	}
	grants, err := m.store.ListGrants(ctx, userID)
	if err != nil {
		return nil, err
	}
	return grants, nil
}

// StorageOverview reads one account's admin storage model.
func (m *Module) StorageOverview(ctx context.Context, userID string) (api.AdminStorageOverview, error) {
	if userID == "" {
		return api.AdminStorageOverview{}, api.ErrInvalidInput
	}
	status, err := m.quota.Status(ctx, userID)
	if err != nil {
		return api.AdminStorageOverview{}, err
	}
	grants, err := m.store.ListGrants(ctx, userID)
	if err != nil {
		return api.AdminStorageOverview{}, err
	}
	purchasedBytes, nextExpiresAt := m.grant.Summary(grants, m.now())
	return api.AdminStorageOverview{
		UserID:         userID,
		UsedBytes:      status.UsedBytes,
		ReservedBytes:  status.ReservedBytes,
		EffectiveBytes: status.EffectiveBytes,
		BaseBytes:      status.BaseBytes,
		OverLimit:      status.OverLimit,
		OverLimitSince: status.OverLimitSince,
		GraceExpired:   status.GraceExpired,
		ReadOnly:       status.ReadOnly,
		PurchasedBytes: purchasedBytes,
		NextExpiresAt:  nextExpiresAt,
		Grants:         grants,
	}, nil
}

// IssueGrant writes one ledger row.
func (m *Module) IssueGrant(ctx context.Context, req api.IssueGrantRequest) (api.StorageGrant, error) {
	if req.UserID == "" {
		return api.StorageGrant{}, api.ErrInvalidInput
	}
	if req.Bytes <= 0 {
		return api.StorageGrant{}, api.ErrInvalidInput
	}
	if req.DurationDays < 0 || req.DurationDays > api.MaxGrantDays {
		return api.StorageGrant{}, api.ErrInvalidInput
	}
	source := req.Source
	if source == "" {
		source = api.GrantSourceAdmin
	}
	if source != api.GrantSourceAdmin && source != api.GrantSourcePayment {
		return api.StorageGrant{}, api.ErrInvalidInput
	}
	if source == api.GrantSourcePayment && req.PaymentOrderID == "" {
		return api.StorageGrant{}, api.ErrInvalidInput
	}

	now := m.now()
	startsAt := req.StartsAt
	if startsAt.IsZero() {
		startsAt = now
	}
	var expiresAt time.Time
	if req.DurationDays > 0 {
		expiresAt = startsAt.AddDate(0, 0, int(req.DurationDays))
	}

	id, err := m.newID()
	if err != nil {
		return api.StorageGrant{}, api.ErrStoreUnavailable
	}
	grant := api.StorageGrant{
		ID:             id,
		UserID:         req.UserID,
		Source:         source,
		PaymentOrderID: req.PaymentOrderID,
		ProductID:      req.ProductID,
		ProductName:    req.ProductName,
		Bytes:          req.Bytes,
		DurationDays:   req.DurationDays,
		StartsAt:       startsAt,
		ExpiresAt:      expiresAt,
		ReferenceKey:   req.ReferenceKey,
		Note:           req.Note,
		CreatedBy:      req.CreatedBy,
		CreatedAt:      now,
	}
	if err := m.store.InsertGrant(ctx, grant); err != nil {
		return api.StorageGrant{}, err
	}
	return grant, nil
}

// RevokeGrant revokes one active ledger row.
func (m *Module) RevokeGrant(ctx context.Context, userID, grantID, revokedBy, reason string) error {
	if userID == "" || grantID == "" {
		return api.ErrInvalidInput
	}
	if revokedBy == "" || reason == "" {
		return api.ErrInvalidInput
	}
	return m.store.RevokeGrant(ctx, userID, grantID, revokedBy, reason, m.now())
}

// RevokeGrantByReference reclaims the grant issued under one reference key
// (the payment seam uses "payment:<orderID>"). A repeat call against the same
// key is an idempotent no-op; a missing key is ErrNotFound; a non-payment row
// is refused. The row is never deleted.
func (m *Module) RevokeGrantByReference(ctx context.Context, referenceKey, revokedBy, reason string) error {
	if referenceKey == "" || revokedBy == "" || reason == "" {
		return api.ErrInvalidInput
	}
	return m.store.RevokeGrantByReference(ctx, referenceKey, revokedBy, reason, m.now())
}

// ReserveUpload records one admission promise before bytes move.
func (m *Module) ReserveUpload(ctx context.Context, req api.UploadReserveRequest) (api.Reservation, error) {
	return m.quota.ReserveUpload(ctx, req)
}

// ReleaseUpload releases the promise of an upload that will not complete.
func (m *Module) ReleaseUpload(ctx context.Context, userID, uploadKey string) error {
	return m.quota.ReleaseUpload(ctx, userID, uploadKey)
}

// CommitUpload consumes the promise and moves the size onto the used counter.
func (m *Module) CommitUpload(ctx context.Context, userID, uploadKey string, sizeBytes int64) error {
	return m.quota.CommitUpload(ctx, userID, uploadKey, sizeBytes)
}

// ReclaimUsed subtracts freed bytes and clears the grace clock when back in
// grant.
func (m *Module) ReclaimUsed(ctx context.Context, userID string, sizeBytes int64) error {
	return m.quota.ReclaimUsed(ctx, userID, sizeBytes)
}

// GetPolicy reads the current capacity policy document and its revision.
func (m *Module) GetPolicy(ctx context.Context) (api.StorageQuotaPolicy, int64, error) {
	return m.policy.Policy(ctx)
}

// SavePolicy validates, normalizes and persists one policy document under CAS.
func (m *Module) SavePolicy(ctx context.Context, actorID string, policy api.StorageQuotaPolicy, expectedRevision int64) (int64, error) {
	return m.policy.SavePolicy(ctx, actorID, policy, expectedRevision)
}

// ResetPolicy restores the built-in default policy under CAS.
func (m *Module) ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return m.policy.ResetPolicy(ctx, actorID, expectedRevision)
}
