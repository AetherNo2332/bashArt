package store

// Real-SQLite proof of the audit coverage for the administrator-gated billing
// order writes added for AUDIT-1: admin reserve, running, usage settle,
// restore, refund and uncertain. The billing store opens the transaction and
// hands it to the audit sink's AppendTx; the recorder below writes a real
// admin_audit_events row through that same handle, so the trigger tests prove a
// real database rollback rather than a fake error. The real billing Module runs
// over the real migrated store; the remaining ports are the in-memory
// contracttest doubles that these order writes never exercise.
//
// The success tests also pin the negative side of every hook: a refused write,
// an idempotent replay or a same-state no-op must never leave a ghost audit
// row, and a replay must not run the ReserveRequest.Then callback either.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/refund"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

const (
	adminReserveAction     = "billing.admin_reserve"
	adminRunningAction     = "billing.admin_running"
	adminUsageSettleAction = "billing.admin_usage_settle"
	adminRestoreAction     = "billing.admin_restore"
	adminRefundAction      = "billing.admin_refund"
	adminUncertainAction   = "billing.admin_uncertain"

	adminAuditFailureTrigger = `CREATE TRIGGER audit_fail BEFORE INSERT ON admin_audit_events
		BEGIN SELECT RAISE(ABORT, 'audit-fail'); END`
)

// adminAuditFixture is one migrated SQLite file with the real billing Module
// wired over it and a recorder that writes real audit rows inside the caller's
// transaction.
type adminAuditFixture struct {
	s      *S
	db     *sql.DB
	module *billing.Module
	audit  *billingAuditRecorder
}

func newAdminAuditFixture(t *testing.T, grant int64) *adminAuditFixture {
	t.Helper()
	s, db := seedAtomicGrantAt(t, "user-1", grant, time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC))
	audit := &billingAuditRecorder{}
	return &adminAuditFixture{s: s, db: db, module: newBillingOverSQL(t, s, audit), audit: audit}
}

// installAuditFailure makes every INSERT into the audit table abort. The
// rollback tests call it only after the fixtures they need are committed.
func installAuditFailure(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), adminAuditFailureTrigger); err != nil {
		t.Fatalf("create audit failure trigger: %v", err)
	}
}

func dropAuditFailure(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `DROP TRIGGER audit_fail`); err != nil {
		t.Fatalf("drop audit failure trigger: %v", err)
	}
}

// onlyAuditEntry returns the single recorder entry a successful admin write
// must leave behind.
func onlyAuditEntry(t *testing.T, audit *billingAuditRecorder) auditmodel.Entry {
	t.Helper()
	entries := audit.Entries()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d (%+v), want exactly 1", len(entries), entries)
	}
	return entries[0]
}

// requireAdminOrderAudit pins the shared identity of one administrator order
// audit row: action, live actor, target and correlation ids.
func requireAdminOrderAudit(t *testing.T, entry auditmodel.Entry, action, actor, orderID string) {
	t.Helper()
	if entry.Action != action || entry.ActorUserID != actor || entry.TargetType != "billing_order" || entry.TargetID != orderID {
		t.Fatalf("audit identity = action %q actor %q target %q/%q; want %q %q billing_order/%q",
			entry.Action, entry.ActorUserID, entry.TargetType, entry.TargetID, action, actor, orderID)
	}
	if entry.RequestID == "" || entry.RequestID != entry.TraceID {
		t.Fatalf("audit correlation ids = %q/%q, want one non-empty equal pair", entry.RequestID, entry.TraceID)
	}
	if got := entry.Metadata["order_id"]; got != orderID {
		t.Fatalf("audit metadata order_id = %q, want the target order %q", got, orderID)
	}
}

// requireAuditRows pins the number of committed audit rows in the real table.
func requireAuditRows(t *testing.T, s *S, want int) {
	t.Helper()
	if got := countAuditRows(t, s); got != want {
		t.Fatalf("admin_audit_events rows = %d, want %d", got, want)
	}
}

// reserveOrder seeds one order through the trusted (non-audited) Reserve entry.
func reserveOrder(t *testing.T, module *billing.Module, key string, amount, outputTokenPrice int64) billingapi.Order {
	t.Helper()
	order, err := module.Reserve(context.Background(), billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: key,
		Microcredits: bigOf(amount), OutputTokenPriceMicrocredits: bigOf(outputTokenPrice),
	})
	if err != nil {
		t.Fatalf("seed reserve %q: %v", key, err)
	}
	return order
}

// TestAdminReserve_WritesAuditInSameTx: an administrator reserve mints the
// order id before the write, so the audit target names the stored order; the
// audit row carries the actor, amount, billing mode and correlation ids. A
// replay, a blank actor and refused requests write no audit row.
func TestAdminReserve_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)

	order, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-reserve",
		Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("admin reserve: %v", err)
	}
	if order.ID == "" || order.Status != "reserved" || order.ReservedMicrocredits.Int64() != 400 {
		t.Fatalf("order after admin reserve = %+v, want a reserved order holding 400", order)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminReserveAction, "admin-1", order.ID)
	if got, want := entry.Summary, fmt.Sprintf("admin reserve order %s for user user-1 amount=400", order.ID); got != want {
		t.Fatalf("audit summary = %q, want %q", got, want)
	}
	if entry.Reason != "" {
		t.Fatalf("audit reason = %q, want empty for a reserve", entry.Reason)
	}
	if entry.Metadata["amount_microcredits"] != "400" || entry.Metadata["user_id"] != "user-1" ||
		entry.Metadata["billing_mode"] != "token" || entry.Metadata["capability"] != "text" || len(entry.Metadata) != 5 {
		t.Fatalf("audit metadata = %v", entry.Metadata)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM billing_orders WHERE id = ? AND user_id = ?`, order.ID, "user-1"); got != 1 {
		t.Fatalf("orders storing the audit target id = %d, want 1", got)
	}
	if got := countRows(t, f.db,
		`SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_reserve' AND actor_user_id = ?`,
		order.ID, "admin-1"); got != 1 {
		t.Fatalf("admin reserve hold rows attributed to the actor = %d, want 1", got)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 600 || reserved != 400 {
		t.Fatalf("account after admin reserve = %d/%d, want 600/400", available, reserved)
	}
	requireAuditRows(t, f.s, 1)

	// A replay of the same (user, idempotency key) returns the stored order and
	// writes nothing: no second hold and no second audit row, even under a new
	// actor and amount.
	replay, err := f.module.AdminReserve(ctx, "admin-2", billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-reserve",
		Microcredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("replay admin reserve: %v", err)
	}
	if replay.ID != order.ID || replay.ReservedMicrocredits.Int64() != 400 {
		t.Fatalf("replay order = %+v, want the stored %q holding 400", replay, order.ID)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after replay = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)

	// A blank actor, an insufficient balance and a blank idempotency key write
	// nothing at all: no order, no hold and no ghost audit row.
	if _, err := f.module.AdminReserve(ctx, "   ", billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-reserve-no-actor",
		Microcredits: bigOf(100), OutputTokenPriceMicrocredits: bigOf(1),
	}); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin reserve with a blank actor: err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-reserve-insufficient",
		Microcredits: bigOf(5000), OutputTokenPriceMicrocredits: bigOf(1),
	}); !errors.Is(err, billingapi.ErrInsufficientCredits) {
		t.Fatalf("admin reserve above the balance: err = %v, want ErrInsufficientCredits", err)
	}
	if _, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "",
		Microcredits: bigOf(100), OutputTokenPriceMicrocredits: bigOf(1),
	}); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin reserve with a blank idempotency key: err = %v, want ErrInvalidRequest", err)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM billing_orders`); got != 1 {
		t.Fatalf("orders after refused admin reserves = %d, want 1", got)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after refused admin reserves = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 600 || reserved != 400 {
		t.Fatalf("account after refused admin reserves = %d/%d, want 600/400", available, reserved)
	}
}

// TestAdminReserve_AuditFailureRollsBack uses a real SQLite trigger on the
// audit table: the order row, its order_reserve hold and the balance movement
// must all disappear with the failed audit append, and the same idempotency key
// must reserve cleanly once the audit store recovers.
func TestAdminReserve_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	installAuditFailure(t, f.db)

	_, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-reserve-rollback",
		Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("admin reserve with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM billing_orders`); got != 0 {
		t.Fatalf("billing_orders rows after rollback = %d, want 0", got)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 0 {
		t.Fatalf("order_reserve rows after rollback = %d, want 0", got)
	}
	if got := countLedgerRows(t, f.s); got != 1 {
		t.Fatalf("ledger rows after rollback = %d, want 1 (the seed grant only)", got)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 1000 || reserved != 0 {
		t.Fatalf("account after rollback = %d/%d, want 1000/0", available, reserved)
	}
	if got := len(f.audit.Entries()); got != 0 {
		t.Fatalf("audit recorder entries after rollback = %d, want 0", got)
	}
	requireAuditRows(t, f.s, 0)

	dropAuditFailure(t, f.db)
	order, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-reserve-rollback",
		Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("admin reserve after the trigger dropped: %v", err)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminReserveAction, "admin-1", order.ID)
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 600 || reserved != 400 {
		t.Fatalf("account after retry = %d/%d, want 600/400", available, reserved)
	}
	requireAuditRows(t, f.s, 1)
}

// TestAdminReserve_ComposesS2ThenWithAudit pins the composition of the
// ReserveRequest.Then seam with the administrator audit hook: the caller's
// callback runs first inside the reserve transaction, the audit append follows,
// either failure rolls back the order, hold and the callback's own write, and a
// replay runs neither callback.
func TestAdminReserve_ComposesS2ThenWithAudit(t *testing.T) {
	ctx := context.Background()

	t.Run("caller callback runs before the audit append in one transaction", func(t *testing.T) {
		f := newAdminAuditFixture(t, 1000)
		mustExecSQL(t, f.db, reserveThenTaskTable)
		var (
			callerCalls           int
			callerOrderID         string
			auditRowsSeenByCaller int64
		)
		then := func(txn tx.Tx) error {
			callerCalls++
			if txn == nil {
				return errors.New("reserve callback: nil transaction")
			}
			orderID, err := orderIDOn(ctx, txn, "user-1", "admin-then")
			if err != nil {
				return fmt.Errorf("caller read order: %w", err)
			}
			callerOrderID = orderID
			auditRowsSeenByCaller, err = scalarIntOn(ctx, txn, `SELECT COUNT(*) FROM admin_audit_events`)
			if err != nil {
				return fmt.Errorf("caller read audit rows: %w", err)
			}
			if _, err := txn.Exec(ctx,
				`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
				"admin-task-1", "user-1", orderID); err != nil {
				return fmt.Errorf("caller insert task: %w", err)
			}
			return nil
		}
		order, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
			UserID: "user-1", Capability: "text", IdempotencyKey: "admin-then",
			Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
			Then: then,
		})
		if err != nil {
			t.Fatalf("admin reserve with caller callback: %v", err)
		}
		if callerCalls != 1 {
			t.Fatalf("caller callback calls = %d, want 1", callerCalls)
		}
		if callerOrderID != order.ID {
			t.Fatalf("order visible inside the caller callback = %q, want %q", callerOrderID, order.ID)
		}
		if auditRowsSeenByCaller != 0 {
			t.Fatalf("audit rows visible inside the caller callback = %d, want 0: the caller callback must run before the audit append", auditRowsSeenByCaller)
		}
		entry := onlyAuditEntry(t, f.audit)
		requireAdminOrderAudit(t, entry, adminReserveAction, "admin-1", order.ID)
		if entry.TargetID != callerOrderID {
			t.Fatalf("audit target = %q, want the order id the caller saw %q", entry.TargetID, callerOrderID)
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM reserve_then_fake_tasks WHERE order_id = ? AND user_id = ?`, order.ID, "user-1"); got != 1 {
			t.Fatalf("caller task rows after commit = %d, want 1", got)
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_reserve'`, order.ID); got != 1 {
			t.Fatalf("order_reserve rows after commit = %d, want 1", got)
		}
		if available, reserved := atomicAccount(t, f.s, "user-1"); available != 600 || reserved != 400 {
			t.Fatalf("account after commit = %d/%d, want 600/400", available, reserved)
		}
		requireAuditRows(t, f.s, 1)
	})

	t.Run("caller callback failure rolls back the order and writes no audit", func(t *testing.T) {
		f := newAdminAuditFixture(t, 1000)
		mustExecSQL(t, f.db, reserveThenTaskTable)
		injected := errors.New("injected S2 task persistence failure")
		var (
			calls         int
			callerOrderID string
		)
		then := func(txn tx.Tx) error {
			calls++
			orderID, err := orderIDOn(ctx, txn, "user-1", "admin-then-fail")
			if err != nil {
				return fmt.Errorf("caller read order: %w", err)
			}
			callerOrderID = orderID
			if _, err := txn.Exec(ctx,
				`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
				"admin-task-fail", "user-1", orderID); err != nil {
				return fmt.Errorf("caller insert task: %w", err)
			}
			return injected
		}
		_, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
			UserID: "user-1", Capability: "text", IdempotencyKey: "admin-then-fail",
			Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
			Then: then,
		})
		if !errors.Is(err, billingapi.ErrStoreUnavailable) {
			t.Fatalf("admin reserve with a failing caller callback: err = %v, want ErrStoreUnavailable", err)
		}
		if calls != 1 {
			t.Fatalf("caller callback calls = %d, want 1", calls)
		}
		if callerOrderID == "" {
			t.Fatal("caller callback never saw the draft order before failing")
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM billing_orders`); got != 0 {
			t.Fatalf("billing_orders rows after rollback = %d, want 0", got)
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 0 {
			t.Fatalf("order_reserve rows after rollback = %d, want 0", got)
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM reserve_then_fake_tasks`); got != 0 {
			t.Fatalf("caller task rows after rollback = %d, want 0", got)
		}
		if got := len(f.audit.Entries()); got != 0 {
			t.Fatalf("audit entries after caller failure = %d, want 0", got)
		}
		requireAuditRows(t, f.s, 0)
		if available, reserved := atomicAccount(t, f.s, "user-1"); available != 1000 || reserved != 0 {
			t.Fatalf("account after rollback = %d/%d, want 1000/0", available, reserved)
		}
	})

	t.Run("audit failure rolls back the caller callback write", func(t *testing.T) {
		f := newAdminAuditFixture(t, 1000)
		mustExecSQL(t, f.db, reserveThenTaskTable)
		installAuditFailure(t, f.db)
		var (
			callerCalls   int
			callerOrderID string
		)
		then := func(txn tx.Tx) error {
			callerCalls++
			orderID, err := orderIDOn(ctx, txn, "user-1", "admin-then-audit-fail")
			if err != nil {
				return fmt.Errorf("caller read order: %w", err)
			}
			callerOrderID = orderID
			if _, err := txn.Exec(ctx,
				`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
				"admin-task-audit-fail", "user-1", orderID); err != nil {
				return fmt.Errorf("caller insert task: %w", err)
			}
			return nil
		}
		_, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
			UserID: "user-1", Capability: "text", IdempotencyKey: "admin-then-audit-fail",
			Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
			Then: then,
		})
		if !errors.Is(err, billingapi.ErrStoreUnavailable) {
			t.Fatalf("admin reserve with failing audit: err = %v, want ErrStoreUnavailable", err)
		}
		if callerCalls != 1 || callerOrderID == "" {
			t.Fatalf("caller callback calls/order = %d/%q, want it to have run once against the draft order", callerCalls, callerOrderID)
		}
		// The caller's task write must be gone together with the order and hold.
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM reserve_then_fake_tasks`); got != 0 {
			t.Fatalf("caller task rows after audit failure = %d, want 0", got)
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM billing_orders`); got != 0 {
			t.Fatalf("billing_orders rows after audit failure = %d, want 0", got)
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 0 {
			t.Fatalf("order_reserve rows after audit failure = %d, want 0", got)
		}
		if got := len(f.audit.Entries()); got != 0 {
			t.Fatalf("audit recorder entries after rollback = %d, want 0", got)
		}
		requireAuditRows(t, f.s, 0)
		if available, reserved := atomicAccount(t, f.s, "user-1"); available != 1000 || reserved != 0 {
			t.Fatalf("account after audit failure = %d/%d, want 1000/0", available, reserved)
		}
	})

	t.Run("replay skips the caller callback and the audit append", func(t *testing.T) {
		f := newAdminAuditFixture(t, 1000)
		mustExecSQL(t, f.db, reserveThenTaskTable)
		firstCalls := 0
		firstThen := func(txn tx.Tx) error {
			firstCalls++
			orderID, err := orderIDOn(ctx, txn, "user-1", "admin-then-replay")
			if err != nil {
				return fmt.Errorf("caller read order: %w", err)
			}
			if _, err := txn.Exec(ctx,
				`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
				"admin-task-replay", "user-1", orderID); err != nil {
				return fmt.Errorf("caller insert task: %w", err)
			}
			return nil
		}
		first, err := f.module.AdminReserve(ctx, "admin-1", billingapi.ReserveRequest{
			UserID: "user-1", Capability: "text", IdempotencyKey: "admin-then-replay",
			Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
			Then: firstThen,
		})
		if err != nil {
			t.Fatalf("first admin reserve: %v", err)
		}
		if firstCalls != 1 {
			t.Fatalf("first reserve caller callback calls = %d, want 1", firstCalls)
		}
		if got := len(f.audit.Entries()); got != 1 {
			t.Fatalf("audit entries after first reserve = %d, want 1", got)
		}

		replayCalls := 0
		replayThen := func(tx.Tx) error {
			replayCalls++
			return errors.New("replay must not run the caller callback")
		}
		second, err := f.module.AdminReserve(ctx, "admin-2", billingapi.ReserveRequest{
			UserID: "user-1", Capability: "text", IdempotencyKey: "admin-then-replay",
			Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
			Then: replayThen,
		})
		if err != nil {
			t.Fatalf("replay admin reserve: %v", err)
		}
		if replayCalls != 0 {
			t.Fatalf("replay caller callback calls = %d, want 0", replayCalls)
		}
		if second.ID != first.ID || second.ReservedMicrocredits.Int64() != 400 {
			t.Fatalf("replay order = %+v, want the stored %q holding 400", second, first.ID)
		}
		if got := len(f.audit.Entries()); got != 1 {
			t.Fatalf("audit entries after replay = %d, want 1", got)
		}
		requireAuditRows(t, f.s, 1)
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM billing_orders`); got != 1 {
			t.Fatalf("billing_orders rows after replay = %d, want 1", got)
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 1 {
			t.Fatalf("order_reserve rows after replay = %d, want 1", got)
		}
		if got := countRows(t, f.db, `SELECT COUNT(*) FROM reserve_then_fake_tasks`); got != 1 {
			t.Fatalf("caller task rows after replay = %d, want 1", got)
		}
		if available, reserved := atomicAccount(t, f.s, "user-1"); available != 600 || reserved != 400 {
			t.Fatalf("account after replay = %d/%d, want 600/400", available, reserved)
		}
	})
}

// TestAdminMarkRunning_WritesAuditInSameTx: the guarded status update and the
// billing.admin_running append commit together. A same-state replay, a blank
// actor, an unknown order and an illegal transition write no audit row.
func TestAdminMarkRunning_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order := reserveOrder(t, f.module, "admin-running", 400, 0)
	if entries := f.audit.Entries(); len(entries) != 0 {
		t.Fatalf("trusted Reserve wrote audit entries: %+v", entries)
	}

	running, err := f.module.AdminMarkRunning(ctx, "admin-1", order.ID, "provider-req-1")
	if err != nil {
		t.Fatalf("admin mark running: %v", err)
	}
	if running.Status != "running" || running.ProviderReqID != "provider-req-1" || running.StartedAt.IsZero() {
		t.Fatalf("order after admin running = %+v, want running with the provider request id", running)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminRunningAction, "admin-1", order.ID)
	if got, want := entry.Summary, fmt.Sprintf("admin mark order %s running provider_req_id=provider-req-1", order.ID); got != want {
		t.Fatalf("audit summary = %q, want %q", got, want)
	}
	if entry.Reason != "" {
		t.Fatalf("audit reason = %q, want empty", entry.Reason)
	}
	if entry.Metadata["provider_req_id"] != "provider-req-1" || len(entry.Metadata) != 2 {
		t.Fatalf("audit metadata = %v", entry.Metadata)
	}
	// Running is status-only: the reserve hold is still the only order ledger row.
	if got := countLedgerRows(t, f.s); got != 2 {
		t.Fatalf("ledger rows after admin running = %d, want 2 (seed grant + reserve hold)", got)
	}
	requireAuditRows(t, f.s, 1)

	// Same-state replay with the same provider request is a no-op: no second
	// audit row may appear.
	noop, err := f.module.AdminMarkRunning(ctx, "admin-1", order.ID, "provider-req-1")
	if err != nil || noop.Status != "running" {
		t.Fatalf("mark running no-op = %+v err=%v, want the stored running order", noop, err)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after running no-op = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)

	// Blank actor, unknown order and an illegal transition write no audit row.
	if _, err := f.module.AdminMarkRunning(ctx, " ", order.ID, "provider-req-2"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin running with a blank actor: err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.module.AdminMarkRunning(ctx, "admin-1", "missing-order", "provider-req-2"); !errors.Is(err, billingapi.ErrNotFound) {
		t.Fatalf("admin running on an unknown order: err = %v, want ErrNotFound", err)
	}
	// Park the order as uncertain through the trusted entry so running is no
	// longer a legal transition.
	if _, err := f.module.MarkUncertain(ctx, order.ID, "parked"); err != nil {
		t.Fatalf("park order uncertain: %v", err)
	}
	if _, err := f.module.AdminMarkRunning(ctx, "admin-1", order.ID, "provider-req-3"); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("admin running on an uncertain order: err = %v, want ErrIllegalTransition", err)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after refused admin running writes = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)
}

// TestAdminMarkRunning_AuditFailureRollsBack: with the audit trigger installed
// the guarded status update is rolled back: the order is still reserved with no
// provider request id; dropping the trigger lets the same write succeed.
func TestAdminMarkRunning_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order := reserveOrder(t, f.module, "admin-running-rollback", 400, 0)
	installAuditFailure(t, f.db)
	beforeLedger := countLedgerRows(t, f.s)

	if _, err := f.module.AdminMarkRunning(ctx, "admin-1", order.ID, "provider-req-fail"); !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("admin running with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	after, err := f.module.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order after rollback: %v", err)
	}
	if after.Status != "reserved" || after.ProviderReqID != "" || !after.StartedAt.IsZero() {
		t.Fatalf("order after failed audit = %+v, want still reserved without provider acceptance", after)
	}
	if got := countLedgerRows(t, f.s); got != beforeLedger {
		t.Fatalf("ledger rows after rollback = %d, want unchanged %d", got, beforeLedger)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 600 || reserved != 400 {
		t.Fatalf("account after rollback = %d/%d, want 600/400", available, reserved)
	}
	if got := len(f.audit.Entries()); got != 0 {
		t.Fatalf("audit entries after rollback = %d, want 0", got)
	}
	requireAuditRows(t, f.s, 0)

	dropAuditFailure(t, f.db)
	running, err := f.module.AdminMarkRunning(ctx, "admin-1", order.ID, "provider-req-fail")
	if err != nil {
		t.Fatalf("admin running after the trigger dropped: %v", err)
	}
	if running.Status != "running" || running.ProviderReqID != "provider-req-fail" {
		t.Fatalf("order after retry = %+v, want running", running)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminRunningAction, "admin-1", order.ID)
	requireAuditRows(t, f.s, 1)
}

// TestAdminSettle_WritesAuditInSameTx: the usage settlement writes the order
// update, its order_settle row, the settle-difference refund row and the
// billing.admin_usage_settle audit row in one transaction. A same-actual
// replay, a different actual and a blank actor write no audit row.
func TestAdminSettle_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	// Every token tier the usage consumes must carry a frozen price: zero is a
	// missing price, not a free tier.
	order, err := f.module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-usage-settle",
		Microcredits: bigOf(500), InputTokenPriceMicrocredits: bigOf(1),
		OutputTokenPriceMicrocredits: bigOf(1), CachedTokenPriceMicrocredits: bigOf(1),
		CacheWriteTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("seed reserve: %v", err)
	}
	if _, err := f.module.MarkRunning(ctx, order.ID, "provider-req-1"); err != nil {
		t.Fatalf("seed mark running: %v", err)
	}
	if entries := f.audit.Entries(); len(entries) != 0 {
		t.Fatalf("trusted reserve/running wrote audit entries: %+v", entries)
	}

	usage := billingapi.SettleRequest{
		OrderID: order.ID, InputTokens: 10, OutputTokens: 200,
		CachedTokens: 2, CacheWriteTokens: 3, ActualDurationMillis: 1500,
	}
	settled, err := f.module.AdminSettle(ctx, "admin-1", usage)
	if err != nil {
		t.Fatalf("admin usage settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 210 ||
		settled.RefundedMicrocredits.Int64() != 290 || !settled.UsageAvailable {
		t.Fatalf("order after admin usage settle = %+v, want settled at 210 with 290 refunded", settled)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminUsageSettleAction, "admin-1", order.ID)
	wantSummary := fmt.Sprintf("admin usage settle order %s input_tokens=10 output_tokens=200 cached_tokens=2 cache_write_tokens=3 actual_duration_ms=1500", order.ID)
	if entry.Summary != wantSummary {
		t.Fatalf("audit summary = %q, want %q", entry.Summary, wantSummary)
	}
	if entry.Reason != "" {
		t.Fatalf("audit reason = %q, want empty", entry.Reason)
	}
	if entry.Metadata["usage_input"] != "10" || entry.Metadata["usage_output"] != "200" ||
		entry.Metadata["usage_cached"] != "2" || entry.Metadata["usage_cache_write"] != "3" ||
		entry.Metadata["actual_duration_ms"] != "1500" || len(entry.Metadata) != 6 {
		t.Fatalf("audit metadata = %v", entry.Metadata)
	}
	// The order_settle row and its settle-difference refund row commit with the audit row.
	if got := countRows(t, f.db,
		`SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type IN ('order_settle', 'order_refund')`,
		order.ID); got != 2 {
		t.Fatalf("settle and settle-refund ledger rows = %d, want 2", got)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 790 || reserved != 0 {
		t.Fatalf("account after admin usage settle = %d/%d, want 790/0", available, reserved)
	}
	requireAuditRows(t, f.s, 1)

	// Same-actual replay of a settled order is a no-op: no second audit row.
	replay, err := f.module.AdminSettle(ctx, "admin-1", usage)
	if err != nil || replay.Status != "settled" || replay.ActualMicrocredits.Int64() != 210 {
		t.Fatalf("admin usage settle replay = %+v err=%v, want the stored settled order", replay, err)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after usage-settle replay = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)

	// A different actual, a blank actor and an unknown order write no audit row.
	if _, err := f.module.AdminSettle(ctx, "admin-1", billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 201}); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("admin usage settle with a different actual: err = %v, want ErrIllegalTransition", err)
	}
	if _, err := f.module.AdminSettle(ctx, "   ", usage); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin usage settle with a blank actor: err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.module.AdminSettle(ctx, "admin-1", billingapi.SettleRequest{OrderID: "missing-order", OutputTokens: 200}); !errors.Is(err, billingapi.ErrNotFound) {
		t.Fatalf("admin usage settle on an unknown order: err = %v, want ErrNotFound", err)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after refused admin usage settles = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)
}

// TestAdminSettle_AuditFailureRollsBack: a failing audit INSERT leaves the
// order running with no settlement and no settle-difference refund, no new
// ledger row and the balance unchanged; dropping the trigger lets it settle.
func TestAdminSettle_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order := reserveOrder(t, f.module, "admin-usage-rollback", 500, 1)
	if _, err := f.module.MarkRunning(ctx, order.ID, "provider-req-1"); err != nil {
		t.Fatalf("seed mark running: %v", err)
	}
	beforeLedger := countLedgerRows(t, f.s)
	installAuditFailure(t, f.db)

	if _, err := f.module.AdminSettle(ctx, "admin-1", billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 200}); !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("admin usage settle with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	after, err := f.module.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order after rollback: %v", err)
	}
	if after.Status != "running" || after.ActualMicrocredits.Sign() != 0 || after.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("order after failed audit = %+v, want still running with no settled/refunded amount", after)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type IN ('order_settle', 'order_refund')`, order.ID); got != 0 {
		t.Fatalf("settle/refund ledger rows after rollback = %d, want 0", got)
	}
	if got := countLedgerRows(t, f.s); got != beforeLedger {
		t.Fatalf("ledger rows after rollback = %d, want unchanged %d", got, beforeLedger)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 500 || reserved != 500 {
		t.Fatalf("account after rollback = %d/%d, want 500/500", available, reserved)
	}
	if got := len(f.audit.Entries()); got != 0 {
		t.Fatalf("audit entries after rollback = %d, want 0", got)
	}
	requireAuditRows(t, f.s, 0)

	dropAuditFailure(t, f.db)
	settled, err := f.module.AdminSettle(ctx, "admin-1", billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("admin usage settle after the trigger dropped: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 || settled.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("order after retry = %+v, want settled at 200 with 300 refunded", settled)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminUsageSettleAction, "admin-1", order.ID)
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 800 || reserved != 0 {
		t.Fatalf("account after retry = %d/%d, want 800/0", available, reserved)
	}
	requireAuditRows(t, f.s, 1)
}

// TestAdminMarkUncertain_WritesAuditInSameTx: the guarded status update and
// the billing.admin_uncertain append commit together, with the operator reason
// on the audit entry. A same-state no-op, a blank actor, an unknown order and
// an illegal transition write no audit row.
func TestAdminMarkUncertain_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order := reserveOrder(t, f.module, "admin-uncertain", 400, 0)

	uncertain, err := f.module.AdminMarkUncertain(ctx, "admin-1", order.ID, "provider timeout")
	if err != nil {
		t.Fatalf("admin mark uncertain: %v", err)
	}
	if uncertain.Status != "uncertain" || uncertain.UncertainReason != "provider timeout" {
		t.Fatalf("order after admin uncertain = %+v, want uncertain with the operator reason", uncertain)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminUncertainAction, "admin-1", order.ID)
	if got, want := entry.Summary, fmt.Sprintf("admin mark order %s uncertain", order.ID); got != want {
		t.Fatalf("audit summary = %q, want %q", got, want)
	}
	if entry.Reason != "provider timeout" {
		t.Fatalf("audit reason = %q, want the operator reason", entry.Reason)
	}
	if len(entry.Metadata) != 1 || entry.Metadata["order_id"] != order.ID {
		t.Fatalf("audit metadata = %v, want only the order id", entry.Metadata)
	}
	if got := countLedgerRows(t, f.s); got != 2 {
		t.Fatalf("ledger rows after admin uncertain = %d, want 2 (seed grant + reserve hold)", got)
	}
	requireAuditRows(t, f.s, 1)

	// The order is already uncertain: another call is a no-op and writes no
	// audit row, even with a different reason and actor.
	noop, err := f.module.AdminMarkUncertain(ctx, "admin-2", order.ID, "second reason")
	if err != nil || noop.Status != "uncertain" || noop.UncertainReason != "provider timeout" {
		t.Fatalf("admin uncertain no-op = %+v err=%v, want the stored uncertain order", noop, err)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after uncertain no-op = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)

	// Blank actor, unknown order and an illegal transition write no audit row.
	if _, err := f.module.AdminMarkUncertain(ctx, "  ", order.ID, "no actor"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin uncertain with a blank actor: err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.module.AdminMarkUncertain(ctx, "admin-1", "missing-order", "x"); !errors.Is(err, billingapi.ErrNotFound) {
		t.Fatalf("admin uncertain on an unknown order: err = %v, want ErrNotFound", err)
	}
	settledOrder := reserveOrder(t, f.module, "admin-uncertain-from-settled", 300, 0)
	if _, err := f.module.Settle(ctx, billingapi.SettleRequest{OrderID: settledOrder.ID}); err != nil {
		t.Fatalf("seed settled order: %v", err)
	}
	if _, err := f.module.AdminMarkUncertain(ctx, "admin-1", settledOrder.ID, "late"); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("admin uncertain on a settled order: err = %v, want ErrIllegalTransition", err)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after refused admin uncertain writes = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)
}

// TestAdminMarkUncertain_AuditFailureRollsBack: with the audit trigger
// installed the guarded status update is rolled back: the order is still
// reserved with no reason; dropping the trigger lets the same write succeed.
func TestAdminMarkUncertain_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order := reserveOrder(t, f.module, "admin-uncertain-rollback", 400, 0)
	installAuditFailure(t, f.db)
	beforeLedger := countLedgerRows(t, f.s)

	if _, err := f.module.AdminMarkUncertain(ctx, "admin-1", order.ID, "provider timeout"); !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("admin uncertain with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	after, err := f.module.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order after rollback: %v", err)
	}
	if after.Status != "reserved" || after.UncertainReason != "" {
		t.Fatalf("order after failed audit = %+v, want still reserved without an uncertain reason", after)
	}
	if got := countLedgerRows(t, f.s); got != beforeLedger {
		t.Fatalf("ledger rows after rollback = %d, want unchanged %d", got, beforeLedger)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 600 || reserved != 400 {
		t.Fatalf("account after rollback = %d/%d, want 600/400", available, reserved)
	}
	if got := len(f.audit.Entries()); got != 0 {
		t.Fatalf("audit entries after rollback = %d, want 0", got)
	}
	requireAuditRows(t, f.s, 0)

	dropAuditFailure(t, f.db)
	uncertain, err := f.module.AdminMarkUncertain(ctx, "admin-1", order.ID, "provider timeout")
	if err != nil {
		t.Fatalf("admin uncertain after the trigger dropped: %v", err)
	}
	if uncertain.Status != "uncertain" || uncertain.UncertainReason != "provider timeout" {
		t.Fatalf("order after retry = %+v, want uncertain with the operator reason", uncertain)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminUncertainAction, "admin-1", order.ID)
	if entry.Reason != "provider timeout" {
		t.Fatalf("audit reason after retry = %q, want the operator reason", entry.Reason)
	}
	requireAuditRows(t, f.s, 1)
}

// TestAdminRefund_WritesAuditInSameTx: the whole-order refund writes the
// refunded order row, its order_refund ledger row and the billing.admin_refund
// audit row (with the operator reason) in one transaction. A replay of the same
// key and amount, a different key, a different amount, a blank actor and a
// partial amount write no audit row.
func TestAdminRefund_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order := reserveOrder(t, f.module, "admin-refund", 500, 0)
	if entries := f.audit.Entries(); len(entries) != 0 {
		t.Fatalf("trusted Reserve wrote audit entries: %+v", entries)
	}

	refunded, err := f.module.Refund(ctx, order.ID, bigOf(500), "admin-1", "manual refund", "refund-key-1")
	if err != nil {
		t.Fatalf("admin refund: %v", err)
	}
	if refunded.Status != "refunded" || refunded.RefundedMicrocredits.Int64() != 500 || refunded.RefundIdempotencyKey != "refund-key-1" {
		t.Fatalf("order after admin refund = %+v, want refunded 500 under refund-key-1", refunded)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminRefundAction, "admin-1", order.ID)
	if got, want := entry.Summary, fmt.Sprintf("admin refund order %s amount=500", order.ID); got != want {
		t.Fatalf("audit summary = %q, want %q", got, want)
	}
	if entry.Reason != "manual refund" {
		t.Fatalf("audit reason = %q, want the operator reason", entry.Reason)
	}
	if entry.Metadata["amount_microcredits"] != "500" || len(entry.Metadata) != 2 {
		t.Fatalf("audit metadata = %v, want the order id and the refunded amount", entry.Metadata)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_refund'`, order.ID); got != 1 {
		t.Fatalf("order_refund ledger rows = %d, want 1", got)
	}
	if got := countLedgerRows(t, f.s); got != 3 {
		t.Fatalf("ledger rows after admin refund = %d, want 3 (seed grant + hold + refund)", got)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 1000 || reserved != 0 {
		t.Fatalf("account after admin refund = %d/%d, want 1000/0", available, reserved)
	}
	requireAuditRows(t, f.s, 1)

	// Replaying the same key and amount is a no-op: no second ledger movement
	// and no second audit row, even under a new actor and reason.
	replay, err := f.module.Refund(ctx, order.ID, bigOf(500), "admin-2", "retry", "refund-key-1")
	if err != nil || replay.Status != "refunded" || replay.RefundedMicrocredits.Int64() != 500 {
		t.Fatalf("admin refund replay = %+v err=%v, want the stored refunded order", replay, err)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after refund replay = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)

	// A different key and a same-key different amount are refused with no audit.
	if _, err := f.module.Refund(ctx, order.ID, bigOf(500), "admin-1", "other key", "refund-key-2"); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("admin refund with a different key: err = %v, want ErrIllegalTransition", err)
	}
	if _, err := f.module.Refund(ctx, order.ID, bigOf(400), "admin-1", "same key", "refund-key-1"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin refund with a same key and different amount: err = %v, want ErrInvalidRequest", err)
	}

	// A blank actor and a partial amount on a fresh order write nothing.
	second := reserveOrder(t, f.module, "admin-refund-refusals", 400, 0)
	if _, err := f.module.Refund(ctx, second.ID, bigOf(400), "   ", "no actor", "refund-no-actor"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin refund with a blank actor: err = %v, want ErrInvalidRequest", err)
	}
	if _, err := f.module.Refund(ctx, second.ID, bigOf(300), "admin-1", "partial", "refund-partial"); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin refund of a partial amount: err = %v, want ErrInvalidRequest", err)
	}
	if still, err := f.module.Order(ctx, second.ID); err != nil || still.Status != "reserved" || still.RefundedMicrocredits.Sign() != 0 {
		t.Fatalf("second order after refused refunds = %+v err=%v, want still reserved", still, err)
	}
	if got := len(f.audit.Entries()); got != 1 {
		t.Fatalf("audit entries after refused admin refunds = %d, want 1", got)
	}
	requireAuditRows(t, f.s, 1)
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 600 || reserved != 400 {
		t.Fatalf("account after refused admin refunds = %d/%d, want 600/400", available, reserved)
	}
}

// TestAdminRefund_AuditFailureRollsBack: a failing audit INSERT rolls the
// refund back: the order is still reserved, no order_refund row exists and the
// hold is intact; dropping the trigger lets the same refund succeed.
func TestAdminRefund_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order := reserveOrder(t, f.module, "admin-refund-rollback", 500, 0)
	beforeLedger := countLedgerRows(t, f.s)
	installAuditFailure(t, f.db)

	if _, err := f.module.Refund(ctx, order.ID, bigOf(500), "admin-1", "manual refund", "refund-fail-key"); !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("admin refund with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	after, err := f.module.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order after rollback: %v", err)
	}
	if after.Status != "reserved" || after.RefundedMicrocredits.Sign() != 0 || after.RefundIdempotencyKey != "" {
		t.Fatalf("order after failed audit = %+v, want still reserved with no refund fields", after)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_refund'`, order.ID); got != 0 {
		t.Fatalf("order_refund ledger rows after rollback = %d, want 0", got)
	}
	if got := countLedgerRows(t, f.s); got != beforeLedger {
		t.Fatalf("ledger rows after rollback = %d, want unchanged %d", got, beforeLedger)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 500 || reserved != 500 {
		t.Fatalf("account after rollback = %d/%d, want 500/500", available, reserved)
	}
	if got := len(f.audit.Entries()); got != 0 {
		t.Fatalf("audit entries after rollback = %d, want 0", got)
	}
	requireAuditRows(t, f.s, 0)

	dropAuditFailure(t, f.db)
	refunded, err := f.module.Refund(ctx, order.ID, bigOf(500), "admin-1", "manual refund", "refund-fail-key")
	if err != nil {
		t.Fatalf("admin refund after the trigger dropped: %v", err)
	}
	if refunded.Status != "refunded" || refunded.RefundedMicrocredits.Int64() != 500 {
		t.Fatalf("order after retry = %+v, want refunded 500", refunded)
	}
	entry := onlyAuditEntry(t, f.audit)
	requireAdminOrderAudit(t, entry, adminRefundAction, "admin-1", order.ID)
	if entry.Reason != "manual refund" {
		t.Fatalf("audit reason after retry = %q, want the operator reason", entry.Reason)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 1000 || reserved != 0 {
		t.Fatalf("account after retry = %d/%d, want 1000/0", available, reserved)
	}
	requireAuditRows(t, f.s, 1)
}

// TestAdminRestore_WritesAuditInSameTx: the administrator restore writes the
// settled order row, its restore ledger row and the billing.admin_restore audit
// row in one transaction. A settled-order replay, a blank actor and a
// non-refunded state write no audit row.
func TestAdminRestore_WritesAuditInSameTx(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order, err := f.module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-restore",
		Microcredits: bigOf(500), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200),
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("seed reserve: %v", err)
	}
	if _, err := f.module.Refund(ctx, order.ID, bigOf(500), "admin-1", "whole refund", "restore-setup-key"); err != nil {
		t.Fatalf("seed refund: %v", err)
	}
	if entries := f.audit.Entries(); len(entries) != 1 || entries[0].Action != adminRefundAction {
		t.Fatalf("audit entries after the seed refund = %+v, want one admin_refund", entries)
	}

	restored, err := f.module.Restore(ctx, "admin-1", billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 300})
	if err != nil {
		t.Fatalf("admin restore: %v", err)
	}
	// 300 output tokens at 1 = 300, truncated to the 200 charge limit; the
	// restored order records 300 refunded as max(R-A, 0).
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 ||
		restored.RefundedMicrocredits.Int64() != 300 || !restored.UsageAvailable ||
		restored.RefundIdempotencyKey != "" || !restored.RefundedAt.IsZero() {
		t.Fatalf("order after admin restore = %+v, want settled at 200 with 300 refunded and cleared refund fields", restored)
	}
	entries := f.audit.Entries()
	if len(entries) != 2 {
		t.Fatalf("audit entries after restore = %d, want 2 (refund + restore)", len(entries))
	}
	entry := entries[1]
	requireAdminOrderAudit(t, entry, adminRestoreAction, "admin-1", order.ID)
	wantSummary := fmt.Sprintf("admin restore order %s input_tokens=0 output_tokens=300 cached_tokens=0 cache_write_tokens=0 actual_duration_ms=0", order.ID)
	if entry.Summary != wantSummary {
		t.Fatalf("audit summary = %q, want %q", entry.Summary, wantSummary)
	}
	if entry.Reason != "" {
		t.Fatalf("audit reason = %q, want empty", entry.Reason)
	}
	if entry.Metadata["usage_output"] != "300" || entry.Metadata["usage_input"] != "0" ||
		entry.Metadata["usage_cached"] != "0" || entry.Metadata["usage_cache_write"] != "0" ||
		entry.Metadata["actual_duration_ms"] != "0" || len(entry.Metadata) != 6 {
		t.Fatalf("audit metadata = %v", entry.Metadata)
	}
	if entry.RequestID == entries[0].RequestID {
		t.Fatalf("the restore audit row reused the refund request id %q", entry.RequestID)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_settle'`, order.ID); got != 1 {
		t.Fatalf("restore order_settle ledger rows = %d, want 1", got)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 800 || reserved != 0 {
		t.Fatalf("account after admin restore = %d/%d, want 800/0", available, reserved)
	}
	requireAuditRows(t, f.s, 2)

	// A settled order is the idempotent replay of a successful restore: no
	// ledger movement and no audit row.
	replay, err := f.module.Restore(ctx, "admin-1", billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 999})
	if err != nil || replay.Status != "settled" || replay.ActualMicrocredits.Int64() != 200 || replay.OutputTokens != 300 {
		t.Fatalf("admin restore replay = %+v err=%v, want the stored settled order", replay, err)
	}
	if got := len(f.audit.Entries()); got != 2 {
		t.Fatalf("audit entries after restore replay = %d, want 2", got)
	}
	requireAuditRows(t, f.s, 2)

	// A blank actor and a non-refunded order write no audit row.
	if _, err := f.module.Restore(ctx, "   ", billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 300}); !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("admin restore with a blank actor: err = %v, want ErrInvalidRequest", err)
	}
	second := reserveOrder(t, f.module, "admin-restore-from-reserved", 300, 1)
	if _, err := f.module.Restore(ctx, "admin-1", billingapi.SettleRequest{OrderID: second.ID, OutputTokens: 100}); !errors.Is(err, billingapi.ErrIllegalTransition) {
		t.Fatalf("admin restore of a reserved order: err = %v, want ErrIllegalTransition", err)
	}
	if got := len(f.audit.Entries()); got != 2 {
		t.Fatalf("audit entries after refused admin restores = %d, want 2", got)
	}
	requireAuditRows(t, f.s, 2)
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 500 || reserved != 300 {
		t.Fatalf("account after refused admin restores = %d/%d, want 500/300", available, reserved)
	}
}

// TestAdminRestore_AuditFailureRollsBack: a failing audit INSERT rolls the
// restore back: the order stays refunded, no restore ledger row exists, the
// balance is unchanged and the setup refund's audit row is untouched. Dropping
// the trigger lets the same restore succeed.
func TestAdminRestore_AuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)
	order, err := f.module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "user-1", Capability: "text", IdempotencyKey: "admin-restore-rollback",
		Microcredits: bigOf(500), ChargeLimitSet: true, ChargeLimitMicrocredits: bigOf(200),
		OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("seed reserve: %v", err)
	}
	if _, err := f.module.Refund(ctx, order.ID, bigOf(500), "admin-1", "whole refund", "restore-setup-key"); err != nil {
		t.Fatalf("seed refund: %v", err)
	}
	beforeLedger := countLedgerRows(t, f.s)
	installAuditFailure(t, f.db)

	if _, err := f.module.Restore(ctx, "admin-1", billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 300}); !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("admin restore with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	after, err := f.module.Order(ctx, order.ID)
	if err != nil {
		t.Fatalf("order after rollback: %v", err)
	}
	if after.Status != "refunded" || after.ActualMicrocredits.Sign() != 0 || after.RefundedMicrocredits.Int64() != 500 ||
		after.RefundIdempotencyKey != "restore-setup-key" || after.RefundedAt.IsZero() {
		t.Fatalf("order after failed audit = %+v, want still the refunded order", after)
	}
	if got := countRows(t, f.db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_settle'`, order.ID); got != 0 {
		t.Fatalf("restore order_settle ledger rows after rollback = %d, want 0", got)
	}
	if got := countLedgerRows(t, f.s); got != beforeLedger {
		t.Fatalf("ledger rows after rollback = %d, want unchanged %d", got, beforeLedger)
	}
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 1000 || reserved != 0 {
		t.Fatalf("account after rollback = %d/%d, want 1000/0", available, reserved)
	}
	if entries := f.audit.Entries(); len(entries) != 1 || entries[0].Action != adminRefundAction {
		t.Fatalf("audit entries after rollback = %+v, want only the setup refund row", entries)
	}
	requireAuditRows(t, f.s, 1)

	dropAuditFailure(t, f.db)
	restored, err := f.module.Restore(ctx, "admin-1", billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 300})
	if err != nil {
		t.Fatalf("admin restore after the trigger dropped: %v", err)
	}
	if restored.Status != "settled" || restored.ActualMicrocredits.Int64() != 200 || restored.RefundedMicrocredits.Int64() != 300 {
		t.Fatalf("order after retry = %+v, want settled at 200 with 300 refunded", restored)
	}
	entries := f.audit.Entries()
	if len(entries) != 2 {
		t.Fatalf("audit entries after retry = %d, want 2", len(entries))
	}
	requireAdminOrderAudit(t, entries[1], adminRestoreAction, "admin-1", order.ID)
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 800 || reserved != 0 {
		t.Fatalf("account after retry = %d/%d, want 800/0", available, reserved)
	}
	requireAuditRows(t, f.s, 2)
}

// TestOrderEntries_TrustedAndSystemRefundStayUnaudited pins the audit boundary:
// the trusted in-process Reserve / MarkRunning / Settle / MarkUncertain entries
// stay non-audited, and the automatic refund path (ApplyRefund, the refund
// facade) reaches the order facade without producing an administrator audit
// row. Only the administrator entries write billing.admin_* rows.
func TestOrderEntries_TrustedAndSystemRefundStayUnaudited(t *testing.T) {
	ctx := context.Background()
	f := newAdminAuditFixture(t, 1000)

	order := reserveOrder(t, f.module, "trusted-order", 400, 1)
	if _, err := f.module.MarkRunning(ctx, order.ID, "provider-trusted"); err != nil {
		t.Fatalf("trusted mark running: %v", err)
	}
	settled, err := f.module.Settle(ctx, billingapi.SettleRequest{OrderID: order.ID, OutputTokens: 200})
	if err != nil {
		t.Fatalf("trusted settle: %v", err)
	}
	if settled.Status != "settled" || settled.ActualMicrocredits.Int64() != 200 {
		t.Fatalf("trusted settle = %+v, want settled at 200", settled)
	}

	second := reserveOrder(t, f.module, "trusted-system-refund", 400, 0)
	if _, err := f.module.MarkUncertain(ctx, second.ID, "trusted review"); err != nil {
		t.Fatalf("trusted mark uncertain: %v", err)
	}
	// The automatic refund is a system action: it goes through the refund
	// facade, not Module.Refund, so it is not an administrator audit action.
	if err := f.module.ApplyRefund(ctx, refund.Request{
		OrderID: second.ID, Microcredits: bigOf(400), ActorUserID: "system:auto-refund", Reason: "auto refund",
	}); err != nil {
		t.Fatalf("system auto refund: %v", err)
	}
	refunded, err := f.module.Order(ctx, second.ID)
	if err != nil || refunded.Status != "refunded" || refunded.RefundedMicrocredits.Int64() != 400 {
		t.Fatalf("order after system refund = %+v err=%v, want refunded 400", refunded, err)
	}
	if entries := f.audit.Entries(); len(entries) != 0 {
		t.Fatalf("trusted/system entries wrote audit rows: %+v", entries)
	}
	requireAuditRows(t, f.s, 0)
	if available, reserved := atomicAccount(t, f.s, "user-1"); available != 800 || reserved != 0 {
		t.Fatalf("account after trusted/system writes = %d/%d, want 800/0", available, reserved)
	}
}
