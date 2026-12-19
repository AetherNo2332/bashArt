//go:build pg_live

package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway/operations"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type pgJournalFixture struct {
	journal *operations.T
	db      *sql.DB
	clock   *time.Time
}

func openPGJournal(t *testing.T) *pgJournalFixture {
	t.Helper()
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations second time: %v", err)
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
	if err := db.QueryRowContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema='public' AND table_name='agent_platform_operations'`).Scan(&table); err != nil {
		t.Fatalf("agent_platform_operations table missing: %v", err)
	}
	now := time.Date(2026, 12, 17, 12, 30, 0, 0, time.UTC)
	clock := &now
	wrapped, err := sqldb.Open(db, "postgres")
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
	return &pgJournalFixture{journal: journal, db: db, clock: clock}
}

func pgJournalIntent(owner, key string) operations.Intent {
	return operations.Intent{
		OwnerUserID: owner, IdemKey: key, RunID: "pg-run-1", OperationID: "pg-batch:0",
		ToolName: "critique.review.start", ToolVersion: 1, RequestDigest: "pg-digest-1",
		ScopeJSON: `{"type":"asset","id":"pg-asset-1"}`,
	}
}

func countPGJournalRows(t *testing.T, db *sql.DB, owner, key string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM agent_platform_operations WHERE owner_user_id = $1 AND idem_key = $2`, owner, key).Scan(&n); err != nil {
		t.Fatalf("count journal row: %v", err)
	}
	return n
}

func TestPG_Live_AgentGatewayJournalIntentSuccessAndReplay(t *testing.T) {
	fx := openPGJournal(t)
	ctx := context.Background()
	intent := pgJournalIntent("pg-alice", "pg-op-ok")
	entry, created, err := fx.journal.Begin(ctx, intent)
	if err != nil || !created || entry.Status != operations.StatusIntent {
		t.Fatalf("Begin created=%v entry=%+v err=%v", created, entry, err)
	}
	again, created, err := fx.journal.Begin(ctx, intent)
	if err != nil || created || again.Status != operations.StatusIntent {
		t.Fatalf("Begin replay created=%v entry=%+v err=%v", created, again, err)
	}
	result := `{"status":"ok","content":[{"kind":"json","text":"{\"review_id\":\"pg-rev-1\"}"}]}`
	done, err := fx.journal.Complete(ctx, "pg-alice", "pg-op-ok", intent.RequestDigest, result)
	if err != nil || done.Status != operations.StatusSucceeded || done.ResultJSON != result {
		t.Fatalf("Complete entry=%+v err=%v", done, err)
	}
	replay, created, err := fx.journal.Begin(ctx, intent)
	if err != nil || created || replay.Status != operations.StatusSucceeded || replay.ResultJSON != result {
		t.Fatalf("Begin terminal replay created=%v entry=%+v err=%v", created, replay, err)
	}
	if n := countPGJournalRows(t, fx.db, "pg-alice", "pg-op-ok"); n != 1 {
		t.Fatalf("rows after replay = %d, want 1", n)
	}
}

func TestPG_Live_AgentGatewayJournalConflictFailedAndOwnerIsolation(t *testing.T) {
	fx := openPGJournal(t)
	ctx := context.Background()
	intent := pgJournalIntent("pg-alice", "pg-op-fail")
	if _, created, err := fx.journal.Begin(ctx, intent); err != nil || !created {
		t.Fatalf("Begin created=%v err=%v", created, err)
	}
	changed := intent
	changed.RequestDigest = "pg-digest-2"
	if _, created, err := fx.journal.Begin(ctx, changed); !errors.Is(err, operations.ErrIdempotencyConflict) || created {
		t.Fatalf("Begin conflict created=%v err=%v, want ErrIdempotencyConflict", created, err)
	}
	biz := `{"status":"error","content":[],"error":{"class":"unavailable","message":"review service unavailable","retryable":true}}`
	errDoc := `{"class":"unavailable","message":"review service unavailable","retryable":true}`
	failed, err := fx.journal.Fail(ctx, "pg-alice", "pg-op-fail", intent.RequestDigest, biz, errDoc)
	if err != nil || failed.Status != operations.StatusFailed || failed.ResultJSON != biz || failed.ErrorJSON != errDoc {
		t.Fatalf("Fail entry=%+v err=%v", failed, err)
	}
	if _, found, err := fx.journal.Get(ctx, "pg-bob", "pg-op-fail"); err != nil || found {
		t.Fatalf("cross-owner Get found=%v err=%v, want not found", found, err)
	}
	other := pgJournalIntent("pg-bob", "pg-op-fail")
	if _, created, err := fx.journal.Begin(ctx, other); err != nil || !created {
		t.Fatalf("other owner Begin created=%v err=%v", created, err)
	}
	if _, err := fx.journal.Complete(ctx, "pg-bob", "pg-op-fail", "wrong-digest", `{"status":"ok","content":[]}`); !errors.Is(err, operations.ErrIdempotencyConflict) {
		t.Fatalf("wrong digest Complete error = %v", err)
	}
}

func TestPG_Live_AgentGatewayJournalTransactionRollback(t *testing.T) {
	fx := openPGJournal(t)
	ctx := context.Background()
	wrapped, err := sqldb.Open(fx.db, "postgres")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}
	boom := errors.New("forced rollback")
	err = wrapped.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, `INSERT INTO agent_platform_operations
			(owner_user_id, idem_key, run_id, operation_id, tool_name, tool_version, request_digest, scope_json, status, result_json, error_json, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			"pg-rollback", "pg-op-tx", "pg-run-1", "pg-batch:0", "critique.review.start", 1, "pg-digest", `{"type":"asset","id":"a"}`, "intent", "", "", "2026-12-17T12:30:00.000000000Z", "2026-12-17T12:30:00.000000000Z"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Atomic insert error = %v, want forced rollback", err)
	}
	if n := countPGJournalRows(t, fx.db, "pg-rollback", "pg-op-tx"); n != 0 {
		t.Fatalf("rolled-back rows = %d, want 0", n)
	}

	intent := pgJournalIntent("pg-alice", "pg-op-term")
	if _, created, err := fx.journal.Begin(ctx, intent); err != nil || !created {
		t.Fatalf("Begin created=%v err=%v", created, err)
	}
	err = wrapped.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, `UPDATE agent_platform_operations SET status = $1, result_json = $2, updated_at = $3 WHERE owner_user_id = $4 AND idem_key = $5`,
			operations.StatusSucceeded, `{"status":"ok","content":[]}`, "2026-12-17T12:30:01.000000000Z", "pg-alice", "pg-op-term"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Atomic update error = %v, want forced rollback", err)
	}
	stored, found, err := fx.journal.Get(ctx, "pg-alice", "pg-op-term")
	if err != nil || !found || stored.Status != operations.StatusIntent || stored.ResultJSON != "" {
		t.Fatalf("rolled-back terminal update leaked: %+v found=%v err=%v", stored, found, err)
	}
}

func TestPG_Live_AgentGatewayJournalConcurrentBeginSameKeyCreatesOnce(t *testing.T) {
	fx := openPGJournal(t)
	ctx := context.Background()
	intent := pgJournalIntent("pg-race", "pg-op-race")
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
			if entry.Status != operations.StatusIntent {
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
	if n := countPGJournalRows(t, fx.db, "pg-race", "pg-op-race"); n != 1 {
		t.Fatalf("rows after concurrent Begin = %d, want 1", n)
	}
}
