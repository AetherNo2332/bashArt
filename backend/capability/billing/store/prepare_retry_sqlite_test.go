package store

// Real-SQLite proof of the B15 PrepareRetry seam. It drives the real
// billing.Module over a migrated SQLite file and asserts:
//   - reserved and running orders re-arm in place, touch updated_at and run
//     Then inside the same transaction with zero ledger movement;
//   - a failure returned by Then rolls back both updated_at and the callback's
//     own SQL writes;
//   - settled, uncertain and refunded orders fail closed with ErrRetryNotAllowed
//     and never run Then.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/api/contracttest"
	"bashart/backend/foundation/tx"
)

const prepareRetryTaskTable = `CREATE TABLE IF NOT EXISTS prepare_retry_fake_tasks (
	id TEXT PRIMARY KEY,
	order_id TEXT NOT NULL,
	attempt INTEGER NOT NULL
)`

func newPrepareRetryModule(t *testing.T, userID string, grant int64) (*S, *sql.DB, *billing.Module) {
	t.Helper()
	s, db := seedAtomicGrant(t, userID, grant)
	deps, _ := contracttest.NewDeps()
	deps.Ledger = s
	deps.Orders = s
	deps.Patrol = s
	deps.Shop = s
	deps.Now = fixedClock
	deps.Audit = &billingAuditRecorder{}
	module, err := billing.New(deps)
	if err != nil {
		t.Fatalf("new billing module: %v", err)
	}
	return s, db, module
}

func TestPrepareRetry_ReservedAndRunningCommitAtomicallyWithoutLedgerMove(t *testing.T) {
	ctx := context.Background()
	s, db, module := newPrepareRetryModule(t, "u1", 1_000_000)
	mustExecSQL(t, db, prepareRetryTaskTable)

	ord, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "pr-reserved",
		Microcredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}

	retryAt1 := fixedAt.Add(10 * time.Minute)
	got, err := module.PrepareRetry(ctx, billingapi.PrepareRetryRequest{
		OrderID: ord.ID, IdempotencyKey: "retry-1", Now: retryAt1,
		Then: func(tn tx.Tx) error {
			_, err := tn.Exec(ctx,
				`INSERT INTO prepare_retry_fake_tasks (id, order_id, attempt) VALUES (?, ?, ?)`,
				"t-1", ord.ID, 2)
			return err
		},
	})
	if err != nil {
		t.Fatalf("PrepareRetry reserved: %v", err)
	}
	if got.Status != "reserved" || !got.UpdatedAt.Equal(retryAt1) {
		t.Fatalf("reserved retry got=%+v, want reserved updated_at=%v", got, retryAt1)
	}
	if count := countRows(t, db, `SELECT COUNT(*) FROM prepare_retry_fake_tasks WHERE order_id = ? AND attempt = 2`, ord.ID); count != 1 {
		t.Fatalf("task rows after reserved retry = %d, want 1", count)
	}
	if count := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); count != 2 {
		t.Fatalf("ledger rows after reserved retry = %d, want 2 (seed + single reserve)", count)
	}
	if avail, res := atomicAccount(t, s, "u1"); avail != 999_500 || res != 500 {
		t.Fatalf("account after reserved retry = %d/%d, want 999500/500", avail, res)
	}

	running, err := module.MarkRunning(ctx, ord.ID, "prov-123")
	if err != nil {
		t.Fatalf("mark running: %v", err)
	}
	retryAt2 := retryAt1.Add(5 * time.Minute)
	got, err = module.PrepareRetry(ctx, billingapi.PrepareRetryRequest{
		OrderID: running.ID, IdempotencyKey: "retry-2", Now: retryAt2,
		Then: func(tn tx.Tx) error {
			_, err := tn.Exec(ctx,
				`INSERT INTO prepare_retry_fake_tasks (id, order_id, attempt) VALUES (?, ?, ?)`,
				"t-2", running.ID, 3)
			return err
		},
	})
	if err != nil {
		t.Fatalf("PrepareRetry running: %v", err)
	}
	if got.Status != "running" || got.ProviderReqID != "prov-123" || !got.UpdatedAt.Equal(retryAt2) {
		t.Fatalf("running retry got=%+v, want running / prov-123 / %v", got, retryAt2)
	}
	if count := countRows(t, db, `SELECT COUNT(*) FROM prepare_retry_fake_tasks WHERE order_id = ?`, ord.ID); count != 2 {
		t.Fatalf("task rows after running retry = %d, want 2", count)
	}
	if count := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); count != 2 {
		t.Fatalf("ledger rows after running retry = %d, want 2", count)
	}
	if avail, res := atomicAccount(t, s, "u1"); avail != 999_500 || res != 500 {
		t.Fatalf("account after running retry = %d/%d, want 999500/500", avail, res)
	}
}

func TestPrepareRetry_ThenErrorRollsBackOrderTouchAndTaskWrite(t *testing.T) {
	ctx := context.Background()
	s, db, module := newPrepareRetryModule(t, "u1", 1_000_000)
	mustExecSQL(t, db, prepareRetryTaskTable)

	ord, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "pr-rollback",
		Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	before, err := module.Order(ctx, ord.ID)
	if err != nil {
		t.Fatalf("load before: %v", err)
	}

	_, err = module.PrepareRetry(ctx, billingapi.PrepareRetryRequest{
		OrderID: ord.ID, IdempotencyKey: "retry-rb", Now: fixedAt.Add(30 * time.Minute),
		Then: func(tn tx.Tx) error {
			if _, execErr := tn.Exec(ctx,
				`INSERT INTO prepare_retry_fake_tasks (id, order_id, attempt) VALUES (?, ?, ?)`,
				"t-rb", ord.ID, 2); execErr != nil {
				return execErr
			}
			return errors.New("injected task retry failure")
		},
	})
	if !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("rollback err = %v, want ErrStoreUnavailable", err)
	}
	after, err := module.Order(ctx, ord.ID)
	if err != nil {
		t.Fatalf("load after: %v", err)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("updated_at after rollback = %v, want original %v", after.UpdatedAt, before.UpdatedAt)
	}
	if count := countRows(t, db, `SELECT COUNT(*) FROM prepare_retry_fake_tasks`); count != 0 {
		t.Fatalf("task rows after rollback = %d, want 0", count)
	}
	if avail, res := atomicAccount(t, s, "u1"); avail != 999_600 || res != 400 {
		t.Fatalf("account after rollback = %d/%d, want 999600/400", avail, res)
	}

	// Classified sentinel from Then is preserved across rollback.
	dupErr := fmt.Errorf("%w: duplicate retry key", billingapi.ErrInvalidRequest)
	_, err = module.PrepareRetry(ctx, billingapi.PrepareRetryRequest{
		OrderID: ord.ID, IdempotencyKey: "retry-dup", Now: fixedAt.Add(31 * time.Minute),
		Then: func(tn tx.Tx) error { return dupErr },
	})
	if !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("classified Then err = %v, want ErrInvalidRequest", err)
	}
}

func TestPrepareRetry_RefusesSettledUncertainAndRefunded(t *testing.T) {
	ctx := context.Background()
	_, db, module := newPrepareRetryModule(t, "u1", 1_000_000)
	mustExecSQL(t, db, prepareRetryTaskTable)

	makeOrder := func(key string) billingapi.Order {
		t.Helper()
		ord, err := module.Reserve(ctx, billingapi.ReserveRequest{
			UserID: "u1", Capability: "text", IdempotencyKey: key,
			Microcredits: bigOf(200), OutputTokenPriceMicrocredits: bigOf(1),
		})
		if err != nil {
			t.Fatalf("reserve %s: %v", key, err)
		}
		return ord
	}

	settled := makeOrder("pr-settled")
	if _, err := module.Settle(ctx, billingapi.SettleRequest{OrderID: settled.ID, OutputTokens: 100}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	uncertain := makeOrder("pr-uncertain")
	if _, err := module.MarkUncertain(ctx, uncertain.ID, "provider timeout"); err != nil {
		t.Fatalf("uncertain: %v", err)
	}
	refunded := makeOrder("pr-refunded")
	if _, err := module.Refund(ctx, refunded.ID, bigOf(200), "admin-1", "failed", "ref-pr"); err != nil {
		t.Fatalf("refund: %v", err)
	}

	for _, tc := range []struct {
		name    string
		orderID string
	}{
		{"settled", settled.ID},
		{"uncertain", uncertain.ID},
		{"refunded", refunded.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, err := module.Order(ctx, tc.orderID)
			if err != nil {
				t.Fatalf("load before: %v", err)
			}
			calls := 0
			_, err = module.PrepareRetry(ctx, billingapi.PrepareRetryRequest{
				OrderID: tc.orderID, IdempotencyKey: "retry-" + tc.name, Now: fixedAt.Add(time.Hour),
				Then: func(tx.Tx) error { calls++; return nil },
			})
			if !errors.Is(err, billingapi.ErrRetryNotAllowed) {
				t.Fatalf("%s err = %v, want ErrRetryNotAllowed", tc.name, err)
			}
			if calls != 0 {
				t.Fatalf("%s called Then %d times, want 0", tc.name, calls)
			}
			after, err := module.Order(ctx, tc.orderID)
			if err != nil {
				t.Fatalf("load after: %v", err)
			}
			if !after.UpdatedAt.Equal(before.UpdatedAt) {
				t.Fatalf("%s updated_at mutated: %v -> %v", tc.name, before.UpdatedAt, after.UpdatedAt)
			}
		})
	}
}
