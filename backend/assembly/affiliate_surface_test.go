package assembly_test

// Real-database tests for the extracted affiliate capability:
//
//   - TestAffiliate_HTTPRoutesOverRealGraph drives /affiliate/* and /admin/settings
//     through the real ServeMux built by BuildSlice1 over a migrated SQLite file
//     and the real identity sessions;
//   - TestAffiliate_PaymentCommissionEndToEnd wires the real payment module,
//     payment store, billing module, billing store, affiliate store and
//     affiliate module the same way assembly does (billing Creditor adapter and
//     payment CommissionSink adapter onto affiliate) and proves the paid
//     callback credits the bound promoter's commission exactly once, heals on
//     callback replay after a failed hook, and never double-credits.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/assembly"
	"bashart/backend/capability/affiliate"
	affiliateapi "bashart/backend/capability/affiliate/api"
	affiliatestore "bashart/backend/capability/affiliate/store"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/api/contracttest"
	billingstore "bashart/backend/capability/billing/store"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/payment"
	paymentapi "bashart/backend/capability/payment/api"
	paymentstore "bashart/backend/capability/payment/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

// TestAffiliate_HTTPRoutesOverRealGraph exercises the affiliate surface and the
// policy settings registered by assembly on the full Slice 1 graph.
func TestAffiliate_HTTPRoutesOverRealGraph(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()

	// GET /affiliate/settings reads the policysettings-backed snapshot. The
	// seeded defaults are fail-closed: disabled, mode all, rate 1000 bps.
	rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, "/affiliate/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("anonymous settings status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"enabled":false`) || !strings.Contains(body, `"mode":"all"`) || !strings.Contains(body, `"rate_bps":1000`) {
		t.Fatalf("default affiliate settings = %s", body)
	}

	// POST /affiliate/bind: anonymous is 401; the referred user is the caller.
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodPost, "/affiliate/bind", strings.NewReader(`{"code":"promo"}`))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous bind status = %d, want 401", rec.Code)
	}
	if _, err := g.db.ExecContext(ctx,
		`INSERT INTO affiliate_profiles (user_id, code, commission_bps, created_at, updated_at) VALUES (?, 'promo', 1500, ?, ?)`,
		g.admin.UserID, "2026-12-15T09:00:00Z", "2026-12-15T09:00:00Z"); err != nil {
		t.Fatalf("seed affiliate profile: %v", err)
	}
	// The code is normalized by the capability (case/space insensitive).
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/affiliate/bind", `{"code":" PROMO "}`, &g.user))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"promoter_user_id":"`+g.admin.UserID+`"`) {
		t.Fatalf("bind status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Replaying the same bind is idempotent.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/affiliate/bind", `{"code":"promo"}`, &g.user))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"promoter_user_id":"`+g.admin.UserID+`"`) {
		t.Fatalf("bind replay status = %d body=%s", rec.Code, rec.Body.String())
	}
	// Self-bind is refused.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/affiliate/bind", `{"code":"promo"}`, &g.admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("self-bind status = %d body=%s, want 400", rec.Code, rec.Body.String())
	}
	// Unknown code is 404.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPost, "/affiliate/bind", `{"code":"nope"}`, &g.user))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown code status = %d body=%s, want 404", rec.Code, rec.Body.String())
	}

	// GET /affiliate/admin/commissions: admin only.
	if rec := serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, "/affiliate/admin/commissions", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous admin commissions status = %d, want 403", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/affiliate/admin/commissions", "", &g.user)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin commissions status = %d, want 403", rec.Code)
	}
	if rec := serveSlice1(g.graph, cookieRequest(http.MethodGet, "/affiliate/admin/commissions?page=1&page_size=10", "", &g.admin)); rec.Code != http.StatusOK {
		t.Fatalf("admin commissions status = %d body=%s", rec.Code, rec.Body.String())
	}

	// The affiliate policy keys are registered in policysettings and validated
	// at write time: enabled flips on, an unknown mode is refused.
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPut, "/admin/settings/affiliate.enabled?expected_revision=1", `true`, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT affiliate.enabled: status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, "/affiliate/settings", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("settings after enabling = %d %s", rec.Code, rec.Body.String())
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPut, "/admin/settings/affiliate.mode?expected_revision=1", `"bogus"`, &g.admin))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT invalid affiliate.mode: status = %d body=%s, want 400", rec.Code, rec.Body.String())
	}
	rec = serveSlice1(g.graph, cookieRequest(http.MethodPut, "/admin/settings/affiliate.mode?expected_revision=1", `"assigned"`, &g.admin))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT affiliate.mode: status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = serveSlice1(g.graph, httptest.NewRequest(http.MethodGet, "/affiliate/settings", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode":"assigned"`) {
		t.Fatalf("settings after mode update = %d %s", rec.Code, rec.Body.String())
	}
}

// affiliatePolicyStub is a fixed policy snapshot for the end-to-end commission
// test: enabled, every referrer eligible, default rate 1000 bps (the promoter's
// per-profile override still wins).
type affiliatePolicyStub struct{}

func (affiliatePolicyStub) AffiliateSettings(context.Context) (affiliateapi.Settings, error) {
	return affiliateapi.Settings{Enabled: true, Mode: affiliateapi.ModeAll, RateBPS: affiliateapi.DefaultRateBPS}, nil
}

// affiliatePromotersStub denies every promoter; ModeAll never consults it.
type affiliatePromotersStub struct{}

func (affiliatePromotersStub) IsPromoter(context.Context, string) (bool, error) { return false, nil }

// affiliateLedgerAdapter mirrors assembly.affiliateLedger: affiliate credits go
// through billing's public idempotent commission contract.
type affiliateLedgerAdapter struct{ billing *billing.Module }

func (l affiliateLedgerAdapter) CreditCommission(ctx context.Context, req affiliateapi.CreditRequest) (affiliateapi.CreditResult, error) {
	result, err := l.billing.CreditCommission(ctx, billingapi.CommissionCreditRequest{
		EntryID:            req.EntryID,
		UserID:             req.UserID,
		OrderID:            req.OrderID,
		ReferenceKey:       req.ReferenceKey,
		ActorUserID:        req.ActorUserID,
		Memo:               req.Memo,
		AmountMicrocredits: req.AmountMicrocredits,
		CreatedAt:          req.CreatedAt,
	})
	if err != nil {
		return affiliateapi.CreditResult{}, err
	}
	return affiliateapi.CreditResult{Applied: result.Applied}, nil
}

// affiliateCreditorAdapter mirrors assembly.billingCreditor: payment's
// idempotent top-up credit lands on the billing ledger.
type affiliateCreditorAdapter struct{ billing *billing.Module }

func (c affiliateCreditorAdapter) CreditTopup(ctx context.Context, credit paymentapi.TopupCredit) (paymentapi.CreditResult, error) {
	result, err := c.billing.CreditTopup(ctx, billingapi.TopupEntry{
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

// affiliateCommissionAdapter mirrors assembly.affiliateCommissionSink: payment
// records the commission through the affiliate capability; failNext injects one
// failure to prove callback replay heals.
type affiliateCommissionAdapter struct {
	module   *affiliate.Module
	failNext error
}

func (a *affiliateCommissionAdapter) RecordCommission(ctx context.Context, req paymentapi.CommissionRequest) error {
	if a.failNext != nil {
		err := a.failNext
		a.failNext = nil
		return err
	}
	_, err := a.module.CommissionForOrder(ctx, affiliateapi.CommissionForOrderRequest{
		OrderID:          req.OrderID,
		ReferredUserID:   req.ReferredUserID,
		BaseMicrocredits: req.BaseMicrocredits,
	})
	return err
}

// affiliateTestGateway is the scripted provider gateway: Open opens a pending
// checkout and Parse normalizes the callback as paid.
type affiliateTestGateway struct{}

func (affiliateTestGateway) Open(_ context.Context, order paymentapi.PaymentOrder) (string, string, error) {
	return "prov-" + order.ID, "https://pay.example/" + order.ID, nil
}

func (affiliateTestGateway) Parse(_ context.Context, notification paymentapi.Notification) (paymentapi.Notification, error) {
	notification.Provider = "testpay"
	notification.Status = "paid"
	return notification, nil
}

func (affiliateTestGateway) Settlements(context.Context, string) ([]paymentapi.PaymentOrder, error) {
	return nil, nil
}

// Query answers "the provider does not know this order": this scripted gateway
// only exercises the callback path, and an unknown order is the documented
// no-op answer rather than an invented status.
func (affiliateTestGateway) Query(context.Context, paymentapi.PaymentOrder) (paymentapi.PaymentOrder, error) {
	return paymentapi.PaymentOrder{}, nil
}

// Close reports unsupported: this scripted gateway has no upstream cancel
// endpoint. The capability proceeds with the local close on ErrUnsupportedOperation.
func (affiliateTestGateway) Close(context.Context, paymentapi.PaymentOrder) error {
	return paymentapi.ErrUnsupportedOperation
}

// TestAffiliate_PaymentCommissionEndToEnd proves the cross-capability seam on a
// real migrated SQLite file: paid callback -> payment checkout -> billing
// top-up credit -> injected commission adapter -> affiliate commission record
// + billing commission credit.
func TestAffiliate_PaymentCommissionEndToEnd(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "affiliate-payment.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	clock := func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) }
	seq := 0
	newID := func() (string, error) {
		seq++
		return formatTestID(seq), nil
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	bs, err := billingstore.New(billingstore.Deps{DB: handle, Now: clock})
	if err != nil {
		t.Fatalf("billing store: %v", err)
	}
	as, err := affiliatestore.New(affiliatestore.Deps{DB: handle, Now: clock})
	if err != nil {
		t.Fatalf("affiliate store: %v", err)
	}
	ps, err := paymentstore.New(paymentstore.Deps{DB: handle, Now: clock})
	if err != nil {
		t.Fatalf("payment store: %v", err)
	}
	// Billing is built first, affiliate's ledger port points at billing, then
	// payment is built over the billing creditor adapter and the affiliate
	// commission adapter — the same order assembly uses.
	billingDeps, _ := contracttest.NewDeps()
	billingDeps.Ledger = bs
	billingDeps.Orders = bs
	billingDeps.Patrol = bs
	billingDeps.Shop = bs
	billingDeps.Now = clock
	billingDeps.NewID = newID
	billingDeps.Thresholds = func(string) billingapi.Thresholds { return billingapi.Thresholds{} }
	billingDeps.Facts = func(context.Context, []string) ([]billingapi.Incident, error) { return nil, nil }
	billingDeps.Audit = noopBillingAuditSink{}
	billingMod, err := billing.New(billingDeps)
	if err != nil {
		t.Fatalf("billing module: %v", err)
	}
	affiliateMod, err := affiliate.New(affiliateapi.Deps{
		Profiles:    as,
		Commissions: as,
		Reader:      as,
		Ledger:      affiliateLedgerAdapter{billing: billingMod},
		Policy:      affiliatePolicyStub{},
		Promoters:   affiliatePromotersStub{},
		Now:         clock,
		NewID:       newID,
	})
	if err != nil {
		t.Fatalf("affiliate module: %v", err)
	}
	commission := &affiliateCommissionAdapter{module: affiliateMod}
	paymentMod, err := payment.New(paymentapi.Deps{
		Payments:         ps,
		Shop:             ps,
		Gateway:          affiliateTestGateway{},
		Patrol:           ps,
		Creditor:         affiliateCreditorAdapter{billing: billingMod},
		Commissions:      commission,
		Audit:            noopBillingAuditSink{},
		ChannelConfigs:   ps,
		ShopProductWrite: ps,
		CredentialKey:    bytes.Repeat([]byte("t"), 32),
		Now:              clock,
		NewID:            newID,
		Provider:         "testpay",
	})
	if err != nil {
		t.Fatalf("payment module: %v", err)
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		 VALUES ('p1', 'p1', 500, 1000, 'CNY', 10, TRUE, ?, ?)`,
		"2026-12-15T10:00:00Z", "2026-12-15T10:00:00Z"); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO affiliate_profiles (user_id, code, commission_bps, created_at, updated_at) VALUES ('referrer-1', 'promo', 1500, ?, ?)`,
		"2026-12-15T10:00:00Z", "2026-12-15T10:00:00Z"); err != nil {
		t.Fatalf("seed affiliate profile: %v", err)
	}
	if promoter, err := affiliateMod.Bind(ctx, affiliateapi.BindRequest{Code: " PROMO ", ReferredUserID: "u1"}); err != nil || promoter != "referrer-1" {
		t.Fatalf("bind = %q, %v", promoter, err)
	}

	order, err := paymentMod.CreateOrder(ctx, "u1", "p1", "k-affiliate-e2e")
	if err != nil {
		t.Fatalf("create order: %v", err)
	}
	notification := paymentapi.Notification{
		Provider: "testpay", EventID: "evt-affiliate-e2e",
		ProviderOrderID: order.ProviderOrderID, TradeNo: "trade-affiliate-e2e",
		PaidCents: order.AmountCents, Currency: order.Currency, Signature: "good", Raw: []byte(`{}`),
	}
	count := func(table string) int64 {
		t.Helper()
		var total int64
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&total); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return total
	}

	// First delivery: the commission hook fails after the top-up committed. The
	// payer keeps the top-up, nothing is rolled back, no commission exists yet.
	commission.failNext = errors.New("injected affiliate hook failure")
	if _, err := paymentMod.HandleNotify(ctx, notification); err == nil {
		t.Fatal("first notify should surface the injected hook failure")
	}
	payer, err := billingMod.Account(ctx, "u1")
	if err != nil || payer.AvailableMicrocredits.Int64() != 500 {
		t.Fatalf("payer after hook failure = %+v, err %v; want 500 credited", payer, err)
	}
	referrer, err := billingMod.Account(ctx, "referrer-1")
	if err != nil || referrer.AvailableMicrocredits.Sign() != 0 {
		t.Fatalf("referrer after hook failure = %+v, err %v; want 0", referrer, err)
	}
	if got := count("affiliate_commissions"); got != 0 {
		t.Fatalf("affiliate commission rows after failure = %d, want 0", got)
	}
	if got := count("credit_ledger_entries"); got != 1 {
		t.Fatalf("ledger rows after failure = %d, want only the top-up row", got)
	}

	// Callback replay after the failure clears: heals exactly once.
	if _, err := paymentMod.HandleNotify(ctx, notification); err != nil {
		t.Fatalf("healing replay: %v", err)
	}
	referrer, err = billingMod.Account(ctx, "referrer-1")
	if err != nil || referrer.AvailableMicrocredits.Int64() != 75 {
		t.Fatalf("referrer after healing replay = %+v, err %v; want 75 (15%% of 500)", referrer, err)
	}
	if got := count("affiliate_commissions"); got != 1 {
		t.Fatalf("affiliate commission rows after healing replay = %d, want 1", got)
	}
	if got := count("credit_ledger_entries"); got != 2 {
		t.Fatalf("ledger rows after healing replay = %d, want top-up + one commission", got)
	}

	// Further replays never double-credit, even though the commission adapter
	// fires again and affiliate re-attempts the commission.
	if _, err := paymentMod.HandleNotify(ctx, notification); err != nil {
		t.Fatalf("second replay: %v", err)
	}
	if _, err := affiliateMod.CommissionForOrder(ctx, affiliateapi.CommissionForOrderRequest{
		OrderID: order.ID, ReferredUserID: "u1", BaseMicrocredits: *big.NewInt(500),
	}); err != nil {
		t.Fatalf("direct commission replay: %v", err)
	}
	referrer, _ = billingMod.Account(ctx, "referrer-1")
	if referrer.AvailableMicrocredits.Int64() != 75 {
		t.Fatalf("referrer after replays = %s, want 75", referrer.AvailableMicrocredits.String())
	}
	payer, _ = billingMod.Account(ctx, "u1")
	if payer.AvailableMicrocredits.Int64() != 500 {
		t.Fatalf("payer after replays = %s, want 500 credited once", payer.AvailableMicrocredits.String())
	}
	if got := count("affiliate_commissions"); got != 1 {
		t.Fatalf("affiliate commission rows after replays = %d, want 1", got)
	}
	if got := count("credit_ledger_entries"); got != 2 {
		t.Fatalf("ledger rows after replays = %d, want top-up + one commission", got)
	}
	entries, total, err := billingMod.Ledger(ctx, "referrer-1", "referral_commission", 10, 0)
	if err != nil || total != 1 || len(entries) != 1 {
		t.Fatalf("referral_commission entries = %d/%d err %v; want 1", len(entries), total, err)
	}
	if !strings.HasPrefix(entries[0].ReferenceKey, affiliateapi.ReferencePrefix) {
		t.Fatalf("commission reference key = %q, want prefix %q", entries[0].ReferenceKey, affiliateapi.ReferencePrefix)
	}
}

// TestAffiliate_RegistrationWithReferralBindsThroughSlot proves the
// identity -> affiliate late-bound slot on the real composition root: the first
// (bootstrap) registration carrying a referral_code binds the new account to
// the promoter, and the identity Profile exposes the is_promoter flag owned by
// identity.
func TestAffiliate_RegistrationWithReferralBindsThroughSlot(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "affiliate-register.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	deps := testDeps(t)
	deps.SkipPolicySeed = false
	deps.DB = db
	deps.SQLDialect = "sqlite"
	deps.Now = func() time.Time { return now }
	nextID := 0
	deps.NewID = func() (string, error) {
		nextID++
		return formatTestID(nextID), nil
	}
	graph, err := assembly.BuildSlice1(deps)
	if err != nil {
		t.Fatalf("build slice1: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO affiliate_profiles (user_id, code, commission_bps, created_at, updated_at) VALUES ('referrer-1', 'promo', 1500, ?, ?)`,
		"2026-12-15T09:00:00Z", "2026-12-15T09:00:00Z"); err != nil {
		t.Fatalf("seed affiliate profile: %v", err)
	}
	session, err := graph.Identity.RegisterVerifiedWithReferral(ctx,
		"root", "root@example.com", "root-password-1", "Root", "", true, " PROMO ", identityapi.RequestFingerprint{})
	if err != nil {
		t.Fatalf("register with referral: %v", err)
	}
	var promoter string
	if err := db.QueryRowContext(ctx,
		`SELECT referrer_user_id FROM affiliate_bindings WHERE referred_user_id = ?`, session.UserID).Scan(&promoter); err != nil {
		t.Fatalf("read affiliate binding: %v", err)
	}
	if promoter != "referrer-1" {
		t.Fatalf("bound promoter = %q, want referrer-1", promoter)
	}
	// The promoter flag is owned by identity: flipping the user row surfaces in
	// the identity Profile DTO consumed by affiliate's Promoters port.
	if _, err := db.ExecContext(ctx, `UPDATE users SET is_promoter = TRUE WHERE id = ?`, session.UserID); err != nil {
		t.Fatalf("mark promoter: %v", err)
	}
	profile, err := graph.Identity.Profile(ctx, session.UserID)
	if err != nil {
		t.Fatalf("read promoter profile: %v", err)
	}
	if !profile.IsPromoter {
		t.Fatal("identity Profile.IsPromoter = false, want true after marking the promoter")
	}
	// A bad referral code never fails the registration (best-effort binding).
	// Bootstrap is already taken, so register the second account through the
	// disabled-gate path proves nothing here; the affiliate surface already
	// pins unknown-code refusal, and the unit tests pin best-effort.
}

func formatTestID(seq int) string {
	const digits = "0123456789"
	out := []byte("00000000-0000-7000-8000-000000000000")
	pos := len(out) - 1
	for seq > 0 && pos >= 0 {
		if out[pos] == '-' {
			pos--
			continue
		}
		out[pos] = digits[seq%10]
		seq /= 10
		pos--
	}
	return string(out)
}
