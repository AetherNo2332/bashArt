// Package affiliate is the affiliate capability: promoter attribution binding,
// per-order commission, the signup / check-in bonus and the read-side
// projections. The domain root is a thin aggregate over the invariant
// subpackages (binding, commission, admin, profile, policy, bonus); the ledger
// itself stays owned by capability/billing and is reached only through the
// injected credit ports.
package affiliate

import (
	"context"
	"strings"

	"bashart/backend/capability/affiliate/admin"
	"bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/affiliate/bonus"
	"bashart/backend/capability/affiliate/binding"
	"bashart/backend/capability/affiliate/commission"
	"bashart/backend/capability/affiliate/policy"
	"bashart/backend/capability/affiliate/profile"
	"bashart/backend/foundation/errclass"
)

// Module is the affiliate aggregate. It holds one immutable facade per
// invariant subpackage and implements the outward contracts by forwarding.
type Module struct {
	binding       *binding.T
	commission    *commission.T
	adminPromoter *admin.T
	profiles      *profile.T
	policyT       *policy.T
	bonusT        *bonus.T
	commissions   api.Commissions
	profilesPort  api.Profiles
	reader        api.Reader
	policy        api.Policy
	promoters     api.Promoters
	principal     api.PrincipalReader
	names         api.DisplayNameReader
}

var (
	_ api.Binder              = (*Module)(nil)
	_ api.Commissioner        = (*Module)(nil)
	_ api.SettingsReader      = (*Module)(nil)
	_ api.CommissionReader    = (*Module)(nil)
	_ api.OverviewReader      = (*Module)(nil)
	_ api.AdminPromoterReader = (*Module)(nil)
	_ api.EligibilityReader    = (*Module)(nil)
	_ api.BonusReader         = (*Module)(nil)
	_ api.BonusAdmin           = (*Module)(nil)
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
	profileT, err := profile.New(profile.Deps{
		Lookup:  deps.Reader,
		Store:   deps.Profiles,
		Now:     deps.Now,
		NewCode: deps.NewCode,
	})
	if err != nil {
		return nil, err
	}
	policyT, err := policy.New(policy.Deps{Store: deps.BonusPolicy})
	if err != nil {
		return nil, err
	}
	bonusT, err := bonus.New(bonus.Deps{
		Policy: policyT,
		Store:  deps.BonusStore,
		Ledger: deps.BonusLedger,
		Now:    deps.Now,
		NewID:  deps.NewID,
	})
	if err != nil {
		return nil, err
	}
	return &Module{
		binding:       bindingT,
		commission:    commissionT,
		adminPromoter: adminT,
		profiles:      profileT,
		policyT:       policyT,
		bonusT:        bonusT,
		commissions:   deps.Commissions,
		profilesPort:  deps.Profiles,
		reader:        deps.Reader,
		policy:        deps.Policy,
		promoters:     deps.Promoters,
		principal:     deps.Principal,
		names:         deps.Names,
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

// gate applies the shared eligibility predicate to the caller. A nil promoter
// port in assigned mode fails closed (approved=false).
func (m *Module) gate(ctx context.Context, userID string) (api.Settings, bool, error) {
	settings, err := m.Settings(ctx)
	if err != nil {
		return api.Settings{}, false, err
	}
	approved := true
	if settings.Mode == api.ModeAssigned {
		approved = false
		if m.promoters != nil {
			approved, err = m.promoters.IsPromoter(ctx, userID)
			if err != nil {
				return api.Settings{}, false, errclass.Wrap(errclass.ClassUnavailable, "affiliate.promoters", "promoter check unavailable", err)
			}
		}
	}
	return settings, m.commission.Eligible(settings, approved), nil
}

// Eligibility returns the caller's eligibility verdict together with the raw
// policy snapshot.
func (m *Module) Eligibility(ctx context.Context, userID string) (api.EligibilityView, error) {
	settings, eligible, err := m.gate(ctx, userID)
	if err != nil {
		return api.EligibilityView{}, err
	}
	return api.EligibilityView{
		Available: eligible,
		Enabled:   settings.Enabled,
		Mode:      settings.Mode,
		RateBPS:   settings.RateBPS,
	}, nil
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
	m.projectCommissions(ctx, rows)
	return api.CommissionPage{Commissions: rows, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// Overview returns the caller's promoter profile, policy snapshot and referral
// stats. The caller is the resolved session user; a failing eligibility gate
// returns ErrForbidden. The profile is lazily created on the first eligible
// overview read.
func (m *Module) Overview(ctx context.Context, userID string) (api.ReferralOverview, error) {
	settings, eligible, err := m.gate(ctx, userID)
	if err != nil {
		return api.ReferralOverview{}, err
	}
	if !eligible {
		return api.ReferralOverview{
			Enabled: settings.Enabled,
			Mode:    settings.Mode,
			RateBPS: settings.RateBPS,
		}, api.ErrForbidden
	}
	if _, err := m.profiles.EnsureProfile(ctx, userID, eligible); err != nil {
		return api.ReferralOverview{}, err
	}
	code, bps, err := m.reader.ProfileByUserID(ctx, userID)
	if err != nil {
		return api.ReferralOverview{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate overview unavailable", err)
	}
	stats, err := m.reader.Stats(ctx, userID)
	if err != nil {
		return api.ReferralOverview{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate overview unavailable", err)
	}
	m.projectOverviewPrincipal(ctx, userID, &stats)
	boundPromoter, _, err := m.profilesPort.Binding(ctx, userID)
	if err != nil {
		return api.ReferralOverview{}, errclass.Wrap(errclass.ClassUnavailable, "affiliate.store", "affiliate overview unavailable", err)
	}
	return api.ReferralOverview{
		Code:          code,
		RateBPS:       bps,
		BoundPromoter: boundPromoter,
		Enabled:       settings.Enabled,
		Mode:          settings.Mode,
		Stats:         stats,
	}, nil
}

// Invitees pages the users bound under the caller's code, newest binding first.
// A failing eligibility gate returns ErrForbidden.
func (m *Module) Invitees(ctx context.Context, userID string, query api.ReferralInviteeQuery) (api.ReferralInviteePage, error) {
	_, eligible, err := m.gate(ctx, userID)
	if err != nil {
		return api.ReferralInviteePage{}, err
	}
	if !eligible {
		return api.ReferralInviteePage{}, api.ErrForbidden
	}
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
	m.projectInviteeNames(ctx, rows)
	return api.ReferralInviteePage{Invitees: rows, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// AdminPromoter projects one promoter's affiliate facts for administrators.
// It reads only affiliate-owned tables and the policy snapshot; identity's
// is_promoter flag is never consulted or duplicated here.
func (m *Module) AdminPromoter(ctx context.Context, userID string) (api.AdminPromoterSummary, error) {
	return m.adminPromoter.Summary(ctx, userID)
}

// OwnCommissions pages the caller's own commission records, newest first. A
// failing eligibility gate returns ErrForbidden.
func (m *Module) OwnCommissions(ctx context.Context, userID string, query api.CommissionQuery) (api.CommissionPage, error) {
	_, eligible, err := m.gate(ctx, userID)
	if err != nil {
		return api.CommissionPage{}, err
	}
	if !eligible {
		return api.CommissionPage{}, api.ErrForbidden
	}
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
	m.projectCommissions(ctx, rows)
	return api.CommissionPage{Commissions: rows, Total: total, Page: query.Page, PageSize: query.PageSize}, nil
}

// OnRegistered is the identity signup hook seam: the one-time signup bonus,
// idempotent and non-blocking on registration failure.
func (m *Module) OnRegistered(ctx context.Context, userID string) error {
	return m.bonusT.OnRegistered(ctx, userID)
}

// BonusStatus reports which grants have landed and the current policy amounts.
func (m *Module) BonusStatus(ctx context.Context, userID string) (api.BonusStatus, error) {
	return m.bonusT.BonusStatus(ctx, userID)
}

// Checkin applies today's check-in bonus and returns the grant state.
func (m *Module) Checkin(ctx context.Context, userID string) (api.CheckinGrant, error) {
	return m.bonusT.Checkin(ctx, userID)
}

// GetBonusPolicy returns the current signup / check-in bonus policy.
func (m *Module) GetBonusPolicy(ctx context.Context) (api.BonusPolicy, error) {
	return m.policyT.Policy(ctx)
}

// SaveBonusPolicy validates and persists one bonus policy document under CAS.
func (m *Module) SaveBonusPolicy(ctx context.Context, actorID string, policy api.BonusPolicy, expectedRevision int64) (int64, error) {
	return m.policyT.SavePolicy(ctx, actorID, policy, expectedRevision)
}

// ResetBonusPolicy restores the built-in default bonus policy under CAS.
func (m *Module) ResetBonusPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return m.policyT.ResetPolicy(ctx, actorID, expectedRevision)
}

// projectOverviewPrincipal aggregates the invitee-order principal for the
// overview stats. A missing principal port or a failed projection leaves the
// zero value; no missing order is turned into a fabricated zero fact.
func (m *Module) projectOverviewPrincipal(ctx context.Context, referrerID string, stats *api.ReferralStats) {
	if m.principal == nil {
		return
	}
	inviteeIDs, err := m.reader.InviteeUserIDs(ctx, referrerID)
	if err != nil || len(inviteeIDs) == 0 {
		return
	}
	totals, err := m.principal.OrderPrincipalByUserIDs(ctx, inviteeIDs)
	if err != nil {
		return
	}
	for _, amount := range totals {
		stats.RechargeAmountCents += amount
	}
}

// projectCommissions fills the read-side name and principal projections on a
// commission row page. Projection misses leave the zero/empty value.
func (m *Module) projectCommissions(ctx context.Context, rows []api.CommissionRecord) {
	if len(rows) == 0 {
		return
	}
	userIDs := make([]string, 0, len(rows)*2)
	orderIDs := make([]string, 0, len(rows))
	for i := range rows {
		userIDs = append(userIDs, rows[i].ReferrerUserID, rows[i].ReferredUserID)
		orderIDs = append(orderIDs, rows[i].OrderID)
	}
	names := m.displayNames(ctx, userIDs)
	recharge := map[string]int64(nil)
	if m.principal != nil {
		if totals, err := m.principal.OrderPrincipalByIDs(ctx, orderIDs); err == nil {
			recharge = totals
		}
	}
	for i := range rows {
		rows[i].ReferrerName = displayName(names, rows[i].ReferrerUserID)
		rows[i].ReferredName = displayName(names, rows[i].ReferredUserID)
		if amount, ok := recharge[rows[i].OrderID]; ok {
			rows[i].RechargeCents = amount
		}
	}
}

// projectInviteeNames fills the invitee display-name projection.
func (m *Module) projectInviteeNames(ctx context.Context, rows []api.ReferralInvitee) {
	if len(rows) == 0 || m.names == nil {
		return
	}
	ids := make([]string, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].ReferredUserID)
	}
	names := m.displayNames(ctx, ids)
	for i := range rows {
		rows[i].ReferredName = displayName(names, rows[i].ReferredUserID)
	}
}

func (m *Module) displayNames(ctx context.Context, ids []string) map[string]api.NameProjection {
	if m.names == nil || len(ids) == 0 {
		return nil
	}
	names, err := m.names.DisplayNames(ctx, ids)
	if err != nil {
		return nil
	}
	return names
}

func displayName(names map[string]api.NameProjection, userID string) string {
	if names == nil {
		return ""
	}
	projection, ok := names[userID]
	if !ok {
		return ""
	}
	for _, candidate := range []string{projection.DisplayName, projection.UserName, projection.Account} {
		if candidate = strings.TrimSpace(candidate); candidate != "" {
			return candidate
		}
	}
	return ""
}
