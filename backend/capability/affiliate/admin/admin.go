// axis: affiliate.admin | root: T

// Package admin is the administrator read projection over affiliate-owned promoter
// facts. It projects one promoter's profile, referral stats and policy
// snapshot; identity's is_promoter flag stays owned by identity and is never
// read or duplicated here.
package admin

import (
	"context"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/foundation/errclass"
)

// profiles is the minimal affiliate-owned profile seam (the Lookup / Binding
// subset of the affiliate profile port). It is declared locally so the
// invariant can be faked in tests without naming an api/deps.go port (G3).
type profiles interface {
	Lookup(ctx context.Context, code string) (promoterUserID string, commissionBPS int64, err error)
	Binding(ctx context.Context, referredUserID string) (promoterUserID string, commissionBPS int64, err error)
}

// reader is the minimal affiliate-owned read seam: the promoter profile
// (code / per-promoter rate override) and the aggregated referral stats.
type reader interface {
	ProfileByUserID(ctx context.Context, userID string) (code string, commissionBPS int64, err error)
	Stats(ctx context.Context, referrerID string) (api.ReferralStats, error)
}

// policy is the minimal affiliate policy seam: the policysettings snapshot.
type policy interface {
	AffiliateSettings(ctx context.Context) (api.Settings, error)
}

// Deps is the admin read axis's complete dependency statement. Every port is
// an affiliate-owned seam; no identity port or users table is involved.
type Deps struct {
	Profiles profiles
	Reader   reader
	Policy   policy
}

// T is the stateless facade of the administrator promoter projection. All
// fields are immutable references, so every method is safe for concurrent use.
type T struct {
	profiles profiles
	reader   reader
	policy   policy
}

// New validates the ports and freezes them. There is exactly one constructor
// on this capability axis.
func New(deps Deps) (*T, error) {
	if deps.Profiles == nil || deps.Reader == nil || deps.Policy == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "affiliate.admin.wiring", "affiliate admin: Profiles, Reader and Policy are required")
	}
	return &T{profiles: deps.Profiles, reader: deps.Reader, policy: deps.Policy}, nil
}

// Summary projects one promoter's affiliate facts. A user with no promoter
// profile yields an empty code and the policy-default rate, never an error;
// every storage or policy failure is classified as unavailable.
func (t *T) Summary(ctx context.Context, userID string) (api.AdminPromoterSummary, error) {
	code, bps, err := t.reader.ProfileByUserID(ctx, userID)
	if err != nil {
		return api.AdminPromoterSummary{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate admin promoter profile unavailable", err)
	}
	stats, err := t.reader.Stats(ctx, userID)
	if err != nil {
		return api.AdminPromoterSummary{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate admin promoter stats unavailable", err)
	}
	settings, err := t.policy.AffiliateSettings(ctx)
	if err != nil {
		return api.AdminPromoterSummary{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate admin promoter settings unavailable", err)
	}
	return api.AdminPromoterSummary{
		UserID:  userID,
		Code:    code,
		RateBPS: effectiveRate(bps, settings.RateBPS),
		Enabled: settings.Enabled,
		Mode:    settings.Mode,
		Stats:   stats,
	}, nil
}
