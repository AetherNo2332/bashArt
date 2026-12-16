//go:build pg_live

package assembly_test

import (
	"context"
	"errors"
	"math/big"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/foundation/tx"
)

// pgCountOn runs one COUNT(*) through the callback's open transaction handle.
func pgCountOn(t *testing.T, tn tx.Tx, query string, args ...any) int {
	t.Helper()
	rows, err := tn.Query(context.Background(), query, args...)
	if err != nil {
		t.Fatalf("count on tx %q: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		t.Fatalf("count on tx %q returned no row (err=%v)", query, rows.Err())
	}
	var n int
	if err := rows.Scan(&n); err != nil {
		t.Fatalf("scan count %q: %v", query, err)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %q: %v", query, err)
	}
	return n
}

// TestPG_Live_ReserveThenTransaction is the PostgreSQL proof of the transactional
// Reserve seam: the callback runs after the order and hold are visible inside the
// same transaction and writes its task row through tx.Tx; a failure rolls the
// order, the hold ledger, the balance movement and the callback's own row back
// together; a replay returns the stored order without executing the callback.
func TestPG_Live_ReserveThenTransaction(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	if _, err := g.graph.Billing.AdminGrant(ctx, g.admin.UserID, g.user.UserID, *big.NewInt(1_000_000), "seed"); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if _, err := g.db.ExecContext(ctx, `CREATE TABLE reserve_then_live_tasks (
		id TEXT PRIMARY KEY,
		order_id TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create test task table: %v", err)
	}

	const keyOK = "pg-reserve-then-ok"
	var (
		calls     int
		sawOrder  bool
		sawHold   int
		orderIDIn string
	)
	order, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: keyOK, Microcredits: *big.NewInt(1000),
		Then: func(tn tx.Tx) error {
			calls++
			rows, err := tn.Query(ctx,
				`SELECT id FROM billing_orders WHERE user_id = $1 AND idempotency_key = $2`, g.user.UserID, keyOK)
			if err != nil {
				return err
			}
			defer func() { _ = rows.Close() }()
			if rows.Next() {
				sawOrder = rows.Scan(&orderIDIn) == nil
			}
			if err := rows.Err(); err != nil {
				return err
			}
			sawHold = pgCountOn(t, tn,
				`SELECT COUNT(*) FROM credit_ledger_entries WHERE user_id = $1 AND entry_type = 'order_reserve'`, g.user.UserID)
			_, err = tn.Exec(ctx,
				`INSERT INTO reserve_then_live_tasks (id, order_id) VALUES ($1, $2)`, "task-ok", orderIDIn)
			return err
		},
	})
	if err != nil {
		t.Fatalf("reserve with Then: %v", err)
	}
	if calls != 1 || !sawOrder || sawHold != 1 {
		t.Fatalf("callback state: calls=%d sawOrder=%v sawHold=%d, want 1/true/1", calls, sawOrder, sawHold)
	}
	if order.Status != "reserved" || order.ReservedMicrocredits.Int64() != 1000 {
		t.Fatalf("reserved order = %+v, want reserved 1000", order)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM reserve_then_live_tasks WHERE id = $1 AND order_id = $2`, "task-ok", order.ID); got != 1 {
		t.Fatalf("task row after commit = %d, want 1 linked to %s", got, order.ID)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM billing_orders WHERE idempotency_key = $1`, keyOK); got != 1 {
		t.Fatalf("billing_orders rows = %d, want 1", got)
	}
	acct, err := g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account after success: %v", err)
	}
	if acct.AvailableMicrocredits.Int64() != 999_000 || acct.ReservedMicrocredits.Int64() != 1000 {
		t.Fatalf("account after success = available %s reserved %s, want 999000/1000",
			acct.AvailableMicrocredits.String(), acct.ReservedMicrocredits.String())
	}

	// Replay: the callback must not run again and no second task row appears.
	calls = 0
	replayed, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: keyOK, Microcredits: *big.NewInt(1000),
		Then: func(tn tx.Tx) error {
			calls++
			_, err := tn.Exec(ctx, `INSERT INTO reserve_then_live_tasks (id, order_id) VALUES ($1, $2)`, "task-replay", order.ID)
			return err
		},
	})
	if err != nil {
		t.Fatalf("replay reserve: %v", err)
	}
	if calls != 0 {
		t.Fatalf("replay ran Then %d time(s), want 0", calls)
	}
	if replayed.ID != order.ID {
		t.Fatalf("replay order id = %q, want %q", replayed.ID, order.ID)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM reserve_then_live_tasks`); got != 1 {
		t.Fatalf("task rows after replay = %d, want 1", got)
	}

	// Callback failure: the task insert succeeded inside Then before the error;
	// the order, hold ledger row, balance and the task insert must all roll back.
	const keyFail = "pg-reserve-then-fail"
	callbackErr := errors.New("injected callback failure")
	_, err = g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: keyFail, Microcredits: *big.NewInt(700),
		Then: func(tn tx.Tx) error {
			if _, err := tn.Exec(ctx, `INSERT INTO reserve_then_live_tasks (id, order_id) VALUES ($1, $2)`, "task-fail", "ord-fail"); err != nil {
				return err
			}
			return callbackErr
		},
	})
	if err == nil {
		t.Fatal("reserve succeeded although Then failed")
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM billing_orders WHERE idempotency_key = $1`, keyFail); got != 0 {
		t.Fatalf("billing_orders rows after callback failure = %d, want 0", got)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM reserve_then_live_tasks WHERE id = $1`, "task-fail"); got != 0 {
		t.Fatalf("task rows after callback failure = %d, want 0 (same-tx rollback)", got)
	}
	if got := pgAuditCount(t, g.db,
		`SELECT COUNT(*) FROM credit_ledger_entries WHERE user_id = $1 AND entry_type = 'order_reserve'`, g.user.UserID); got != 1 {
		t.Fatalf("order_reserve ledger rows after rollback = %d, want still the 1 committed row", got)
	}
	acct, err = g.graph.Billing.Account(ctx, g.user.UserID)
	if err != nil {
		t.Fatalf("account after rollback: %v", err)
	}
	if acct.AvailableMicrocredits.Int64() != 999_000 || acct.ReservedMicrocredits.Int64() != 1000 {
		t.Fatalf("account after rollback = available %s reserved %s, want unchanged 999000/1000",
			acct.AvailableMicrocredits.String(), acct.ReservedMicrocredits.String())
	}

	// The failed key is not poisoned: a retry without a callback can reserve it.
	if retry, err := g.graph.Billing.Reserve(ctx, billingapi.ReserveRequest{
		UserID: g.user.UserID, Capability: "text", IdempotencyKey: keyFail, Microcredits: *big.NewInt(700),
	}); err != nil || retry.Status != "reserved" {
		t.Fatalf("retry after rollback = (%+v, err=%v), want reserved", retry, err)
	}
	t.Logf("PG_LIVE_RESERVE_THEN_OK order=%s callback_fail_rolled_back=true replay_skips_callback=true", order.ID)
}
