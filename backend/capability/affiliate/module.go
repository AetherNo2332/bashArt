// Package affiliate is the affiliate capability: promoter attribution binding
// and per-order commission. The domain root is a thin aggregate over two
// invariant subpackages (binding, commission); the ledger itself stays owned
// by capability/billing and is reached only through the injected credit port.
package affiliate

import (
	"context"

	"bashart/backend/capability/affiliate/admin"
	"bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/affiliate/binding"
	"bashart/backend/capability/affiliate/commission"
	"bashart/backend/foundation/errclass"
)

// Module is the affiliate aggregate. It holds one immutable facade per
// invariant subpackage and implements the outward contracts by forwarding.
type Module struct {
	binding       *binding.T
	commission    *commission.T
	adminPromoter *admin.T
	commissions   api.Commissions
	profiles      api.Profiles
	reader        api.Reader
	policy        api.Policy
}

var (
	_ api.Binder              = (*Module)(nil)
	_ api.Commissioner        = (*Module)(nil)
	_ api.SettingsReader      = (*Module)(nil)
	_ api.CommissionReader    = (*Module)(nil)
	_ api.OverviewReader      = (*Module)(nil)
	_ api.AdminPromoterReader = (*Module)(nil)
)

// New is the only constructor of the affiliate capability.
func New(deps api.Deps) (*Module, error) {
	switch {
	case deps.Profiles == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "affiliate.wiring", "api.Deps.Profiles is required")
	case deps.Commissions == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "affiliate.wiring", "api.Deps.Commissions is required")
	case deps.Reader == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "affiliate.wiring", "api.Deps.Reader is required")
	case deps.Ledger == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "affiliate.wiring", "api.Deps.Ledger is required")
	case deps.Policy == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "affiliate.wiring", "api.Deps.Policy is required")
	case deps.Now == nil || deps.NewID == nil:
		return nil, errclass.NewError(errclass.ClassInternal, "affiliate.wiring", "api.Deps.Now and api.Deps.NewID are required")
	}
	bindingT, err := binding.New(binding.Deps{Profiles: deps.Profiles, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	commissionT, err := commission.New(commission.Deps{
		Bindings:  bindingT,
		Store:     deps.Commissions,
		Ledger:    deps.Ledger,
		Policy:    deps.Policy,
		Promoters: deps.Promoters,
		Now:       deps.Now,
		NewID:     deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	adminT, err := admin.New(admin.Deps{
		Profiles: deps.Profiles,
		Reader:   deps.Reader,
		Policy:   deps.Policy,
	})
	if err != nil {
		return nil, err
	}
	return &Module{
		binding:       bindingT,
		commission:    commissionT,
		adminPromoter: adminT,
		commissions:   deps.Commissions,
		profiles:      deps.Profiles,
		reader:        deps.Reader,
		policy:        deps.Policy,
	}, nil
}

// Bind binds one referred user to an affiliate code and returns the promoter's
// user id.
func (m *Module) Bind(ctx context.Context, req api.BindRequest) (string, error) {
	return m.binding.Bind(ctx, req)
}

// Commission records and credits one commission with an explicit rate.
func (m *Module) Commission(ctx context.Context, req api.CommissionRequest) (api.CommissionAmount, error) {
	return m.commission.Commission(ctx, req)
}

// CommissionForOrder resolves the referral binding of a paid user and credits
// the promoter's commission once for the order.
func (m *Module) CommissionForOrder(ctx context.Context, req api.CommissionForOrderRequest) (api.CommissionAmount, error) {
	return m.commission.CommissionForOrder(ctx, req)
}

// Settings returns the policysettings-backed affiliate policy snapshot.
func (m *Module) Settings(ctx context.Context) (api.Settings, error) {
	settings, err := m.policy.AffiliateSettings(ctx)
	if err != nil {
		return api.Settings{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.policy", "affiliate settings unavailable", err)
	}
	return settings, nil
}

// ListCommissions pages commission records for the admin surface.
func (m *Module) ListCommissions(ctx context.Context, query api.CommissionQuery) (api.CommissionPage, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = api.DefaultPageSize
	}
	if query.PageSize > api.MaxPageSize {
		query.PageSize = api.MaxPageSize
	}
	rows, total, err := m.commissions.Page(ctx, query)
	if err != nil {
		return api.CommissionPage{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate commission listing unavailable", err)
	}
	if rows == nil {
		rows = []api.CommissionRecord{}
	}
	return api.CommissionPage{Commissions: rows, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// Overview returns the caller's promoter profile, policy snapshot and referral
// stats. The caller is the resolved session user; the profile code and incoming
// binding are read from the affiliate tables.
func (m *Module) Overview(ctx context.Context, userID string) (api.ReferralOverview, error) {
	overview := api.ReferralOverview{}
	code, bps, err := m.reader.ProfileByUserID(ctx, userID)
	if err != nil {
		return overview, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate overview unavailable", err)
	}
	stats, err := m.reader.Stats(ctx, userID)
	if err != nil {
		return overview, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate overview unavailable", err)
	}
	boundPromoter, _, err := m.profiles.Binding(ctx, userID)
	if err != nil {
		return overview, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate overview unavailable", err)
	}
	settings, err := m.Settings(ctx)
	if err != nil {
		return overview, err
	}
	overview.Code = code
	overview.RateBPS = bps
	overview.BoundPromoter = boundPromoter
	overview.Enabled = settings.Enabled
	overview.Mode = settings.Mode
	overview.Stats = stats
	return overview, nil
}

// Invitees pages the users bound under the caller's code, newest binding first.
func (m *Module) Invitees(ctx context.Context, userID string, query api.ReferralInviteeQuery) (api.ReferralInviteePage, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = api.DefaultPageSize
	}
	if query.PageSize > api.MaxPageSize {
		query.PageSize = api.MaxPageSize
	}
	rows, total, err := m.reader.Invitees(ctx, userID, query.PageSize, (query.Page-1)*query.PageSize)
	if err != nil {
		return api.ReferralInviteePage{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate invitees unavailable", err)
	}
	if rows == nil {
		rows = []api.ReferralInvitee{}
	}
	return api.ReferralInviteePage{Invitees: rows, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// AdminPromoter projects one promoter's affiliate facts for administrators.
// It reads only affiliate-owned tables and the policy snapshot; identity's
// is_promoter flag is never consulted or duplicated here.
func (m *Module) AdminPromoter(ctx context.Context, userID string) (api.AdminPromoterSummary, error) {
	return m.adminPromoter.Summary(ctx, userID)
}

// OwnCommissions pages the caller's own commission records, newest first.
func (m *Module) OwnCommissions(ctx context.Context, userID string, query api.CommissionQuery) (api.CommissionPage, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 {
		query.PageSize = api.DefaultPageSize
	}
	if query.PageSize > api.MaxPageSize {
		query.PageSize = api.MaxPageSize
	}
	rows, total, err := m.reader.OwnCommissions(ctx, userID, query)
	if err != nil {
		return api.CommissionPage{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate commissions unavailable", err)
	}
	if rows == nil {
		rows = []api.CommissionRecord{}
	}
	return api.CommissionPage{Commissions: rows, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}
