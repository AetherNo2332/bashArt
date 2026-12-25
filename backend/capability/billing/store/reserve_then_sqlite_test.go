package store

// Real-database proof of the ReserveRequest.Then seam. The billing store owns
// the reserve transaction; a callback handed to Reserve runs last inside that
// same transaction, after the order row and its order_reserve hold are
// written. A callback error rolls the order, the hold and the callback's own
// writes back together; a replay of the same (user, idempotency key) returns
// the stored order and never runs the callback.
//
// Every test opens a real migrated SQLite file and drives the real billing
// Module over the real store. The callback writes a test-local reserve_then_fake_tasks
// table that exists only in this file's tests and never enters migrations.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/foundation/tx"
)

// reserveThenTaskTable is the test-local task table the callback creates and
// writes through tx.Exec. It is deliberately not part of any migration.
const reserveThenTaskTable = `CREATE TABLE IF NOT EXISTS reserve_then_fake_tasks (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	order_id TEXT NOT NULL
)`

// newReserveThenModule credits one user and wires the real billing Module over
// the migrated SQLite file: the same composition the audit hook tests use.
func newReserveThenModule(t *testing.T, userID string, grant int64) (*S, *sql.DB, billingapi.OrderManager) {
	t.Helper()
	s, db := seedAtomicGrant(t, userID, grant)
	return s, db, newBillingOverSQL(t, s, &billingAuditRecorder{})
}

// scalarIntOn reads one integer aggregate through the callback's transaction
// handle.
func scalarIntOn(ctx context.Context, tn tx.Tx, statement string, args ...any) (int64, error) {
	rows, err := tn.Query(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, errors.New("query returned no row")
	}
	var value int64
	if err := rows.Scan(&value); err != nil {
		return 0, err
	}
	return value, rows.Err()
}

// orderIDOn reads the reserved order's id through the open transaction, which
// lets the callback prove the order row is already visible before it writes its
// task row.
func orderIDOn(ctx context.Context, tn tx.Tx, userID, key string) (string, error) {
	rows, err := tn.Query(ctx,
		`SELECT id FROM billing_orders WHERE user_id = ? AND idempotency_key = ?`, userID, key)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", err
		}
		return "", errors.New("order row is not visible in the transaction")
	}
	var id string
	if err := rows.Scan(&id); err != nil {
		return "", err
	}
	return id, rows.Err()
}

// accountOn reads the balance buckets through the callback's transaction
// handle, so the test can assert the hold was already applied when Then ran.
func accountOn(ctx context.Context, tn tx.Tx, userID string) (available, reserved int64, err error) {
	rows, err := tn.Query(ctx,
		`SELECT available_microcredits, reserved_microcredits FROM credit_accounts WHERE user_id = ?`, userID)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, 0, err
		}
		return 0, 0, errors.New("account row is not visible in the transaction")
	}
	if err := rows.Scan(&available, &reserved); err != nil {
		return 0, 0, err
	}
	return available, reserved, rows.Err()
}

// TestReserveThen_CallbackRunsAfterOrderAndHoldInSameTx: inside Then the
// reserved order, its order_reserve ledger row and the moved balance are
// already visible on the same transaction handle. The callback creates the
// test-local task table and inserts one task row through tx.Exec; after the
// commit the order, hold and task rows are all readable through the pool.
func TestReserveThen_CallbackRunsAfterOrderAndHoldInSameTx(t *testing.T) {
	ctx := context.Background()
	s, db, module := newReserveThenModule(t, "u1", 1_000_000)
	const key = "reserve-then-commit"

	var (
		calls                               int
		callbackOrderID                     string
		callbackHolds                       int64
		callbackAvailable, callbackReserved int64
	)
	then := func(tn tx.Tx) error {
		calls++
		if tn == nil {
			return errors.New("reserve callback: nil transaction")
		}
		orderID, err := orderIDOn(ctx, tn, "u1", key)
		if err != nil {
			return fmt.Errorf("callback read order: %w", err)
		}
		callbackOrderID = orderID
		callbackHolds, err = scalarIntOn(ctx, tn,
			`SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_reserve'`, orderID)
		if err != nil {
			return fmt.Errorf("callback read hold: %w", err)
		}
		callbackAvailable, callbackReserved, err = accountOn(ctx, tn, "u1")
		if err != nil {
			return fmt.Errorf("callback read account: %w", err)
		}
		if _, err := tn.Exec(ctx, reserveThenTaskTable); err != nil {
			return fmt.Errorf("callback create task table: %w", err)
		}
		if _, err := tn.Exec(ctx,
			`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
			"task-commit", "u1", orderID); err != nil {
			return fmt.Errorf("callback insert task: %w", err)
		}
		return nil
	}

	order, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: key,
		Microcredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
		Then: then,
	})
	if err != nil {
		t.Fatalf("reserve with callback: %v", err)
	}
	if calls != 1 {
		t.Fatalf("callback calls = %d, want 1", calls)
	}
	if callbackOrderID != order.ID {
		t.Fatalf("order visible inside callback = %q, want %q", callbackOrderID, order.ID)
	}
	if callbackHolds != 1 {
		t.Fatalf("order_reserve rows visible inside callback = %d, want 1", callbackHolds)
	}
	if callbackAvailable != 999_500 || callbackReserved != 500 {
		t.Fatalf("account visible inside callback = %d/%d, want 999500/500", callbackAvailable, callbackReserved)
	}

	// The commit exposed all three rows together: the billing order, its hold
	// and the task the callback wrote on the same transaction handle.
	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders WHERE id = ?`, order.ID); got != 1 {
		t.Fatalf("billing_orders rows after commit = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_reserve'`, order.ID); got != 1 {
		t.Fatalf("order_reserve rows after commit = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM reserve_then_fake_tasks WHERE order_id = ? AND user_id = ?`, order.ID, "u1"); got != 1 {
		t.Fatalf("task rows after commit = %d, want 1", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_500 || reserved != 500 {
		t.Fatalf("account after commit = %d/%d, want 999500/500", available, reserved)
	}
}

// TestReserveThen_CallbackFailureRollsBackOrderAndHold: the callback writes a
// task row and then returns an error. The real SQLite rollback must remove the
// order, the hold ledger row, the moved balance and the task row together. The
// task table is created before the reserve so the absent row is observable
// after the rollback; the same key can then reserve again cleanly.
func TestReserveThen_CallbackFailureRollsBackOrderAndHold(t *testing.T) {
	ctx := context.Background()
	s, db, module := newReserveThenModule(t, "u1", 1_000_000)
	const key = "reserve-then-rollback"
	mustExecSQL(t, db, reserveThenTaskTable)

	injected := errors.New("injected task persistence failure")
	var (
		calls           int
		callbackOrderID string
	)
	then := func(tn tx.Tx) error {
		calls++
		orderID, err := orderIDOn(ctx, tn, "u1", key)
		if err != nil {
			return fmt.Errorf("callback read order: %w", err)
		}
		callbackOrderID = orderID
		if _, err := tn.Exec(ctx,
			`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
			"task-rollback", "u1", orderID); err != nil {
			return fmt.Errorf("callback insert task: %w", err)
		}
		return injected
	}

	_, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: key,
		Microcredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
		Then: then,
	})
	if err == nil {
		t.Fatal("reserve succeeded although the callback returned an error")
	}
	if !errors.Is(err, billingapi.ErrStoreUnavailable) {
		t.Fatalf("reserve err = %v, want ErrStoreUnavailable", err)
	}
	if calls != 1 {
		t.Fatalf("callback calls = %d, want 1", calls)
	}
	if callbackOrderID == "" {
		t.Fatal("callback never saw the order row before failing")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders`); got != 0 {
		t.Fatalf("billing_orders rows after rollback = %d, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders WHERE user_id = ? AND idempotency_key = ?`, "u1", key); got != 0 {
		t.Fatalf("rolled-back order rows = %d, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 0 {
		t.Fatalf("order_reserve rows after rollback = %d, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 1 {
		t.Fatalf("ledger rows after rollback = %d, want 1 (only the seed grant)", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM reserve_then_fake_tasks`); got != 0 {
		t.Fatalf("task rows after rollback = %d, want 0", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 1_000_000 || reserved != 0 {
		t.Fatalf("account after rollback = %d/%d, want 1000000/0", available, reserved)
	}

	// The rollback left no replay poison: the same key can be reserved again.
	recovered, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: key,
		Microcredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
	})
	if err != nil {
		t.Fatalf("reserve after rollback: %v", err)
	}
	if recovered.Status != "reserved" || recovered.ReservedMicrocredits.Int64() != 500 {
		t.Fatalf("recovered order = %+v, want reserved/500", recovered)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders WHERE id = ?`, recovered.ID); got != 1 {
		t.Fatalf("billing_orders rows after retry = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE order_id = ? AND entry_type = 'order_reserve'`, recovered.ID); got != 1 {
		t.Fatalf("order_reserve rows after retry = %d, want 1", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_500 || reserved != 500 {
		t.Fatalf("account after retry = %d/%d, want 999500/500", available, reserved)
	}
}

// TestReserveThen_ReplaySkipsCallback: the first reserve creates the order and
// runs the callback once. A replay with the same (user, idempotency key)
// returns the stored order, writes no second order or hold, and does not run
// the callback supplied by the replay call. A same-key request with a different
// amount is still the same idempotency slot: single order, single hold, single
// task, no callback.
func TestReserveThen_ReplaySkipsCallback(t *testing.T) {
	ctx := context.Background()
	s, db, module := newReserveThenModule(t, "u1", 1_000_000)
	const key = "reserve-then-replay"

	firstCalls := 0
	firstThen := func(tn tx.Tx) error {
		firstCalls++
		orderID, err := orderIDOn(ctx, tn, "u1", key)
		if err != nil {
			return fmt.Errorf("callback read order: %w", err)
		}
		if _, err := tn.Exec(ctx, reserveThenTaskTable); err != nil {
			return fmt.Errorf("callback create task table: %w", err)
		}
		if _, err := tn.Exec(ctx,
			`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
			"task-replay", "u1", orderID); err != nil {
			return fmt.Errorf("callback insert task: %w", err)
		}
		return nil
	}
	first, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: key,
		Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
		Then: firstThen,
	})
	if err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	if firstCalls != 1 {
		t.Fatalf("first reserve callback calls = %d, want 1", firstCalls)
	}

	replayCalls := 0
	replayThen := func(tn tx.Tx) error {
		replayCalls++
		return errors.New("replay must not run the reserve callback")
	}
	second, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: key,
		Microcredits: bigOf(400), OutputTokenPriceMicrocredits: bigOf(1),
		Then: replayThen,
	})
	if err != nil {
		t.Fatalf("replay reserve: %v", err)
	}
	if replayCalls != 0 {
		t.Fatalf("replay callback calls = %d, want 0", replayCalls)
	}
	if second.ID != first.ID {
		t.Fatalf("replay returned order %q, want the stored %q", second.ID, first.ID)
	}
	if second.Status != "reserved" || second.ReservedMicrocredits.Int64() != 400 {
		t.Fatalf("replayed order = %+v, want the stored reserved/400 order", second)
	}

	// A new request body under the same key is not a new write either: it hits
	// the same idempotency slot and returns the stored order without running
	// the callback.
	otherCalls := 0
	other, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: key,
		Microcredits: bigOf(700), OutputTokenPriceMicrocredits: bigOf(1),
		Then: func(tn tx.Tx) error {
			otherCalls++
			return errors.New("same-key request must not run the reserve callback")
		},
	})
	if err != nil {
		t.Fatalf("same-key reserve with a new amount: %v", err)
	}
	if otherCalls != 0 {
		t.Fatalf("same-key callback calls = %d, want 0", otherCalls)
	}
	if other.ID != first.ID || other.ReservedMicrocredits.Int64() != 400 {
		t.Fatalf("same-key order = %q/%d, want the stored %q/400", other.ID, other.ReservedMicrocredits.Int64(), first.ID)
	}

	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders`); got != 1 {
		t.Fatalf("billing_orders rows after replays = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 1 {
		t.Fatalf("order_reserve rows after replays = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries`); got != 2 {
		t.Fatalf("ledger rows after replays = %d, want 2 (seed grant + one hold)", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM reserve_then_fake_tasks`); got != 1 {
		t.Fatalf("task rows after replays = %d, want 1", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_600 || reserved != 400 {
		t.Fatalf("account after replays = %d/%d, want 999600/400", available, reserved)
	}
}

// TestReserveThen_ReserveFailureNeverRunsCallback: a reserve refused before
// the write — insufficient credits, or a validation error — returns its error
// without invoking Then and without writing an order, a hold or a task row.
func TestReserveThen_ReserveFailureNeverRunsCallback(t *testing.T) {
	ctx := context.Background()
	s, db, module := newReserveThenModule(t, "u1", 100)
	mustExecSQL(t, db, reserveThenTaskTable)

	calls := 0
	then := func(tn tx.Tx) error {
		calls++
		_, err := tn.Exec(ctx,
			`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
			"task-unreachable", "u1", "no-order")
		return err
	}

	_, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "reserve-then-insufficient",
		Microcredits: bigOf(300), OutputTokenPriceMicrocredits: bigOf(1),
		Then: then,
	})
	if !errors.Is(err, billingapi.ErrInsufficientCredits) {
		t.Fatalf("reserve 300 against a 100 balance: err = %v, want ErrInsufficientCredits", err)
	}
	if calls != 0 {
		t.Fatalf("callback calls after insufficient-credit refusal = %d, want 0", calls)
	}

	// A validation failure (blank idempotency key) stops even earlier.
	_, err = module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: "",
		Microcredits: bigOf(50), OutputTokenPriceMicrocredits: bigOf(1),
		Then: then,
	})
	if !errors.Is(err, billingapi.ErrInvalidRequest) {
		t.Fatalf("reserve with a blank idempotency key: err = %v, want ErrInvalidRequest", err)
	}
	if calls != 0 {
		t.Fatalf("callback calls after validation refusal = %d, want 0", calls)
	}

	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders`); got != 0 {
		t.Fatalf("billing_orders rows after refusals = %d, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM credit_ledger_entries WHERE entry_type = 'order_reserve'`); got != 0 {
		t.Fatalf("order_reserve rows after refusals = %d, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM reserve_then_fake_tasks`); got != 0 {
		t.Fatalf("task rows after refusals = %d, want 0", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 100 || reserved != 0 {
		t.Fatalf("account after refusals = %d/%d, want 100/0", available, reserved)
	}
}

// TestReserveThen_PreMintedOrderID: a consumer that writes its own rows inside
// Then needs the order id before Reserve returns. Passing ReserveRequest.OrderID
// makes Reserve use that id for the new order and the callback sees the same id
// on the open transaction. A replay of the same key keeps the stored id even if
// the caller mints a new one.
func TestReserveThen_PreMintedOrderID(t *testing.T) {
	ctx := context.Background()
	s, db, module := newReserveThenModule(t, "u1", 1_000_000)
	mustExecSQL(t, db, reserveThenTaskTable)
	const key = "reserve-then-preminted-order"
	const minted = "order-from-task"

	var seen string
	then := func(tn tx.Tx) error {
		var err error
		seen, err = orderIDOn(ctx, tn, "u1", key)
		if err != nil {
			return err
		}
		_, err = tn.Exec(ctx,
			`INSERT INTO reserve_then_fake_tasks (id, user_id, order_id) VALUES (?, ?, ?)`,
			"task-preminted", "u1", minted)
		return err
	}
	order, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: key, OrderID: minted,
		Microcredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
		Then: then,
	})
	if err != nil {
		t.Fatalf("reserve with pre-minted order id: %v", err)
	}
	if order.ID != minted || seen != minted {
		t.Fatalf("order id = %q, callback saw %q, want %q", order.ID, seen, minted)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders WHERE id = ?`, minted); got != 1 {
		t.Fatalf("billing rows for pre-minted id = %d, want 1", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM reserve_then_fake_tasks WHERE order_id = ?`, minted); got != 1 {
		t.Fatalf("callback task rows = %d, want 1", got)
	}

	calls := 0
	replay, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID: "u1", Capability: "text", IdempotencyKey: key, OrderID: "another-id",
		Microcredits: bigOf(500), OutputTokenPriceMicrocredits: bigOf(1),
		Then: func(tn tx.Tx) error { calls++; return nil },
	})
	if err != nil {
		t.Fatalf("replay with a different minted id: %v", err)
	}
	if replay.ID != minted {
		t.Fatalf("replayed order id = %q, want the stored %q", replay.ID, minted)
	}
	if calls != 0 {
		t.Fatalf("replay callback calls = %d, want 0", calls)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM billing_orders WHERE id = 'another-id'`); got != 0 {
		t.Fatalf("replay inserted a second order: %d rows", got)
	}
	if available, reserved := atomicAccount(t, s, "u1"); available != 999_500 || reserved != 500 {
		t.Fatalf("account after reserve+replay = %d/%d, want 999500/500", available, reserved)
	}
}

// TestReserve_PersistsModelRouteFactsThroughModule drives the real Module over
// the real store: the four model/route facts sent on ReserveRequest are persisted
// on the order row and readable back.
func TestReserve_PersistsModelRouteFactsThroughModule(t *testing.T) {
	ctx := context.Background()
	s, db, module := newReserveThenModule(t, "u1", 1_000_000)
	const key = "reserve-model-facts"

	order, err := module.Reserve(ctx, billingapi.ReserveRequest{
		UserID:                       "u1",
		Capability:                   "text",
		IdempotencyKey:               key,
		Microcredits:                 bigOf(500),
		OutputTokenPriceMicrocredits: bigOf(1),
		ModelKey:                     "mk-1",
		LogicalModelID:               "lm-1",
		ChannelID:                    "ch-1",
		ChannelModelID:               "cm-1",
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if order.ModelKey != "mk-1" || order.LogicalModelID != "lm-1" ||
		order.ChannelID != "ch-1" || order.ChannelModelID != "cm-1" {
		t.Fatalf("reserve order facts = %+v", order)
	}
	for col, want := range map[string]string{
		"model_key": "mk-1", "logical_model_id": "lm-1",
		"channel_id": "ch-1", "channel_model_id": "cm-1",
	} {
		if got := textValue(t, db, "SELECT "+col+" FROM billing_orders WHERE id = ?", order.ID); got != want {
			t.Fatalf("raw "+col+" = %q, want %q", got, want)
		}
	}
	_ = s
}
