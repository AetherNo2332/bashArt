package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway/operations"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type journalFixture struct {
	journal *operations.T
	db      *sql.DB
	clock   *time.Time
}

func openSQLiteJournal(t *testing.T) *journalFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agentgateway.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("apply migrations second time: %v", err)
	}
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	clock := &now
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}
	journal, err := operations.New(operations.Deps{
		DB:  wrapped,
		Now: func() time.Time { return *clock },
	})
	if err != nil {
		t.Fatalf("operations.New: %v", err)
	}
	return &journalFixture{journal: journal, db: db, clock: clock}
}

func journalIntent(owner, key string) operations.Intent {
	return operations.Intent{
		OwnerUserID: owner, IdemKey: key, RunID: "run-1", OperationID: "batch-1:0",
		ToolName: "critique.review.start", ToolVersion: 1, RequestDigest: "digest-1",
		ScopeJSON: `{"type":"asset","id":"asset-1"}`,
	}
}

func countJournalRows(t *testing.T, db *sql.DB, owner, key string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM agent_platform_operations WHERE owner_user_id = ? AND idem_key = ?`, owner, key).Scan(&n); err != nil {
		t.Fatalf("count journal row: %v", err)
	}
	return n
}

func TestSQLiteJournalMigrationTwiceIsIdempotentAndCreatesTable(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "migrate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for round := 0; round < 2; round++ {
		if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
			t.Fatalf("apply round %d: %v", round, err)
		}
	}
	all, err := migrations.All()
	if err != nil {
		t.Fatal(err)
	}
	var applied int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != len(all) {
		t.Fatalf("schema_migrations rows = %d, want %d", applied, len(all))
	}
	var table string
	if err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='agent_platform_operations'`).Scan(&table); err != nil {
		t.Fatalf("agent_platform_operations table missing: %v", err)
	}
	var index string
	if err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='index' AND name='idx_agent_platform_operations_run'`).Scan(&index); err != nil {
		t.Fatalf("run index missing: %v", err)
	}
}

func TestSQLiteJournalIntentThenSuccessReplaysStoredResultOnce(t *testing.T) {
	fx := openSQLiteJournal(t)
	ctx := context.Background()
	intent := journalIntent("alice", "op_ok")

	entry, created, err := fx.journal.Begin(ctx, intent)
	if err != nil || !created || entry.Status != operations.StatusIntent {
		t.Fatalf("Begin created=%v entry=%+v err=%v", created, entry, err)
	}
	// A second Begin with the same request returns the committed intent and
	// never claims creation again.
	again, created, err := fx.journal.Begin(ctx, intent)
	if err != nil || created || again.Status != operations.StatusIntent {
		t.Fatalf("Begin replay created=%v entry=%+v err=%v", created, again, err)
	}
	if n := countJournalRows(t, fx.db, "alice", "op_ok"); n != 1 {
		t.Fatalf("rows after double Begin = %d, want 1", n)
	}

	*fx.clock = fx.clock.Add(time.Second)
	result := `{"status":"ok","content":[{"kind":"json","text":"{\"review_id\":\"rev-1\"}"}]}`
	done, err := fx.journal.Complete(ctx, "alice", "op_ok", intent.RequestDigest, result)
	if err != nil || done.Status != operations.StatusSucceeded || done.ResultJSON != result {
		t.Fatalf("Complete entry=%+v err=%v", done, err)
	}
	if !done.UpdatedAt.Equal(*fx.clock) || !done.CreatedAt.Equal(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("timestamps created=%v updated=%v", done.CreatedAt, done.UpdatedAt)
	}

	// Same request replay returns the terminal row, not a new intent.
	replay, created, err := fx.journal.Begin(ctx, intent)
	if err != nil || created || replay.Status != operations.StatusSucceeded || replay.ResultJSON != result {
		t.Fatalf("Begin terminal replay created=%v entry=%+v err=%v", created, replay, err)
	}
	// A late Complete with different bytes can never overwrite the terminal
	// result; the stored result wins.
	late, err := fx.journal.Complete(ctx, "alice", "op_ok", intent.RequestDigest, `{"status":"ok","content":[]}`)
	if err != nil || late.ResultJSON != result {
		t.Fatalf("late Complete entry=%+v err=%v", late, err)
	}
	stored, found, err := fx.journal.Get(ctx, "alice", "op_ok")
	if err != nil || !found || stored.ResultJSON != result || stored.Status != operations.StatusSucceeded {
		t.Fatalf("Get stored=%+v found=%v err=%v", stored, found, err)
	}
	if n := countJournalRows(t, fx.db, "alice", "op_ok"); n != 1 {
		t.Fatalf("rows after replay/late complete = %d, want 1", n)
	}
}

func TestSQLiteJournalConflictsAndFailedResult(t *testing.T) {
	fx := openSQLiteJournal(t)
	ctx := context.Background()
	intent := journalIntent("alice", "op_fail")
	if _, created, err := fx.journal.Begin(ctx, intent); err != nil || !created {
		t.Fatalf("Begin created=%v err=%v", created, err)
	}

	// Same key, different args digest -> conflict, row untouched.
	changed := intent
	changed.RequestDigest = "digest-2"
	if _, created, err := fx.journal.Begin(ctx, changed); !errors.Is(err, operations.ErrIdempotencyConflict) || created {
		t.Fatalf("Begin conflict created=%v err=%v, want ErrIdempotencyConflict", created, err)
	}
	unchanged, found, err := fx.journal.Get(ctx, "alice", "op_fail")
	if err != nil || !found || unchanged.Status != operations.StatusIntent || unchanged.RequestDigest != "digest-1" {
		t.Fatalf("conflicting Begin mutated row: %+v found=%v err=%v", unchanged, found, err)
	}

	// A provider failure persists the real classified error result.
	biz := `{"status":"error","content":[],"error":{"class":"unavailable","message":"review service unavailable","retryable":true}}`
	errDoc := `{"class":"unavailable","message":"review service unavailable","retryable":true}`
	failed, err := fx.journal.Fail(ctx, "alice", "op_fail", intent.RequestDigest, biz, errDoc)
	if err != nil || failed.Status != operations.StatusFailed || failed.ResultJSON != biz || failed.ErrorJSON != errDoc {
		t.Fatalf("Fail entry=%+v err=%v", failed, err)
	}
	replay, created, err := fx.journal.Begin(ctx, intent)
	if err != nil || created || replay.Status != operations.StatusFailed || replay.ResultJSON != biz || replay.ErrorJSON != errDoc {
		t.Fatalf("Begin failed replay created=%v entry=%+v err=%v", created, replay, err)
	}

	// Another owner with the same idem_key is a separate row and never sees
	// alice's operation.
	otherIntent := journalIntent("bob", "op_fail")
	if _, created, err := fx.journal.Begin(ctx, otherIntent); err != nil || !created {
		t.Fatalf("bob Begin created=%v err=%v", created, err)
	}
	if _, found, err := fx.journal.Get(ctx, "bob", "missing"); err != nil || found {
		t.Fatalf("bob missing Get found=%v err=%v", found, err)
	}
	aliceRow, found, err := fx.journal.Get(ctx, "alice", "op_fail")
	if err != nil || !found || aliceRow.OwnerUserID != "alice" {
		t.Fatalf("alice row changed: %+v found=%v err=%v", aliceRow, found, err)
	}
	// Complete with another request digest is a conflict.
	if _, err := fx.journal.Complete(ctx, "bob", "op_fail", "wrong-digest", `{"status":"ok","content":[]}`); !errors.Is(err, operations.ErrIdempotencyConflict) {
		t.Fatalf("Complete wrong digest error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestSQLiteJournalTransactionRollbackRemovesIntentAndTerminalUpdate(t *testing.T) {
	fx := openSQLiteJournal(t)
	ctx := context.Background()
	wrapped, err := sqldb.Open(fx.db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}

	// A row inserted inside a failing transaction is rolled back.
	boom := errors.New("forced rollback")
	err = wrapped.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, `INSERT INTO agent_platform_operations
			(owner_user_id, idem_key, run_id, operation_id, tool_name, tool_version, request_digest, scope_json, status, result_json, error_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"rollback-owner", "op_rollback", "run-1", "batch:0", "critique.review.start", 1, "digest", `{"type":"asset","id":"a"}`, "intent", "", "", "2026-12-17T12:00:00.000000000Z", "2026-12-17T12:00:00.000000000Z"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Atomic error = %v, want forced rollback", err)
	}
	if n := countJournalRows(t, fx.db, "rollback-owner", "op_rollback"); n != 0 {
		t.Fatalf("rolled-back intent rows = %d, want 0", n)
	}

	// A terminal transition inside a failing transaction leaves the committed
	// intent unchanged.
	intent := journalIntent("alice", "op_tx")
	if _, created, err := fx.journal.Begin(ctx, intent); err != nil || !created {
		t.Fatalf("Begin created=%v err=%v", created, err)
	}
	err = wrapped.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, `UPDATE agent_platform_operations SET status = ?, result_json = ?, updated_at = ? WHERE owner_user_id = ? AND idem_key = ?`,
			operations.StatusSucceeded, `{"status":"ok","content":[]}`, "2026-12-17T12:00:01.000000000Z", "alice", "op_tx"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Atomic update error = %v, want forced rollback", err)
	}
	stored, found, err := fx.journal.Get(ctx, "alice", "op_tx")
	if err != nil || !found || stored.Status != operations.StatusIntent || stored.ResultJSON != "" {
		t.Fatalf("rolled-back terminal update leaked: %+v found=%v err=%v", stored, found, err)
	}
}

func TestSQLiteJournalConcurrentBeginSameKeyCreatesOnce(t *testing.T) {
	fx := openSQLiteJournal(t)
	ctx := context.Background()
	intent := journalIntent("alice", "op_race")
	const workers = 8
	var createdCount atomic.Int64
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entry, created, err := fx.journal.Begin(ctx, intent)
			if err != nil {
				errs <- err
				return
			}
			if created {
				createdCount.Add(1)
			}
			if entry.Status != operations.StatusIntent && entry.Status != operations.StatusSucceeded && entry.Status != operations.StatusFailed {
				errs <- fmt.Errorf("unexpected status %q", entry.Status)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Begin: %v", err)
	}
	if got := createdCount.Load(); got != 1 {
		t.Fatalf("created count = %d, want 1", got)
	}
	if n := countJournalRows(t, fx.db, "alice", "op_race"); n != 1 {
		t.Fatalf("rows after concurrent Begin = %d, want 1", n)
	}
}
