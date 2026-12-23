//go:build pg_live

package assembly_test

import (
	"context"
	"errors"
	"math/big"
	"testing"

	assetsapi "bashart/backend/capability/assets/api"
	billingapi "bashart/backend/capability/billing/api"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	"bashart/backend/foundation/tx"
)

// pgTxCount runs one COUNT(*) through a callback's open transaction handle and
// returns errors instead of failing the test. A transaction owns one
// connection: the caller must close the rows before issuing the next statement
// on the same tx, and a failing test inside the store-owned callback would
// bypass the rollback path via Goexit.
func pgTxCount(ctx context.Context, tn tx.Tx, query string, args ...any) (int, error) {
	rows, err := tn.Query(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	if !rows.Next() {
		err := rows.Err()
		if closeErr := rows.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = errors.New("count query returned no row")
		}
		return 0, err
	}
	var n int
	if err := rows.Scan(&n); err != nil {
		_ = rows.Close()
		return 0, err
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	return n, nil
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
			var found string
			if rows.Next() {
				if err := rows.Scan(&found); err != nil {
					_ = rows.Close()
					return err
				}
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return err
			}
			// Close before the next statement on this transaction's single connection.
			if err := rows.Close(); err != nil {
				return err
			}
			if found == "" {
				return errors.New("order row is not visible inside the reserve transaction")
			}
			orderIDIn = found
			sawOrder = true
			hold, err := pgTxCount(ctx, tn,
				`SELECT COUNT(*) FROM credit_ledger_entries WHERE user_id = $1 AND entry_type = 'order_reserve'`, g.user.UserID)
			if err != nil {
				return err
			}
			sawHold = hold
			_, err = tn.Exec(ctx,
				`INSERT INTO reserve_then_live_tasks (id, order_id) VALUES ($1, $2)`, "task-ok", found)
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
	if orderIDIn != order.ID {
		t.Fatalf("order id visible inside Then = %q, want the returned order %q", orderIDIn, order.ID)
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

// TestPG_Live_AssetsOwnerReadAndPutBytes is the PostgreSQL proof of the two W5
// assets contracts: PutBytes stores bytes and registers the resource in one
// admission-guarded path, owner reads return the row, foreign reads are
// ErrNotFound, the upload key is idempotent, and a quota refusal writes neither
// an object row nor used bytes.
func TestPG_Live_AssetsOwnerReadAndPutBytes(t *testing.T) {
	ctx := context.Background()
	g := newPGGraph(t)
	owner := g.user.UserID
	other := g.admin.UserID
	data := []byte("pg-live-image-bytes-for-owner-read-and-putbytes")

	before, err := g.graph.StorageQuota.Status(ctx, owner)
	if err != nil {
		t.Fatalf("quota before PutBytes: %v", err)
	}
	resource, err := g.graph.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: owner, UploadKey: "result:pg-task-1:0", TotalSize: int64(len(data)), Kind: "image",
	}, data)
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	if resource.ID == "" || resource.UserID != owner || resource.Kind != "image" ||
		resource.StoredBytes != int64(len(data)) || resource.UploadKey != "result:pg-task-1:0" {
		t.Fatalf("PutBytes resource = %+v, want owner %s kind image %d bytes", resource, owner, len(data))
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM resources WHERE id = $1 AND user_id = $2`, resource.ID, owner); got != 1 {
		t.Fatalf("resources rows for PutBytes = %d, want 1", got)
	}
	after, err := g.graph.StorageQuota.Status(ctx, owner)
	if err != nil {
		t.Fatalf("quota after PutBytes: %v", err)
	}
	if after.UsedBytes != before.UsedBytes+int64(len(data)) {
		t.Fatalf("used bytes after PutBytes = %d, want %d + %d", after.UsedBytes, before.UsedBytes, len(data))
	}

	// Owner read returns the same row; a different account gets ErrNotFound.
	got, err := g.graph.Assets.Resource(ctx, owner, resource.ID)
	if err != nil {
		t.Fatalf("owner Resource read: %v", err)
	}
	if got.ID != resource.ID || got.Kind != "image" || got.StoredBytes != resource.StoredBytes {
		t.Fatalf("owner Resource = %+v, want the PutBytes row", got)
	}
	if _, err := g.graph.Assets.Resource(ctx, other, resource.ID); !errors.Is(err, assetsapi.ErrNotFound) {
		t.Fatalf("foreign Resource read err = %v, want ErrNotFound", err)
	}

	// Same upload key is idempotent: same resource, no second row, no new used bytes.
	again, err := g.graph.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: owner, UploadKey: "result:pg-task-1:0", TotalSize: int64(len(data)), Kind: "image",
	}, data)
	if err != nil {
		t.Fatalf("PutBytes replay: %v", err)
	}
	if again.ID != resource.ID {
		t.Fatalf("PutBytes replay resource id = %q, want %q", again.ID, resource.ID)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM resources WHERE user_id = $1 AND upload_key = $2`, owner, "result:pg-task-1:0"); got != 1 {
		t.Fatalf("resources rows after PutBytes replay = %d, want 1", got)
	}
	afterReplay, err := g.graph.StorageQuota.Status(ctx, owner)
	if err != nil {
		t.Fatalf("quota after PutBytes replay: %v", err)
	}
	if afterReplay.UsedBytes != after.UsedBytes {
		t.Fatalf("used bytes after PutBytes replay = %d, want unchanged %d", afterReplay.UsedBytes, after.UsedBytes)
	}

	// Quota refusal must not store bytes or register a row. Give the other user a
	// tiny grant, then push stored used_bytes to the effective capacity so the
	// next upload breaches effective bytes and exceeds the backdated grace window
	// (ErrOverLimit) before any byte moves.
	if _, err := g.graph.StorageQuota.IssueGrant(ctx, storagequotaapi.IssueGrantRequest{UserID: other, Bytes: 8, DurationDays: 0, CreatedBy: "test"}); err != nil {
		t.Fatalf("IssueGrant tiny: %v", err)
	}
	graceWrite, err := g.graph.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: other, UploadKey: "result:pg-task-grace:0", Kind: "image",
	}, data)
	if err != nil {
		t.Fatalf("first PutBytes: %v", err)
	}
	if graceWrite.UserID != other {
		t.Fatalf("grace write owner = %q, want %q", graceWrite.UserID, other)
	}
	beforeGrace, err := g.graph.StorageQuota.Status(ctx, other)
	if err != nil {
		t.Fatalf("quota before backdate: %v", err)
	}
	if _, err := g.db.ExecContext(ctx,
		`UPDATE user_storage_states SET used_bytes = $1, over_limit_since = $2 WHERE user_id = $3`,
		beforeGrace.EffectiveBytes, "2026-12-01T00:00:00Z", other); err != nil {
		t.Fatalf("backdate over_limit_since: %v", err)
	}
	if st, err := g.graph.StorageQuota.Status(ctx, other); err != nil || !st.GraceExpired {
		t.Fatalf("grace state after backdate = (%+v, err=%v), want GraceExpired", st, err)
	}
	if _, err := g.graph.Assets.PutBytes(ctx, assetsapi.UploadRequest{
		UserID: other, UploadKey: "result:pg-task-quota:0", Kind: "image",
	}, data); err == nil {
		t.Fatal("PutBytes succeeded although the payload exceeds the storage grant")
	} else if !errors.Is(err, storagequotaapi.ErrOverLimit) {
		t.Fatalf("over-quota PutBytes err = %v, want ErrOverLimit", err)
	}
	if got := pgAuditCount(t, g.db, `SELECT COUNT(*) FROM resources WHERE user_id = $1 AND upload_key = $2`, other, "result:pg-task-quota:0"); got != 0 {
		t.Fatalf("resources row after quota refusal = %d, want 0", got)
	}
	t.Logf("PG_LIVE_ASSETS_OWNER_PUTBYTES_OK resource=%s used=%d->%d", resource.ID, before.UsedBytes, after.UsedBytes)
}
