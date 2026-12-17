//go:build pg_live

package store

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

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/foundation/tx"
	"bashart/backend/migrations"
)

func pgAgentDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	return dsn
}

func openPGAgentStore(t *testing.T) (*S, *sql.DB, time.Time) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("pgx", pgAgentDSN(t))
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
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='public' AND table_name LIKE 'agent_%'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 12 {
		t.Fatalf("agent tables = %d, want 12", tables)
	}
	now := time.Date(2026, 12, 17, 2, 30, 0, 0, time.UTC)
	var seq atomic.Int64
	s, err := New(Deps{
		DB: WrapSQL(db), Dialect: Postgres,
		Now: func() time.Time { return now },
		NewID: func() (string, error) {
			return fmt.Sprintf("pg_%04d", seq.Add(1)), nil
		},
		OwnerGate:    newTestOwnerGate(),
		RunOccupancy: newTestRunOccupancy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, now
}

func TestPG_Live_AgentSendFirstAndQueueCAS(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()
	in := firstSend("alice", "pg-idem-1", "pg-fp-1")
	out, err := s.SendFirst(ctx, in)
	if err != nil {
		t.Fatalf("SendFirst: %v", err)
	}
	if out.Revision != 1 || out.Replayed {
		t.Fatalf("first output = %+v", out)
	}
	replay, err := s.SendFirst(ctx, in)
	if err != nil || !replay.Replayed || replay.SessionID != out.SessionID || replay.MessageID != out.MessageID {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	var sessions, messages, runs int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_sessions`).Scan(&sessions)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_messages`).Scan(&messages)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_runs`).Scan(&runs)
	if sessions != 1 || messages != 1 || runs != 0 {
		t.Fatalf("counts sessions=%d messages=%d runs=%d", sessions, messages, runs)
	}

	// Real transaction rollback: rows inserted inside a failing unit vanish.
	rollbackErr := errors.New("forced rollback")
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_sessions
 (id, user_id, scope_type, scope_id, definition_id, definition_version, title, status, created_at, updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?)`), "rolled_back", "alice", "canvas", "c1", "def_canvas", 1, "x", "active", "2026-12-17T02:30:00Z", "2026-12-17T02:30:00Z"); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_session_queues (session_id, user_id, paused, revision, active_run_id, updated_at)
 VALUES (?,?,?,?,?,?)`), "rolled_back", "alice", 0, 0, "", "2026-12-17T02:30:00Z"); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("rollback error: %v", err)
	}
	var rolled int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_sessions WHERE id='rolled_back'`).Scan(&rolled)
	if rolled != 0 {
		t.Fatal("failed transaction left a session row behind")
	}
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_session_queues WHERE session_id='rolled_back'`).Scan(&rolled)
	if rolled != 0 {
		t.Fatal("failed transaction left a queue row behind")
	}

	// Concurrent pause/resume CAS on the same revision: exactly one wins.
	trueVal := true
	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount, conflictCount atomic.Int32
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := s.UpdateQueue(ctx, "alice", out.SessionID, 1, &trueVal, "")
			switch {
			case err == nil:
				okCount.Add(1)
			case errors.Is(err, ErrConflict):
				conflictCount.Add(1)
			default:
				t.Errorf("unexpected update error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if okCount.Load() != 1 || conflictCount.Load() != 1 {
		t.Fatalf("concurrent revision CAS: ok=%d conflict=%d", okCount.Load(), conflictCount.Load())
	}
	q, _, err := s.GetQueue(ctx, "alice", out.SessionID)
	if err != nil || q.Revision != 2 || !q.Paused {
		t.Fatalf("queue after CAS: %+v %v", q, err)
	}
}

func TestPG_Live_AgentSendFirstConcurrentDuplicateReturnsSameResult(t *testing.T) {
	s, db, _ := openPGAgentStore(t)
	ctx := context.Background()
	in := firstSend("alice", "pg-race-key", "pg-race-fp")
	const n = 2
	outs := make([]SendOutput, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			outs[i], errs[i] = s.SendFirst(ctx, in)
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d SendFirst: %v", i, err)
		}
	}
	if outs[0].SessionID != outs[1].SessionID || outs[0].MessageID != outs[1].MessageID || outs[0].Revision != outs[1].Revision {
		t.Fatalf("concurrent duplicates returned different results: %+v vs %+v", outs[0], outs[1])
	}
	var messages, requests int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_messages`).Scan(&messages)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_send_requests`).Scan(&requests)
	if messages != 1 || requests != 1 {
		t.Fatalf("concurrent duplicate wrote messages=%d requests=%d, want 1/1", messages, requests)
	}
}
