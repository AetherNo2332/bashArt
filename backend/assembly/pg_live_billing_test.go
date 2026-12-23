//go:build pg_live

package assembly_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/assembly"
	billingapi "bashart/backend/capability/billing/api"
	paymentapi "bashart/backend/capability/payment/api"
	paymentstore "bashart/backend/capability/payment/store"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func newPGGraph(t *testing.T) *adminSurfaceGraph {
	t.Helper()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	deps := testDeps(t)
	deps.SkipPolicySeed = false
	deps.DB = db
	deps.SQLDialect = "postgres"
	deps.Now = func() time.Time { return now }
	idgen, err := id.New(id.Deps{Now: time.Now, Rand: rand.Reader})
	if err != nil {
		t.Fatalf("id generator: %v", err)
	}
	deps.NewID = idgen.UUIDv7
	graph, err := assembly.BuildSlice1(deps)
	if err != nil {
		t.Fatalf("build slice1: %v", err)
	}
	admin, err := graph.Identity.Register(ctx, "root", "root@example.com", "root-password-1", "Root")
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	user, err := graph.Identity.Register(ctx, "alice", "alice@example.com", "alice-password-1", "Alice")
	if err != nil {
		t.Fatalf("register user: %v", err)
	}
	return &adminSurfaceGraph{graph: graph, db: db, now: now, admin: admin, user: user}
}

func TestPG_Live_BillingSettleRefundRestore(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1_000_000), "seed"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	// token: 2 input @10 + 3 output @20 = 80; hold 1000 -> refund 920.
	o, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "pg-token-1", Microcredits: *big.NewInt(1000),
		BillingMode: "token", InputTokenPriceMicrocredits: *big.NewInt(10), OutputTokenPriceMicrocredits: *big.NewInt(20),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	o, err = g.graph.Billing.Settle(ctx, billingapi.SettleRequest{OrderID: o.ID, InputTokens: 2, OutputTokens: 3})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if o.Status != "settled" || o.ActualMicrocredits.Int64() != 80 || o.RefundedMicrocredits.Int64() != 920 {
		t.Fatalf("settle order = %+v", o)
	}
	// refundable order 500; refund with caller idem; replay; restore with usage 1 in @10 = 10.
	r, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "pg-token-2", Microcredits: *big.NewInt(500),
		BillingMode: "token", InputTokenPriceMicrocredits: *big.NewInt(10), OutputTokenPriceMicrocredits: *big.NewInt(20),
	})
	if err != nil {
		t.Fatalf("reserve2: %v", err)
	}
	rf, err := g.graph.Billing.Refund(ctx, r.ID, *big.NewInt(500), g.admin.UserID, "pg refund", "pg-key-1")
	if err != nil {
		t.Fatalf("refund: %v", err)
	}
	if rf.Status != "refunded" || rf.RefundedMicrocredits.Int64() != 500 {
		t.Fatalf("refund order = %+v", rf)
	}
	if _, err := g.graph.Billing.Refund(ctx, r.ID, *big.NewInt(500), g.admin.UserID, "pg refund", "pg-key-1"); err != nil {
		t.Fatalf("refund replay: %v", err)
	}
	rs, err := g.graph.Billing.Restore(ctx, g.admin.UserID, billingapi.SettleRequest{OrderID: r.ID, InputTokens: 1})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if rs.Status != "settled" || rs.ActualMicrocredits.Int64() != 10 || rs.RefundedMicrocredits.Int64() != 490 {
		t.Fatalf("restore order = %+v", rs)
	}
	acct, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if _, total, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0); err != nil {
		t.Fatalf("ledger page verify after settle/restore: %v", err)
	} else if total < 4 {
		t.Fatalf("ledger page total = %d, want at least 4", total)
	}
	t.Logf("PG_LIVE_OK account available=%s reserved=%s actual=%s refunded=%s", acct.AvailableMicrocredits.String(), acct.ReservedMicrocredits.String(), o.ActualMicrocredits.String(), rf.RefundedMicrocredits.String())
}

// TestPG_Live_ConcurrentRefundsDifferentKeys proves on PostgreSQL READ
// COMMITTED that two different-key whole refunds cannot both release the hold:
// the conditional order UPDATE re-enters after the winner commits, and the
// loser rolls back without writing a second ledger row.
func TestPG_Live_ConcurrentRefundsDifferentKeys(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1000), "seed"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	o, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "pg-race", Microcredits: *big.NewInt(300),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	errs := make(chan error, 2)
	for _, key := range []string{"pg-race-a", "pg-race-b"} {
		go func(k string) {
			_, err := g.graph.Billing.Refund(ctx, o.ID, *big.NewInt(300), g.admin.UserID, "race", k)
			errs <- err
		}(key)
	}
	success := 0
	illegal := 0
	for i := 0; i < 2; i++ {
		err := <-errs
		switch {
		case err == nil:
			success++
		case errors.Is(err, billingapi.ErrIllegalTransition):
			illegal++
		default:
			t.Fatalf("unexpected concurrent refund error: %v", err)
		}
	}
	if success != 1 || illegal != 1 {
		t.Fatalf("concurrent different-key refund: success=%d illegal=%d, want 1/1", success, illegal)
	}
	read, err := g.graph.Billing.Order(ctx, o.ID)
	if err != nil {
		t.Fatalf("order read: %v", err)
	}
	if read.Status != "refunded" || read.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("order after race = status %q refunded %s, want refunded 300", read.Status, read.RefundedMicrocredits.String())
	}
	var n int
	var sum int64
	if err := g.db.QueryRowContext(ctx,
		`SELECT count(*), COALESCE(sum(amount_microcredits), 0) FROM credit_ledger_entries WHERE order_id = $1 AND entry_type = 'order_refund'`,
		o.ID).Scan(&n, &sum); err != nil {
		t.Fatalf("count refund ledger: %v", err)
	}
	if n != 1 || sum != 300 {
		t.Fatalf("order_refund rows=%d sum=%d, want 1/300", n, sum)
	}
	acct, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	if acct.AvailableMicrocredits.Int64() != 1000 || acct.ReservedMicrocredits.Int64() != 0 {
		t.Fatalf("account after race = available %s reserved %s, want 1000/0", acct.AvailableMicrocredits.String(), acct.ReservedMicrocredits.String())
	}
	if _, _, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0); err != nil {
		t.Fatalf("ledger page after concurrent refund: %v", err)
	}
	t.Logf("PG_LIVE_RACE_OK success=%d illegal=%d refund_rows=%d", success, illegal, n)
}

// TestPG_Live_SettleRollbackOnLedgerFailure injects a PostgreSQL trigger that
// aborts the second settle ledger row (order_refund). The first row and the
// order's settled UPDATE must roll back with it; removing the trigger lets
// the same settle retry successfully.
func TestPG_Live_SettleRollbackOnLedgerFailure(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1000), "seed"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	o, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: "pg-rollback", Microcredits: *big.NewInt(500),
		BillingMode: "token", InputTokenPriceMicrocredits: *big.NewInt(10),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if _, err := g.db.ExecContext(ctx, `CREATE OR REPLACE FUNCTION pg_test_abort_refund() RETURNS trigger AS $$ BEGIN IF NEW.entry_type = 'order_refund' THEN RAISE EXCEPTION 'injected ledger failure'; END IF; RETURN NEW; END; $$ LANGUAGE plpgsql`); err != nil {
		t.Fatalf("create trigger function: %v", err)
	}
	if _, err := g.db.ExecContext(ctx, `CREATE TRIGGER pg_test_abort_refund_t BEFORE INSERT ON credit_ledger_entries FOR EACH ROW EXECUTE FUNCTION pg_test_abort_refund()`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if _, err := g.graph.Billing.Settle(ctx, billingapi.SettleRequest{OrderID: o.ID, InputTokens: 20}); err == nil {
		t.Fatal("settle succeeded despite injected ledger failure")
	}
	read, err := g.graph.Billing.Order(ctx, o.ID)
	if err != nil {
		t.Fatalf("order read after rollback: %v", err)
	}
	if read.Status != "reserved" || read.ActualMicrocredits.Sign() != 0 {
		t.Fatalf("order after failed settle = status %q actual %s, want reserved/0", read.Status, read.ActualMicrocredits.String())
	}
	acct, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account after rollback: %v", err)
	}
	if acct.AvailableMicrocredits.Int64() != 500 || acct.ReservedMicrocredits.Int64() != 500 {
		t.Fatalf("account after failed settle = available %s reserved %s, want 500/500", acct.AvailableMicrocredits.String(), acct.ReservedMicrocredits.String())
	}
	var n int
	if err := g.db.QueryRowContext(ctx, `SELECT count(*) FROM credit_ledger_entries WHERE order_id = $1 AND entry_type = 'order_settle'`, o.ID).Scan(&n); err != nil {
		t.Fatalf("count settle ledger after rollback: %v", err)
	}
	if n != 0 {
		t.Fatalf("order_settle rows after rollback = %d, want 0", n)
	}
	if _, err := g.db.ExecContext(ctx, `DROP TRIGGER pg_test_abort_refund_t ON credit_ledger_entries`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if _, err := g.graph.Billing.Settle(ctx, billingapi.SettleRequest{OrderID: o.ID, InputTokens: 20}); err != nil {
		t.Fatalf("settle retry after removing trigger: %v", err)
	}
	if _, _, err := g.graph.Billing.Ledger(ctx, g.user.UserID, "", 100, 0); err != nil {
		t.Fatalf("ledger page after retried settle: %v", err)
	}
	t.Logf("PG_LIVE_ROLLBACK_OK")
}

// TestPG_Live_PaidOnSubsecondBoundary is the PostgreSQL check for the
// business-day boundary: with a UTC+8 store, updates around local midnight
// (including subsecond values) belong to the correct local date, and day
// arguments are interpreted in that configured location.
func TestPG_Live_PaidOnSubsecondBoundary(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	handle, err := sqldb.Open(g.db, "postgres")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	store, err := paymentstore.New(paymentstore.Deps{
		DB:       handle,
		Now:      func() time.Time { return g.now },
		Location: time.FixedZone("UTC+8", 8*60*60),
	})
	if err != nil {
		t.Fatalf("payment store: %v", err)
	}
	if _, err := g.db.ExecContext(ctx, `INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at, kind, storage_bytes, storage_days, per_user_limit)
		VALUES ('pg-boundary', 'credits', 500, 1000, 'CNY', 20, TRUE, '2026-12-15T09:00:00Z', '2026-12-15T09:00:00Z', 'credits', 0, 0, 0)`); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	updatedAt := []time.Time{
		time.Date(2026, 12, 14, 16, 0, 0, 500_000_000, time.UTC),   // local 12-15 00:00:00.5
		time.Date(2026, 12, 15, 15, 59, 59, 999_999_999, time.UTC), // local 12-15 23:59:59.999999999
		time.Date(2026, 12, 14, 15, 59, 59, 999_999_999, time.UTC), // local 12-14 23:59:59.999999999
		time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC),             // local 12-16 00:00
	}
	for i, at := range updatedAt {
		draft := paymentapi.PaymentOrder{
			ID: fmt.Sprintf("pg-bound-%d", i), UserID: g.user.UserID, ProductID: "pg-boundary",
			Provider: "testpay", AmountCents: 1000, Currency: "CNY", Status: "pending",
			IdempotencyKey: fmt.Sprintf("pg-bound-k-%d", i), CreatedAt: g.now, UpdatedAt: g.now,
		}
		draft.CreditedMicrocredits = *big.NewInt(500)
		if _, created, err := store.Create(ctx, draft); err != nil || !created {
			t.Fatalf("create %d: created=%v err=%v", i, created, err)
		}
		paid := draft
		paid.Status, paid.StockReserved, paid.UpdatedAt = "paid", true, at
		if _, err := store.Advance(ctx, paid, "pending"); err != nil {
			t.Fatalf("advance %d: %v", i, err)
		}
	}
	day15, err := store.PaidOn(ctx, "2026-12-15")
	if err != nil {
		t.Fatalf("PaidOn 2026-12-15: %v", err)
	}
	if len(day15) != 2 {
		t.Fatalf("PaidOn 2026-12-15 = %d rows (%v), want 2 local-12-15 rows", len(day15), day15)
	}
	day14, err := store.PaidOn(ctx, "2026-12-14")
	if err != nil || len(day14) != 1 || day14[0].ID != "pg-bound-2" {
		t.Fatalf("PaidOn 2026-12-14 = %+v, err %v; want only pg-bound-2", day14, err)
	}
	day16, err := store.PaidOn(ctx, "2026-12-16")
	if err != nil || len(day16) != 1 || day16[0].ID != "pg-bound-3" {
		t.Fatalf("PaidOn 2026-12-16 = %+v, err %v; want only pg-bound-3", day16, err)
	}
	t.Logf("PG_LIVE_PAIDON_BOUNDARY_OK day15=%d day14=%d day16=%d", len(day15), len(day14), len(day16))
}

// TestPG_Live_PerUserLimitConcurrent is the I-2 PostgreSQL concurrency check:
// two concurrent CreateOrder calls for the same user/product with
// per_user_limit=1 must serialize on the topup_products row lock, so exactly
// one order is inserted and the loser gets ErrLimitExceeded.
func TestPG_Live_PerUserLimitConcurrent(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	for round := 0; round < 3; round++ {
		productID := fmt.Sprintf("pg-limit-product-%d", round)
		if _, err := g.db.ExecContext(ctx,
			`INSERT INTO topup_products (id, name, amount_microcredits, price_cents, currency, stock, active, created_at, updated_at, kind, storage_bytes, storage_days, per_user_limit)
			 VALUES ($1, $1, 500, 1000, 'CNY', 10, TRUE, '2026-12-15T09:00:00Z', '2026-12-15T09:00:00Z', 'credits', 0, 0, 1)`,
			productID); err != nil {
			t.Fatalf("seed product %s: %v", productID, err)
		}
		start := make(chan struct{})
		errs := make(chan error, 2)
		for i := 0; i < 2; i++ {
			go func(i int) {
				<-start
				_, err := g.graph.Payment.CreateOrder(ctx, g.user.UserID, productID, fmt.Sprintf("pg-limit-key-%d-%d", round, i))
				errs <- err
			}(i)
		}
		close(start)
		limitErrors := 0
		for i := 0; i < 2; i++ {
			if err := <-errs; errors.Is(err, paymentapi.ErrLimitExceeded) {
				limitErrors++
			}
		}
		var rows int
		if err := g.db.QueryRowContext(ctx,
			`SELECT count(*) FROM payment_orders WHERE user_id = $1 AND product_id = $2`,
			g.user.UserID, productID).Scan(&rows); err != nil {
			t.Fatalf("count payment orders: %v", err)
		}
		if rows != 1 || limitErrors != 1 {
			t.Fatalf("round %d: payment rows=%d limitErrors=%d, want 1/1 (per_user_limit=1)", round, rows, limitErrors)
		}
	}
	t.Logf("PG_LIVE_PER_USER_LIMIT_OK")
}

// TestPG_Live_RedeemCodeHashAndExpiry is the PostgreSQL round-trip for
// D-BILL-02 / D-BILL-01: the migrated schema stores no plaintext column, the
// admin projections expose only the suffix, the claim reads/writes by hash, and
// the expiry predicate on the conditional UPDATE refuses an expired batch with
// ErrRedeemCodeExpired while a no-expiry batch stays claimable.
func TestPG_Live_RedeemCodeHashAndExpiry(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	before, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account before: %v", err)
	}

	// The migrated schema has code_hash/code_suffix/expires_at and no plaintext
	// code column.
	columns := map[string]bool{}
	rows, err := g.db.QueryContext(ctx,
		`SELECT column_name FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'redeem_codes'`)
	if err != nil {
		t.Fatalf("read redeem_codes columns: %v", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatalf("scan redeem_codes column: %v", err)
		}
		columns[name] = true
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close columns rows: %v", err)
	}
	if columns["code"] || !columns["code_hash"] || !columns["code_suffix"] {
		t.Fatalf("redeem_codes columns = %v, want code_hash/code_suffix and no code", columns)
	}
	var expiresColumns int
	if err := g.db.QueryRowContext(ctx,
		`SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'redeem_batches' AND column_name = 'expires_at'`).Scan(&expiresColumns); err != nil {
		t.Fatalf("read redeem_batches columns: %v", err)
	}
	if expiresColumns != 1 {
		t.Fatalf("redeem_batches.expires_at columns = %d, want 1", expiresColumns)
	}

	expiry := g.now.Add(time.Hour)
	batch, err := g.graph.Billing.CreateRedeemBatch(ctx, g.admin.UserID, *big.NewInt(5000), 2, "pg hash expiry", expiry)
	if err != nil {
		t.Fatalf("create timed batch: %v", err)
	}
	if len(batch.Codes) != 2 || !batch.ExpiresAt.Equal(expiry) {
		t.Fatalf("timed batch = codes %d expires %v", len(batch.Codes), batch.ExpiresAt)
	}

	// The database row holds a 64-hex hash and a 6-character tail, not the code.
	plain := batch.Codes[0]
	var hash, suffix, rowID string
	if err := g.db.QueryRowContext(ctx,
		`SELECT code_hash, code_suffix, id FROM redeem_codes WHERE batch_id = $1 ORDER BY id LIMIT 1`, batch.ID).
		Scan(&hash, &suffix, &rowID); err != nil {
		t.Fatalf("read stored redeem code: %v", err)
	}
	if hash == plain || len(hash) != 64 || strings.Contains(hash, plain) {
		t.Fatalf("stored code_hash = %q, want a 64-hex hash that is not the plaintext", hash)
	}
	expectedSuffixes := map[string]bool{
		batch.Codes[0][len(batch.Codes[0])-6:]: true,
		batch.Codes[1][len(batch.Codes[1])-6:]: true,
	}
	if !expectedSuffixes[suffix] || suffix == plain || suffix == batch.Codes[1] {
		t.Fatalf("stored code_suffix = %q, want the 6-character tail of one emitted plaintext", suffix)
	}
	if strings.Contains(rowID, plain) {
		t.Fatalf("stored row id %q leaks the plaintext", rowID)
	}
	var plaintextRows int
	if err := g.db.QueryRowContext(ctx,
		`SELECT count(*) FROM redeem_codes WHERE batch_id = $1 AND (code_hash = $2 OR code_suffix = $2 OR id = $2)`,
		batch.ID, plain).Scan(&plaintextRows); err != nil {
		t.Fatalf("plaintext lookup: %v", err)
	}
	if plaintextRows != 0 {
		t.Fatalf("plaintext lookup matched %d rows, want 0", plaintextRows)
	}

	// Administrator projections carry only the suffix and the effective expiry.
	adminCodes, err := g.graph.Billing.ListRedeemCodes(ctx, batch.ID, billingapi.RedeemCodeQuery{})
	if err != nil || len(adminCodes.Codes) != 2 {
		t.Fatalf("admin codes = %+v err %v", adminCodes, err)
	}
	tails := map[string]bool{
		batch.Codes[0][len(batch.Codes[0])-6:]: true,
		batch.Codes[1][len(batch.Codes[1])-6:]: true,
	}
	for _, item := range adminCodes.Codes {
		if len(item.CodeSuffix) != 6 || !tails[item.CodeSuffix] {
			t.Fatalf("admin code suffix = %q, want a 6-character tail", item.CodeSuffix)
		}
		if item.CodeSuffix == batch.Codes[0] || item.CodeSuffix == batch.Codes[1] {
			t.Fatalf("admin code detail echoed a full code")
		}
		if !item.ExpiresAt.Equal(expiry) {
			t.Fatalf("admin code ExpiresAt = %v, want %v", item.ExpiresAt, expiry)
		}
	}
	detail, err := g.graph.Billing.GetRedeemCode(ctx, adminCodes.Codes[0].ID)
	if err != nil || detail.CodeSuffix != adminCodes.Codes[0].CodeSuffix || !detail.ExpiresAt.Equal(expiry) {
		t.Fatalf("admin code detail = %+v err %v", detail, err)
	}
	listedBatches, err := g.graph.Billing.ListRedeemBatches(ctx, billingapi.RedeemBatchQuery{})
	if err != nil || len(listedBatches.Batches) != 1 || !listedBatches.Batches[0].ExpiresAt.Equal(expiry) {
		t.Fatalf("admin batches = %+v err %v", listedBatches, err)
	}

	// Before expiry the code claims normally through the hash lookup.
	if _, err := g.graph.Billing.Redeem(ctx, g.user.UserID, batch.Codes[1], "127.0.0.1"); err != nil {
		t.Fatalf("claim before expiry: %v", err)
	}
	afterClaim, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil || afterClaim.AvailableMicrocredits.Cmp(new(big.Int).Add(&before.AvailableMicrocredits, big.NewInt(5000))) != 0 {
		t.Fatalf("account after claim = %+v err %v, want +5000", afterClaim, err)
	}

	// Move the stored expiry into the past: the conditional claim now refuses
	// the remaining code with the classified expiry error and credits nothing.
	if _, err := g.db.ExecContext(ctx, `UPDATE redeem_batches SET expires_at = $1 WHERE id = $2`,
		sqldb.TimeText(g.now.Add(-time.Second)), batch.ID); err != nil {
		t.Fatalf("expire batch: %v", err)
	}
	if _, err := g.graph.Billing.Redeem(ctx, g.user.UserID, batch.Codes[0], "127.0.0.1"); !errors.Is(err, billingapi.ErrRedeemCodeExpired) {
		t.Fatalf("expired claim = %v, want ErrRedeemCodeExpired", err)
	}
	afterExpired, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil || afterExpired.AvailableMicrocredits.Cmp(&afterClaim.AvailableMicrocredits) != 0 {
		t.Fatalf("expired claim moved the balance: before %s after %s err %v",
			afterClaim.AvailableMicrocredits.String(), afterExpired.AvailableMicrocredits.String(), err)
	}

	// A batch created without expires_at stays claimable even after the clock
	// that expired the previous batch.
	forever, err := g.graph.Billing.CreateRedeemBatch(ctx, g.admin.UserID, *big.NewInt(700), 1, "pg forever", time.Time{})
	if err != nil || !forever.ExpiresAt.IsZero() {
		t.Fatalf("no-expiry batch = %+v err %v", forever, err)
	}
	if _, err := g.graph.Billing.Redeem(ctx, g.user.UserID, forever.Codes[0], "127.0.0.1"); err != nil {
		t.Fatalf("claim no-expiry batch: %v", err)
	}
	final, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil || final.AvailableMicrocredits.Cmp(new(big.Int).Add(&afterExpired.AvailableMicrocredits, big.NewInt(700))) != 0 {
		t.Fatalf("account after no-expiry claim = %+v err %v, want +700", final, err)
	}
	t.Logf("PG_LIVE_REDEEM_HASH_EXPIRY_OK hash=%s suffix=%s", hash[:12], suffix)
}
