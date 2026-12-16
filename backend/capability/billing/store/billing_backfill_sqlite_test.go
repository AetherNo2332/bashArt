package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

// TestSQLite_CommitPaidIsAtomicAndTradeNoUnique is the payment credit proof on
// a real SQLite transaction: the paid order, its payment_topup ledger row and
// the balance move commit together; a duplicate provider trade number rolls the
// whole transaction back; and a ledger failure leaves the order pending.
func TestSQLite_CommitPaidIsAtomicAndTradeNoUnique(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-1','credits',500,1000,'CNY',10,TRUE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	draft := api.PaymentOrder{
		ID: "pay-1", UserID: "u1", ProductID: "prod-1", Provider: "testpay",
		AmountCents: 1000, Currency: "CNY", Status: "pending", IdempotencyKey: "k1",
		CreatedAt: fixedAt, UpdatedAt: fixedAt,
	}
	draft.CreditedMicrocredits = bigOf(500)
	order, created, err := s.Create(ctx, draft)
	if err != nil || !created {
		t.Fatalf("create: created=%v err=%v", created, err)
	}

	entry := api.LedgerEntry{
		ID: "e1", UserID: "u1", EntryType: "payment_topup", ReferenceKey: "payment:" + order.ID,
		OrderID: order.ID, Memo: "payment", CreatedAt: fixedAt,
	}
	entry.AmountMicrocredits = bigOf(500)
	entry.AvailableDeltaMicrocredits = bigOf(500)

	paid := order
	paid.Status = "paid"
	paid.TradeNo = "trade-1"
	paid.PaidCents = 1000
	paid.PayURL = "https://pay.example/pay-1"
	paid.UpdatedAt = fixedAt
	stored, err := s.CommitPaid(ctx, paid, "pending", entry)
	if err != nil {
		t.Fatalf("commit paid: %v", err)
	}
	if stored.Status != "paid" || stored.TradeNo != "trade-1" {
		t.Fatalf("stored = %+v", stored)
	}
	if status := textValue(t, db, `SELECT status FROM payment_orders WHERE id = ?`, "pay-1"); status != "paid" {
		t.Fatalf("stored status = %q", status)
	}
	if tradeNo := textValue(t, db, `SELECT trade_no FROM payment_orders WHERE id = ?`, "pay-1"); tradeNo != "trade-1" {
		t.Fatalf("stored trade_no = %q", tradeNo)
	}
	if paidCents := intValue(t, db, `SELECT paid_cents FROM payment_orders WHERE id = ?`, "pay-1"); paidCents != 1000 {
		t.Fatalf("stored paid_cents = %d", paidCents)
	}
	if payURL := textValue(t, db, `SELECT pay_url FROM payment_orders WHERE id = ?`, "pay-1"); payURL != "https://pay.example/pay-1" {
		t.Fatalf("stored pay_url = %q", payURL)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = 'u1'`); available != 500 {
		t.Fatalf("available after credit = %d, want 500", available)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE reference_key = ?`, "payment:pay-1"); rows != 1 {
		t.Fatalf("payment_topup rows = %d, want 1", rows)
	}

	// Replaying the paid transition is an illegal transition and moves nothing.
	if _, err := s.CommitPaid(ctx, paid, "pending", entry); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("paid replay: want ErrIllegalTransition, got %v", err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); rows != 1 {
		t.Fatalf("ledger rows after replay = %d, want 1", rows)
	}

	// A second order reusing the same provider trade number is rolled back: no
	// paid row, no trade_no persisted and no second credit.
	second := draft
	second.ID, second.IdempotencyKey = "pay-2", "k2"
	if _, created, err := s.Create(ctx, second); err != nil || !created {
		t.Fatalf("create second: created=%v err=%v", created, err)
	}
	secondEntry := entry
	secondEntry.ID, secondEntry.OrderID, secondEntry.ReferenceKey = "e2", "pay-2", "payment:pay-2"
	secondPaid := second
	secondPaid.Status, secondPaid.TradeNo, secondPaid.PaidCents, secondPaid.UpdatedAt = "paid", "trade-1", 1000, fixedAt
	if _, err := s.CommitPaid(ctx, secondPaid, "pending", secondEntry); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("duplicate trade_no: want ErrInvalidRequest, got %v", err)
	}
	if status := textValue(t, db, `SELECT status FROM payment_orders WHERE id = ?`, "pay-2"); status != "pending" {
		t.Fatalf("duplicate trade_no order status = %q, want pending (rollback)", status)
	}
	if tradeNo := textValue(t, db, `SELECT trade_no FROM payment_orders WHERE id = ?`, "pay-2"); tradeNo != "" {
		t.Fatalf("duplicate trade_no order persisted trade_no=%q, want empty (rollback)", tradeNo)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); rows != 1 {
		t.Fatalf("ledger rows after duplicate trade_no = %d, want 1", rows)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = 'u1'`); available != 500 {
		t.Fatalf("available after duplicate trade_no = %d, want 500", available)
	}

	// A ledger failure inside CommitPaid rolls the paid order write back too.
	third := draft
	third.ID, third.IdempotencyKey = "pay-3", "k3"
	if _, created, err := s.Create(ctx, third); err != nil || !created {
		t.Fatalf("create third: created=%v err=%v", created, err)
	}
	pre := api.LedgerEntry{
		ID: "e3-pre", UserID: "u1", EntryType: "payment_topup", ReferenceKey: "payment:pay-3",
		OrderID: "pay-3", CreatedAt: fixedAt,
	}
	pre.AmountMicrocredits = bigOf(1)
	if _, applied, err := s.Apply(ctx, pre, bigOf(1), bigOf(0)); err != nil || !applied {
		t.Fatalf("pre-apply: applied=%v err=%v", applied, err)
	}
	thirdEntry := entry
	thirdEntry.ID, thirdEntry.OrderID, thirdEntry.ReferenceKey = "e3", "pay-3", "payment:pay-3"
	thirdPaid := third
	thirdPaid.Status, thirdPaid.TradeNo, thirdPaid.PaidCents, thirdPaid.UpdatedAt = "paid", "trade-3", 1000, fixedAt
	if _, err := s.CommitPaid(ctx, thirdPaid, "pending", thirdEntry); err == nil {
		t.Fatal("a duplicate ledger reference was committed")
	}
	if status := textValue(t, db, `SELECT status FROM payment_orders WHERE id = ?`, "pay-3"); status != "pending" {
		t.Fatalf("ledger failure left order status = %q, want pending", status)
	}
	if tradeNo := textValue(t, db, `SELECT trade_no FROM payment_orders WHERE id = ?`, "pay-3"); tradeNo != "" {
		t.Fatalf("ledger failure left trade_no = %q, want empty", tradeNo)
	}
	if available := intValue(t, db, `SELECT available_microcredits FROM credit_accounts WHERE user_id = 'u1'`); available != 501 {
		t.Fatalf("available after failed commit = %d, want 501 (only the pre-applied row)", available)
	}
}

// TestSQLite_RecordReconciliationUpsertsSameDay proves the day-keyed upsert:
// a second run replaces the header and the old item rows, leaving one run per
// day and only the latest items.
func TestSQLite_RecordReconciliationUpsertsSameDay(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	first := api.ReconcileReport{
		Day: "2026-12-15", RunID: "run-1", Checked: 1, Mismatched: 0,
		Items: []string{"matched|p1|1000 cents"},
	}
	if err := s.RecordReconciliation(ctx, first); err != nil {
		t.Fatalf("first run: %v", err)
	}
	second := api.ReconcileReport{
		Day: "2026-12-15", RunID: "run-2", Checked: 2, Mismatched: 1,
		Items: []string{"missing_order||ref-1", "amount_mismatch|p1|local 100 provider 200"},
	}
	if err := s.RecordReconciliation(ctx, second); err != nil {
		t.Fatalf("second same-day run: %v", err)
	}
	if runs := countRows(t, db, `SELECT COUNT(*) FROM payment_reconciliation_runs WHERE day = ?`, "2026-12-15"); runs != 1 {
		t.Fatalf("runs for the day = %d, want 1", runs)
	}
	if id := textValue(t, db, `SELECT id FROM payment_reconciliation_runs WHERE day = ?`, "2026-12-15"); id != "run-2" {
		t.Fatalf("stored run id = %q, want run-2", id)
	}
	if checked := intValue(t, db, `SELECT checked FROM payment_reconciliation_runs WHERE day = ?`, "2026-12-15"); checked != 2 {
		t.Fatalf("stored checked = %d, want 2", checked)
	}
	if items := countRows(t, db, `SELECT COUNT(*) FROM payment_reconciliation_items WHERE run_id = ?`, "run-2"); items != 2 {
		t.Fatalf("items for run-2 = %d, want 2", items)
	}
	if items := countRows(t, db, `SELECT COUNT(*) FROM payment_reconciliation_items WHERE run_id = ?`, "run-1"); items != 0 {
		t.Fatalf("old run items = %d, want 0", items)
	}
	if err := s.RecordReconciliation(ctx, api.ReconcileReport{Day: "2026-12-16", RunID: "run-3", Checked: 0}); err != nil {
		t.Fatalf("another day: %v", err)
	}
	if runs := countRows(t, db, `SELECT COUNT(*) FROM payment_reconciliation_runs`); runs != 2 {
		t.Fatalf("runs across two days = %d, want 2", runs)
	}
}

// TestSQLite_PaidOnAndExpired pins the day-filtered paid list and the oldest-
// first expired pending list the reconcile and close use.
func TestSQLite_PaidOnAndExpired(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-1','credits',500,1000,'CNY',10,TRUE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	mkDraft := func(id, key string, created time.Time) api.PaymentOrder {
		draft := api.PaymentOrder{
			ID: id, UserID: "u1", ProductID: "prod-1", Provider: "testpay",
			AmountCents: 1000, Currency: "CNY", Status: "pending", IdempotencyKey: key,
			CreatedAt: created, UpdatedAt: created,
		}
		draft.CreditedMicrocredits = bigOf(500)
		return draft
	}
	// paid-1 is paid on 2026-12-14; paid-2 on 2026-12-15.
	for _, tc := range []struct {
		id, key string
		paidAt  time.Time
	}{
		{"paid-1", "kp1", fixedAt.Add(time.Hour)},
		{"paid-2", "kp2", fixedAt.Add(25 * time.Hour)},
	} {
		draft := mkDraft(tc.id, tc.key, fixedAt)
		if _, created, err := s.Create(ctx, draft); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", tc.id, created, err)
		}
		paid := draft
		paid.Status, paid.StockReserved, paid.UpdatedAt = "paid", true, tc.paidAt
		if _, err := s.Advance(ctx, paid, "pending"); err != nil {
			t.Fatalf("advance %s: %v", tc.id, err)
		}
	}
	day14, err := s.PaidOn(ctx, "2026-12-14")
	if err != nil {
		t.Fatalf("paid on 12-14: %v", err)
	}
	if len(day14) != 1 || day14[0].ID != "paid-1" {
		t.Fatalf("paid on 12-14 = %+v, want paid-1", day14)
	}
	day15, err := s.PaidOn(ctx, "2026-12-15")
	if err != nil || len(day15) != 1 || day15[0].ID != "paid-2" {
		t.Fatalf("paid on 12-15 = %+v, err %v; want paid-2", day15, err)
	}

	// Two pending checkouts: older first, and a newer one outside the cutoff.
	older := mkDraft("exp-1", "ke1", fixedAt.Add(-time.Minute))
	newer := mkDraft("exp-2", "ke2", fixedAt)
	for _, draft := range []api.PaymentOrder{newer, older} {
		if _, created, err := s.Create(ctx, draft); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", draft.ID, created, err)
		}
	}
	expired, err := s.Expired(ctx, fixedAt.Add(31*time.Minute), 10)
	if err != nil {
		t.Fatalf("expired: %v", err)
	}
	if len(expired) != 2 || expired[0].ID != "exp-1" || expired[1].ID != "exp-2" {
		t.Fatalf("expired = %+v, want oldest-first exp-1, exp-2", expired)
	}
	one, err := s.Expired(ctx, fixedAt.Add(31*time.Minute), 1)
	if err != nil || len(one) != 1 || one[0].ID != "exp-1" {
		t.Fatalf("expired limit 1 = %+v, err %v", one, err)
	}
	none, err := s.Expired(ctx, fixedAt.Add(-time.Hour), 10)
	if err != nil || len(none) != 0 {
		t.Fatalf("expired before the window = %+v, err %v", none, err)
	}
}

// TestSQLite_ScanCreatedBeforePagesByCreatedAtAndID walks the explicit
// (created_at, id) cursor on a real table: same-timestamp rows order by id
// descending, a zero cursor starts at the newest row and pages never repeat or
// skip a row.
func TestSQLite_ScanCreatedBeforePagesByCreatedAtAndID(t *testing.T) {
	s, _ := openSQLite(t)
	ctx := context.Background()
	insert := func(id string, createdAt time.Time) {
		t.Helper()
		order := api.Order{
			ID: id, UserID: "u1", Capability: "video", Status: "running",
			CreatedAt: createdAt, UpdatedAt: createdAt,
		}
		if _, created, err := s.Insert(ctx, order); err != nil || !created {
			t.Fatalf("insert %s: created=%v err=%v", id, created, err)
		}
	}
	insert("o6", fixedAt.Add(-time.Minute))
	for _, id := range []string{"o1", "o2", "o3", "o4", "o5"} {
		insert(id, fixedAt)
	}

	var (
		seen      []string
		cursorAt  time.Time
		cursorID  string
		pageCount int
	)
	for {
		page, err := s.ScanCreatedBefore(ctx, []string{"running"}, cursorAt, cursorID, 2)
		if err != nil {
			t.Fatalf("page: %v", err)
		}
		pageCount++
		if len(page) == 0 {
			break
		}
		for _, order := range page {
			seen = append(seen, order.ID)
		}
		last := page[len(page)-1]
		cursorAt, cursorID = last.CreatedAt, last.ID
		if pageCount > 10 {
			t.Fatal("cursor scan did not terminate")
		}
	}
	want := []string{"o5", "o4", "o3", "o2", "o1", "o6"}
	if strings.Join(seen, ",") != strings.Join(want, ",") {
		t.Fatalf("cursor order = %v, want %v", seen, want)
	}
}

// TestSQLite_ProductReadsD10FieldsAndPerUserLimit covers the D10 columns and
// the atomic per-user purchase cap in the checkout transaction.
func TestSQLite_ProductReadsD10FieldsAndPerUserLimit(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at, kind, storage_bytes, storage_days, per_user_limit)
		VALUES ('storage-1','1GB',0,9900,'CNY',5,TRUE,?,?,'storage',1073741824,30,2)`, queryTime(fixedAt), queryTime(fixedAt))
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at, kind, per_user_limit)
		VALUES ('limited-1','starter',500,1000,'CNY',5,TRUE,?,?,'credits',1)`, queryTime(fixedAt), queryTime(fixedAt))

	storage, err := s.Product(ctx, "storage-1")
	if err != nil {
		t.Fatalf("read storage product: %v", err)
	}
	if storage.Kind != "storage" || storage.StorageBytes != 1<<30 || storage.StorageDays != 30 || storage.PerUserLimit != 2 {
		t.Fatalf("storage product = %+v", storage)
	}

	mkDraft := func(id, userID, key string) api.PaymentOrder {
		draft := api.PaymentOrder{
			ID: id, UserID: userID, ProductID: "limited-1", Provider: "testpay",
			AmountCents: 1000, Currency: "CNY", Status: "pending", IdempotencyKey: key,
			CreatedAt: fixedAt, UpdatedAt: fixedAt,
		}
		draft.CreditedMicrocredits = bigOf(500)
		return draft
	}
	if _, created, err := s.Create(ctx, mkDraft("lim-1", "u1", "k1")); err != nil || !created {
		t.Fatalf("first limited order: created=%v err=%v", created, err)
	}
	if _, _, err := s.Create(ctx, mkDraft("lim-2", "u1", "k2")); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("second limited order: want ErrLimitExceeded, got %v", err)
	}
	if rows := countRows(t, db, `SELECT COUNT(*) FROM payment_orders WHERE user_id = 'u1' AND product_id = 'limited-1'`); rows != 1 {
		t.Fatalf("u1 payment orders = %d, want 1 (the refused insert rolled back)", rows)
	}
	if _, created, err := s.Create(ctx, mkDraft("lim-u2", "u2", "k3")); err != nil || !created {
		t.Fatalf("another user's order: created=%v err=%v", created, err)
	}
}

// TestSQLite_BindingJoinsCommissionBPS pins the referral binding lookup used
// by the payment commission: the referrer and its profile bps come from the
// binding, and an unbound user is the zero result.
func TestSQLite_BindingJoinsCommissionBPS(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO referral_profiles (user_id, code, commission_bps, created_at, updated_at)
		VALUES ('u-ref','refcode',1500,?,?)`, queryTime(fixedAt), queryTime(fixedAt))
	seed(t, db, `INSERT INTO referral_bindings (id, referrer_user_id, referred_user_id, created_at)
		VALUES ('b1','u-ref','u-new',?)`, queryTime(fixedAt))

	referrer, bps, err := s.Binding(ctx, "u-new")
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if referrer != "u-ref" || bps != 1500 {
		t.Fatalf("binding = %q/%d, want u-ref/1500", referrer, bps)
	}
	referrer, bps, err = s.Binding(ctx, "u-stranger")
	if err != nil || referrer != "" || bps != 0 {
		t.Fatalf("unbound = %q/%d err %v, want zero", referrer, bps, err)
	}
}

// TestSQLite_NotificationRetryColumns pins the notification inbox retry columns
// added by the backfill migration: attempts, next_attempt_at and last_error are
// storable on payment_notifications and default to zero/empty on a fresh row.
func TestSQLite_NotificationRetryColumns(t *testing.T) {
	_, db := openSQLite(t)
	seed(t, db, `INSERT INTO payment_notifications
		(id, provider, provider_event_id, signature, raw_body, status, created_at, attempts, next_attempt_at, last_error)
		VALUES ('n-failed','testpay','evt-1','sig','{}','failed',?,3,?,'boom')`,
		queryTime(fixedAt), queryTime(fixedAt.Add(15*time.Second)))
	seed(t, db, `INSERT INTO payment_notifications
		(id, provider, provider_event_id, signature, raw_body, status, created_at)
		VALUES ('n-fresh','testpay','evt-2','sig','{}','processed',?)`, queryTime(fixedAt))

	if attempts := intValue(t, db, `SELECT attempts FROM payment_notifications WHERE id = 'n-failed'`); attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
	if next := textValue(t, db, `SELECT next_attempt_at FROM payment_notifications WHERE id = 'n-failed'`); next != queryTime(fixedAt.Add(15*time.Second)) {
		t.Fatalf("next_attempt_at = %q", next)
	}
	if lastErr := textValue(t, db, `SELECT last_error FROM payment_notifications WHERE id = 'n-failed'`); lastErr != "boom" {
		t.Fatalf("last_error = %q", lastErr)
	}
	if attempts := intValue(t, db, `SELECT attempts FROM payment_notifications WHERE id = 'n-fresh'`); attempts != 0 {
		t.Fatalf("fresh row attempts = %d, want 0", attempts)
	}
}

// TestSQLite_PaidOnSubsecondDayBoundaries is the I-1 regression: stored
// timestamps are variable-width RFC3339Nano TEXT, so a text range boundary
// drops fractional-second values inside the first second of the day. PaidOn
// must classify by the fixed-width UTC date prefix.
func TestSQLite_PaidOnSubsecondDayBoundaries(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-1','credits',500,1000,'CNY',20,TRUE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	cases := []struct {
		id      string
		key     string
		updated time.Time
		day     string
	}{
		{"pay-sub-500", "k-sub-500", time.Date(2026, 12, 15, 0, 0, 0, 500_000_000, time.UTC), "2026-12-15"},
		{"pay-sub-nano", "k-sub-nano", time.Date(2026, 12, 15, 0, 0, 0, 1, time.UTC), "2026-12-15"},
		{"pay-prev-last", "k-prev-last", time.Date(2026, 12, 14, 23, 59, 59, 999_999_999, time.UTC), "2026-12-14"},
		{"pay-day-last", "k-day-last", time.Date(2026, 12, 15, 23, 59, 59, 999_999_999, time.UTC), "2026-12-15"},
		{"pay-next-first", "k-next-first", time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), "2026-12-16"},
	}
	for _, tc := range cases {
		draft := api.PaymentOrder{
			ID: tc.id, UserID: "u1", ProductID: "prod-1", Provider: "testpay",
			AmountCents: 1000, Currency: "CNY", Status: "pending", IdempotencyKey: tc.key,
			CreatedAt: fixedAt, UpdatedAt: fixedAt,
		}
		draft.CreditedMicrocredits = bigOf(500)
		if _, created, err := s.Create(ctx, draft); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", tc.id, created, err)
		}
		paid := draft
		paid.Status, paid.StockReserved, paid.UpdatedAt = "paid", true, tc.updated
		if _, err := s.Advance(ctx, paid, "pending"); err != nil {
			t.Fatalf("advance %s: %v", tc.id, err)
		}
	}

	for _, day := range []string{"2026-12-15", " 2026-12-15 "} {
		rows, err := s.PaidOn(ctx, day)
		if err != nil {
			t.Fatalf("PaidOn(%q): %v", day, err)
		}
		got := make(map[string]bool, len(rows))
		for _, row := range rows {
			got[row.ID] = true
		}
		for _, want := range []string{"pay-sub-500", "pay-sub-nano", "pay-day-last"} {
			if !got[want] {
				t.Fatalf("PaidOn(%q) missing %s (rows=%v)", day, want, rows)
			}
		}
		if len(rows) != 3 {
			t.Fatalf("PaidOn(%q) rows = %d (%v), want 3", day, len(rows), rows)
		}
	}
	for day, wantID := range map[string]string{
		"2026-12-14": "pay-prev-last",
		"2026-12-16": "pay-next-first",
	} {
		rows, err := s.PaidOn(ctx, day)
		if err != nil || len(rows) != 1 || rows[0].ID != wantID {
			t.Fatalf("PaidOn(%q) = %+v, err %v; want only %s", day, rows, err, wantID)
		}
	}
}

// TestSQLite_PaidOnUsesConfiguredBusinessDay pins the W4 R4 semantic: the day
// argument is a date in the store's configured Location, not always UTC. With
// UTC+8 a paid update at 16:00Z belongs to the next local day, and an update
// just before that boundary belongs to the previous local day.
func TestSQLite_PaidOnUsesConfiguredBusinessDay(t *testing.T) {
	s, db := openSQLite(t)
	s.location = time.FixedZone("UTC+8", 8*60*60)
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-1','credits',500,1000,'CNY',20,TRUE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	cases := []struct {
		id      string
		key     string
		updated time.Time
		day     string
	}{
		{"pay-local-start", "k-local-start", time.Date(2026, 12, 14, 16, 0, 0, 500_000_000, time.UTC), "2026-12-15"},
		{"pay-local-before", "k-local-before", time.Date(2026, 12, 14, 15, 59, 59, 999_999_999, time.UTC), "2026-12-14"},
		{"pay-local-end", "k-local-end", time.Date(2026, 12, 15, 15, 59, 59, 999_999_999, time.UTC), "2026-12-15"},
		{"pay-local-next", "k-local-next", time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC), "2026-12-16"},
	}
	for _, tc := range cases {
		draft := api.PaymentOrder{
			ID: tc.id, UserID: "u1", ProductID: "prod-1", Provider: "testpay",
			AmountCents: 1000, Currency: "CNY", Status: "pending", IdempotencyKey: tc.key,
			CreatedAt: fixedAt, UpdatedAt: fixedAt,
		}
		draft.CreditedMicrocredits = bigOf(500)
		if _, created, err := s.Create(ctx, draft); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", tc.id, created, err)
		}
		paid := draft
		paid.Status, paid.StockReserved, paid.UpdatedAt = "paid", true, tc.updated
		if _, err := s.Advance(ctx, paid, "pending"); err != nil {
			t.Fatalf("advance %s: %v", tc.id, err)
		}
	}
	want := map[string][]string{
		"2026-12-14": {"pay-local-before"},
		"2026-12-15": {"pay-local-start", "pay-local-end"},
		"2026-12-16": {"pay-local-next"},
	}
	for day, wantIDs := range want {
		rows, err := s.PaidOn(ctx, day)
		if err != nil {
			t.Fatalf("PaidOn(%q): %v", day, err)
		}
		got := make(map[string]bool, len(rows))
		for _, row := range rows {
			got[row.ID] = true
		}
		if len(rows) != len(wantIDs) {
			t.Fatalf("PaidOn(%q) rows = %v, want %v", day, got, wantIDs)
		}
		for _, id := range wantIDs {
			if !got[id] {
				t.Fatalf("PaidOn(%q) missing %s (rows=%v)", day, id, got)
			}
		}
	}
}

// TestSQLite_ExpiredSameSecondBoundaries is the Expired half of I-1: an order
// created at 00:00:00Z or 00:00:00.000000001Z must be expired by a
// 00:00:00.000000001Z cutoff, while 00:00:00.5Z must not, even though variable-
// width TEXT comparison would order those strings incorrectly.
func TestSQLite_ExpiredSameSecondBoundaries(t *testing.T) {
	s, db := openSQLite(t)
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-1','credits',500,1000,'CNY',20,TRUE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	cases := []struct {
		id      string
		key     string
		created time.Time
	}{
		{"exp-zero", "k-exp-zero", time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)},
		{"exp-nano", "k-exp-nano", time.Date(2026, 12, 15, 0, 0, 0, 1, time.UTC)},
		{"exp-500ms", "k-exp-500", time.Date(2026, 12, 15, 0, 0, 0, 500_000_000, time.UTC)},
		{"exp-prev-last", "k-exp-prev", time.Date(2026, 12, 14, 23, 59, 59, 999_999_999, time.UTC)},
	}
	for _, tc := range cases {
		draft := api.PaymentOrder{
			ID: tc.id, UserID: "u1", ProductID: "prod-1", Provider: "testpay",
			AmountCents: 1000, Currency: "CNY", Status: "pending", IdempotencyKey: tc.key,
			CreatedAt: tc.created, UpdatedAt: tc.created,
		}
		draft.CreditedMicrocredits = bigOf(500)
		if _, created, err := s.Create(ctx, draft); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", tc.id, created, err)
		}
	}
	before := time.Date(2026, 12, 15, 0, 0, 0, 1, time.UTC)
	rows, err := s.Expired(ctx, before, 10)
	if err != nil {
		t.Fatalf("expired: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expired rows = %d (%v), want 3", len(rows), rows)
	}
	// Oldest first: the previous day's last instant, then 00:00:00Z, then 00:00:00.000000001Z.
	want := []string{"exp-prev-last", "exp-zero", "exp-nano"}
	for i, id := range want {
		if rows[i].ID != id {
			t.Fatalf("expired[%d] = %s, want %s (all=%v)", i, rows[i].ID, id, rows)
		}
	}
	limited, err := s.Expired(ctx, before, 2)
	if err != nil || len(limited) != 2 || limited[0].ID != "exp-prev-last" || limited[1].ID != "exp-zero" {
		t.Fatalf("expired limit 2 = %+v, err %v", limited, err)
	}
}

// TestSQLite_PaidOnUsesConfiguredBusinessDayAcrossDST exercises a real
// timezone with DST transitions (America/New_York): spring-forward is a 23-hour
// local day and fall-back is a 25-hour local day. Both local midnights convert
// to different UTC instants, so a fixed UTC+offset or a UTC date prefix would
// classify these rows on the wrong day.
func TestSQLite_PaidOnUsesConfiguredBusinessDayAcrossDST(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load America/New_York: %v", err)
	}
	s, db := openSQLite(t)
	s.location = location
	ctx := context.Background()
	seed(t, db, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at)
		VALUES ('prod-1','credits',500,1000,'CNY',20,TRUE,?,?)`, queryTime(fixedAt), queryTime(fixedAt))

	cases := []struct {
		id      string
		key     string
		updated time.Time
	}{
		// 2026-03-08: 00:00 EST = 05:00Z, next local midnight 00:00 EDT = 04:00Z (23h day).
		{"pay-spring-before", "k-spring-before", time.Date(2026, 3, 8, 4, 59, 59, 999_999_999, time.UTC)},
		{"pay-spring-start", "k-spring-start", time.Date(2026, 3, 8, 5, 0, 0, 500_000_000, time.UTC)},
		{"pay-spring-end", "k-spring-end", time.Date(2026, 3, 9, 3, 59, 59, 999_999_999, time.UTC)},
		{"pay-spring-after", "k-spring-after", time.Date(2026, 3, 9, 4, 0, 0, 0, time.UTC)},
		// 2026-11-01: 00:00 EDT = 04:00Z, next local midnight 00:00 EST = 05:00Z (25h day).
		{"pay-fall-before", "k-fall-before", time.Date(2026, 11, 1, 3, 59, 59, 999_999_999, time.UTC)},
		{"pay-fall-start", "k-fall-start", time.Date(2026, 11, 1, 4, 0, 0, 500_000_000, time.UTC)},
		{"pay-fall-end", "k-fall-end", time.Date(2026, 11, 2, 4, 59, 59, 999_999_999, time.UTC)},
		{"pay-fall-after", "k-fall-after", time.Date(2026, 11, 2, 5, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		draft := api.PaymentOrder{
			ID: tc.id, UserID: "u1", ProductID: "prod-1", Provider: "testpay",
			AmountCents: 1000, Currency: "CNY", Status: "pending", IdempotencyKey: tc.key,
			CreatedAt: fixedAt, UpdatedAt: fixedAt,
		}
		draft.CreditedMicrocredits = bigOf(500)
		if _, created, err := s.Create(ctx, draft); err != nil || !created {
			t.Fatalf("create %s: created=%v err=%v", tc.id, created, err)
		}
		paid := draft
		paid.Status, paid.StockReserved, paid.UpdatedAt = "paid", true, tc.updated
		if _, err := s.Advance(ctx, paid, "pending"); err != nil {
			t.Fatalf("advance %s: %v", tc.id, err)
		}
	}
	want := map[string][]string{
		"2026-03-07": {"pay-spring-before"},
		"2026-03-08": {"pay-spring-start", "pay-spring-end"},
		"2026-03-09": {"pay-spring-after"},
		"2026-10-31": {"pay-fall-before"},
		"2026-11-01": {"pay-fall-start", "pay-fall-end"},
		"2026-11-02": {"pay-fall-after"},
	}
	for day, wantIDs := range want {
		rows, err := s.PaidOn(ctx, day)
		if err != nil {
			t.Fatalf("PaidOn(%q): %v", day, err)
		}
		got := make(map[string]bool, len(rows))
		for _, row := range rows {
			got[row.ID] = true
		}
		if len(rows) != len(wantIDs) {
			t.Fatalf("PaidOn(%q) rows = %v, want %v", day, got, wantIDs)
		}
		for _, id := range wantIDs {
			if !got[id] {
				t.Fatalf("PaidOn(%q) missing %s (rows=%v)", day, id, got)
			}
		}
	}
}
