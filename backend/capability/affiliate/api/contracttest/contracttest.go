// Package contracttest exercises the affiliate control plane through its public
// api with in-memory fakes. It proves the eligibility gate, the lazy profile
// creation, the signup / check-in idempotency and the read-side principal and
// name projections are implementable without IO.
package contracttest

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"bashart/backend/capability/affiliate/api"
)

// controlPlane is the private constraint for Run. api contracts and
// *affiliate.Module both satisfy it structurally, so callers never spell
// api.Deps here.
type controlPlane interface {
	Bind(ctx context.Context, req api.BindRequest) (string, error)
	Commission(ctx context.Context, req api.CommissionRequest) (api.CommissionAmount, error)
	CommissionForOrder(ctx context.Context, req api.CommissionForOrderRequest) (api.CommissionAmount, error)
	Settings(ctx context.Context) (api.Settings, error)
	ListCommissions(ctx context.Context, query api.CommissionQuery) (api.CommissionPage, error)
	Overview(ctx context.Context, userID string) (api.ReferralOverview, error)
	Invitees(ctx context.Context, userID string, query api.ReferralInviteeQuery) (api.ReferralInviteePage, error)
	AdminPromoter(ctx context.Context, userID string) (api.AdminPromoterSummary, error)
	OwnCommissions(ctx context.Context, userID string, query api.CommissionQuery) (api.CommissionPage, error)
	Eligibility(ctx context.Context, userID string) (api.EligibilityView, error)
	BonusStatus(ctx context.Context, userID string) (api.BonusStatus, error)
	Checkin(ctx context.Context, userID string) (api.CheckinGrant, error)
	OnRegistered(ctx context.Context, userID string) error
	GetBonusPolicy(ctx context.Context) (api.BonusPolicy, error)
	SaveBonusPolicy(ctx context.Context, actorID string, policy api.BonusPolicy, expectedRevision int64) (int64, error)
	ResetBonusPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

type memProfile struct {
	code string
	bps  int64
}

type memBinding struct {
	promoter string
}

type memoryProfiles struct {
	profiles map[string]memProfile
	codes    map[string]string
	bindings map[string]memBinding
}

func (m *memoryProfiles) Lookup(_ context.Context, code string) (string, int64, error) {
	if owner, ok := m.codes[code]; ok {
		return owner, m.profiles[owner].bps, nil
	}
	return "", 0, nil
}

func (m *memoryProfiles) Bind(_ context.Context, code, referredUserID string, _ time.Time) (string, bool, error) {
	owner, ok := m.codes[code]
	if !ok {
		return "", false, nil
	}
	m.bindings[referredUserID] = memBinding{promoter: owner}
	return owner, true, nil
}

func (m *memoryProfiles) Binding(_ context.Context, referredUserID string) (string, int64, error) {
	binding, ok := m.bindings[referredUserID]
	if !ok {
		return "", 0, nil
	}
	return binding.promoter, m.profiles[binding.promoter].bps, nil
}

func (m *memoryProfiles) ProfileByUserID(_ context.Context, userID string) (string, int64, error) {
	profile, ok := m.profiles[userID]
	if !ok {
		return "", 0, nil
	}
	return profile.code, profile.bps, nil
}

func (m *memoryProfiles) EnsureProfile(_ context.Context, userID, code string, _ time.Time) (bool, error) {
	if _, ok := m.profiles[userID]; ok {
		return false, nil
	}
	m.profiles[userID] = memProfile{code: code, bps: 0}
	m.codes[code] = userID
	return true, nil
}

type memoryCommissions struct {
	records []api.CommissionRecord
}

func (m *memoryCommissions) Record(_ context.Context, record api.CommissionRecord) (bool, error) {
	for _, existing := range m.records {
		if existing.ReferenceKey == record.ReferenceKey {
			return false, nil
		}
	}
	m.records = append(m.records, record)
	return true, nil
}

func (m *memoryCommissions) Page(_ context.Context, query api.CommissionQuery) ([]api.CommissionRecord, int64, error) {
	return m.records, int64(len(m.records)), nil
}

type memoryReader struct {
	profiles *memoryProfiles
	stats    map[string]api.ReferralStats
	invitees map[string][]api.ReferralInvitee
	own      map[string][]api.CommissionRecord
}

func (m *memoryReader) ProfileByUserID(_ context.Context, userID string) (string, int64, error) {
	return m.profiles.ProfileByUserID(context.Background(), userID)
}

func (m *memoryReader) Stats(_ context.Context, referrerID string) (api.ReferralStats, error) {
	return m.stats[referrerID], nil
}

func (m *memoryReader) Invitees(_ context.Context, referrerID string, _, _ int) ([]api.ReferralInvitee, int64, error) {
	rows := m.invitees[referrerID]
	return rows, int64(len(rows)), nil
}

func (m *memoryReader) InviteeUserIDs(_ context.Context, referrerID string) ([]string, error) {
	rows := m.invitees[referrerID]
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ReferredUserID)
	}
	return out, nil
}

func (m *memoryReader) OwnCommissions(_ context.Context, referrerID string, _ api.CommissionQuery) ([]api.CommissionRecord, int64, error) {
	rows := m.own[referrerID]
	return rows, int64(len(rows)), nil
}

type memoryPolicy struct {
	settings api.Settings
	err      error
}

func (m *memoryPolicy) AffiliateSettings(_ context.Context) (api.Settings, error) {
	return m.settings, m.err
}

type memoryPromoters struct {
	approved map[string]bool
	err      error
}

func (m *memoryPromoters) IsPromoter(_ context.Context, userID string) (bool, error) {
	return m.approved[userID], m.err
}

type memoryLedger struct {
	commissions []api.CreditRequest
	err         error
}

func (m *memoryLedger) CreditCommission(_ context.Context, req api.CreditRequest) (api.CreditResult, error) {
	if m.err != nil {
		return api.CreditResult{}, m.err
	}
	m.commissions = append(m.commissions, req)
	return api.CreditResult{Applied: true}, nil
}

type memoryBonusPolicy struct {
	policy   api.BonusPolicy
	revision int64
	saveErr  error
}

func (m *memoryBonusPolicy) Load(_ context.Context) (api.BonusPolicy, int64, error) {
	return m.policy, m.revision, nil
}

func (m *memoryBonusPolicy) Save(_ context.Context, _ string, policy api.BonusPolicy, expectedRevision int64) (int64, error) {
	if m.saveErr != nil {
		return 0, m.saveErr
	}
	m.policy = policy
	m.revision = expectedRevision + 1
	return m.revision, nil
}

func (m *memoryBonusPolicy) Reset(_ context.Context, _ string, _ int64) (int64, error) {
	m.policy = api.BonusPolicy{}
	m.revision = 0
	return 0, nil
}

type memoryBonusLedger struct {
	requests []api.BonusCreditRequest
	err      error
}

func (m *memoryBonusLedger) CreditBonus(_ context.Context, req api.BonusCreditRequest) (api.CreditResult, error) {
	if m.err != nil {
		return api.CreditResult{}, m.err
	}
	m.requests = append(m.requests, req)
	return api.CreditResult{Applied: true}, nil
}

type memoryBonusStore struct {
	grants []api.BonusGrantRecord
}

func (m *memoryBonusStore) InsertGrant(_ context.Context, record api.BonusGrantRecord) (bool, error) {
	for _, existing := range m.grants {
		if existing.ReferenceKey == record.ReferenceKey {
			return false, nil
		}
	}
	m.grants = append(m.grants, record)
	return true, nil
}

func (m *memoryBonusStore) GrantRecordByType(_ context.Context, userID, grantType string) (api.BonusGrantRecord, error) {
	for i := len(m.grants) - 1; i >= 0; i-- {
		if m.grants[i].UserID == userID && m.grants[i].GrantType == grantType {
			return m.grants[i], nil
		}
	}
	return api.BonusGrantRecord{}, nil
}

func (m *memoryBonusStore) CheckinRecord(_ context.Context, userID, day string) (api.BonusGrantRecord, error) {
	for i := len(m.grants) - 1; i >= 0; i-- {
		g := m.grants[i]
		if g.UserID == userID && g.GrantType == api.GrantTypeCheckin && g.GrantDay == day {
			return g, nil
		}
	}
	return api.BonusGrantRecord{}, nil
}

type memoryPrincipal struct {
	byUser  map[string]int64
	byOrder map[string]int64
}

func (m *memoryPrincipal) OrderPrincipalByUserIDs(_ context.Context, userIDs []string) (map[string]int64, error) {
	out := map[string]int64{}
	for _, userID := range userIDs {
		if amount, ok := m.byUser[userID]; ok {
			out[userID] = amount
		}
	}
	return out, nil
}

func (m *memoryPrincipal) OrderPrincipalByIDs(_ context.Context, orderIDs []string) (map[string]int64, error) {
	out := map[string]int64{}
	for _, orderID := range orderIDs {
		if amount, ok := m.byOrder[orderID]; ok {
			out[orderID] = amount
		}
	}
	return out, nil
}

type memoryNames struct {
	names map[string]api.NameProjection
}

func (m *memoryNames) DisplayNames(_ context.Context, ids []string) (map[string]api.NameProjection, error) {
	out := map[string]api.NameProjection{}
	for _, id := range ids {
		if name, ok := m.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

type fixture struct {
	deps       api.Deps
	profiles   *memoryProfiles
	commissions *memoryCommissions
	reader     *memoryReader
	policy     *memoryPolicy
	promoters  *memoryPromoters
	ledger     *memoryLedger
	bonusPolicy *memoryBonusPolicy
	bonusLedger *memoryBonusLedger
	bonusStore  *memoryBonusStore
	principal  *memoryPrincipal
	names      *memoryNames
}

func newFixture() *fixture {
	profiles := &memoryProfiles{
		profiles: map[string]memProfile{},
		codes:    map[string]string{},
		bindings: map[string]memBinding{},
	}
	reader := &memoryReader{
		profiles: profiles,
		stats:    map[string]api.ReferralStats{},
		invitees: map[string][]api.ReferralInvitee{},
		own:      map[string][]api.CommissionRecord{},
	}
	f := &fixture{
		profiles:    profiles,
		commissions: &memoryCommissions{},
		reader:      reader,
		policy:      &memoryPolicy{settings: api.Settings{Enabled: true, Mode: api.ModeAll, RateBPS: 1000}},
		promoters:   &memoryPromoters{approved: map[string]bool{}},
		ledger:      &memoryLedger{},
		bonusPolicy: &memoryBonusPolicy{},
		bonusLedger: &memoryBonusLedger{},
		bonusStore:  &memoryBonusStore{},
		principal:   &memoryPrincipal{byUser: map[string]int64{}, byOrder: map[string]int64{}},
		names:       &memoryNames{names: map[string]api.NameProjection{}},
	}
	seq := 0
	f.deps = api.Deps{
		Profiles:    profiles,
		Commissions: f.commissions,
		Reader:      reader,
		Ledger:      f.ledger,
		Policy:      f.policy,
		Promoters:   f.promoters,
		Now:         func() time.Time { return time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			seq++
			return "id-" + string(rune('0'+seq)), nil
		},
		NewCode:    func() (string, error) { return "abcdefgh", nil },
		Principal:  f.principal,
		Names:      f.names,
		BonusPolicy: f.bonusPolicy,
		BonusLedger: f.bonusLedger,
		BonusStore: f.bonusStore,
	}
	return f
}

func mustModule[T controlPlane](t *testing.T, f *fixture, newModule func(api.Deps) (T, error)) T {
	t.Helper()
	svc, err := newModule(f.deps)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// Run executes the affiliate contract suite.
func Run[T controlPlane](t *testing.T, newModule func(api.Deps) (T, error)) {
	t.Helper()
	ctx := context.Background()

	t.Run("eligibility_all_mode_returns_available", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)
		view, err := svc.Eligibility(ctx, "u1")
		if err != nil {
			t.Fatalf("Eligibility: %v", err)
		}
		if !view.Available || !view.Enabled || view.Mode != api.ModeAll || view.RateBPS != 1000 {
			t.Fatalf("view = %+v", view)
		}
		overview, err := svc.Overview(ctx, "u1")
		if err != nil {
			t.Fatalf("Overview: %v", err)
		}
		if overview.Code == "" {
			t.Fatal("overview did not lazily create a profile code")
		}
	})

	t.Run("assigned_mode_non_promoter_forbidden", func(t *testing.T) {
		f := newFixture()
		f.policy.settings = api.Settings{Enabled: true, Mode: api.ModeAssigned, RateBPS: 1000}
		svc := mustModule(t, f, newModule)

		view, err := svc.Eligibility(ctx, "u1")
		if err != nil {
			t.Fatalf("Eligibility: %v", err)
		}
		if view.Available {
			t.Fatal("assigned non-promoter must not be available")
		}
		if _, err := svc.Overview(ctx, "u1"); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("Overview = %v, want ErrForbidden", err)
		}
		if _, err := svc.Invitees(ctx, "u1", api.ReferralInviteeQuery{}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("Invitees = %v, want ErrForbidden", err)
		}
		if _, err := svc.OwnCommissions(ctx, "u1", api.CommissionQuery{}); !errors.Is(err, api.ErrForbidden) {
			t.Fatalf("OwnCommissions = %v, want ErrForbidden", err)
		}
	})

	t.Run("signup_and_checkin_are_idempotent", func(t *testing.T) {
		f := newFixture()
		f.bonusPolicy.policy = api.BonusPolicy{SignupBonusMicrocredits: 100, CheckinBonusMicrocredits: 20}
		svc := mustModule(t, f, newModule)

		if err := svc.OnRegistered(ctx, "u1"); err != nil {
			t.Fatalf("OnRegistered: %v", err)
		}
		if err := svc.OnRegistered(ctx, "u1"); err != nil {
			t.Fatalf("replay OnRegistered: %v", err)
		}
		if len(f.bonusLedger.requests) != 1 {
			t.Fatalf("signup credits = %d, want 1", len(f.bonusLedger.requests))
		}

		first, err := svc.Checkin(ctx, "u1")
		if err != nil {
			t.Fatalf("Checkin: %v", err)
		}
		if !first.Granted || first.AmountMicrocredits.Int64() != 20 {
			t.Fatalf("first checkin = %+v", first)
		}
		second, err := svc.Checkin(ctx, "u1")
		if err != nil {
			t.Fatalf("replay Checkin: %v", err)
		}
		if second.Granted || !second.AlreadyClaimed {
			t.Fatalf("second checkin = %+v, want already-claimed", second)
		}
		if len(f.bonusLedger.requests) != 2 {
			t.Fatalf("bonus credits = %d, want 2 (one signup + one checkin)", len(f.bonusLedger.requests))
		}

		status, err := svc.BonusStatus(ctx, "u1")
		if err != nil {
			t.Fatalf("BonusStatus: %v", err)
		}
		if !status.SignupGranted || !status.CheckinToday || !status.CheckinClaimed {
			t.Fatalf("status = %+v", status)
		}
	})

	t.Run("bonus_policy_round_trip", func(t *testing.T) {
		f := newFixture()
		svc := mustModule(t, f, newModule)

		revision, err := svc.SaveBonusPolicy(ctx, "admin-1",
			api.BonusPolicy{SignupBonusMicrocredits: 120, CheckinBonusMicrocredits: 30}, 0)
		if err != nil {
			t.Fatalf("SaveBonusPolicy: %v", err)
		}
		if revision != 1 {
			t.Fatalf("revision = %d, want 1", revision)
		}
		policy, err := svc.GetBonusPolicy(ctx)
		if err != nil {
			t.Fatalf("GetBonusPolicy: %v", err)
		}
		if policy.SignupBonusMicrocredits != 120 || policy.CheckinBonusMicrocredits != 30 {
			t.Fatalf("policy = %+v", policy)
		}
		if _, err := svc.ResetBonusPolicy(ctx, "admin-1", revision); err != nil {
			t.Fatalf("ResetBonusPolicy: %v", err)
		}
	})

	t.Run("principal_projection_missing_order_leaves_zero", func(t *testing.T) {
		f := newFixture()
		f.commissions.records = []api.CommissionRecord{
			{ID: "c1", ReferrerUserID: "p1", ReferredUserID: "u1", OrderID: "order-1",
				OrderCreditsMicrocredits: *big.NewInt(500), RateBPS: 1500,
				AmountMicrocredits:       *big.NewInt(75), ReferenceKey: "referral_commission:order-1", CreatedAt: time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)},
		}
		svc := mustModule(t, f, newModule)

		page, err := svc.ListCommissions(ctx, api.CommissionQuery{})
		if err != nil {
			t.Fatalf("ListCommissions: %v", err)
		}
		if len(page.Commissions) != 1 {
			t.Fatalf("rows = %d", len(page.Commissions))
		}
		if page.Commissions[0].RechargeCents != 0 {
			t.Fatalf("missing-order recharge = %d, want 0", page.Commissions[0].RechargeCents)
		}
		if page.Commissions[0].ReferrerName != "" || page.Commissions[0].ReferredName != "" {
			t.Fatalf("missing names must stay empty: %+v", page.Commissions[0])
		}
	})

	t.Run("overview_aggregates_invitee_principal", func(t *testing.T) {
		f := newFixture()
		f.reader.invitees["p1"] = []api.ReferralInvitee{
			{ReferredUserID: "u1"}, {ReferredUserID: "u2"},
		}
		f.principal.byUser["u1"] = 500
		f.principal.byUser["u2"] = 300
		svc := mustModule(t, f, newModule)

		overview, err := svc.Overview(ctx, "p1")
		if err != nil {
			t.Fatalf("Overview: %v", err)
		}
		if overview.Stats.RechargeAmountCents != 800 {
			t.Fatalf("recharge aggregate = %d, want 800", overview.Stats.RechargeAmountCents)
		}
	})
}
