//go:build pg_live

package store

// PostgreSQL live smoke for the rescue eligibility read and the owner-scoped
// checkpoint write. The SQLite suite is the normal gate; this file only runs
// under the pg_live build tag so SQLite-only runs never skip silently.
//
// Run:
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/task/store -run '^TestPG_Live_Rescue$' -count=1 -v

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/task/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func TestPG_Live_Rescue(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	handle, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	seq := 0
	s, err := New(Deps{DB: handle, Now: func() time.Time { return now }, NewID: func() (string, error) {
		seq++
		return "idem-" + itoa(seq), nil
	}})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	draft := sqliteDraft("task-1", "order-1", now, "a cat")
	if err := insertSubmitted(ctx, s, draft); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, _, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", now, time.Minute); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := s.FinishTask(ctx, "task-1", "worker-1", 2, api.Completion{
		Status:                  "failed",
		Error:                   "result persistence failed",
		ProviderSucceeded:       true,
		ResultPersistenceFailed: true,
		Resources:               []api.TaskResource{{ID: "asset-1", Kind: "image", Role: "output"}},
	}, now); err != nil {
		t.Fatalf("finish: %v", err)
	}

	facts, found, err := s.LoadRescueFacts(ctx, "user-1", "task-1")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if !facts.ProviderSucceeded || !facts.ResultPersistFailed || len(facts.Resources) != 1 {
		t.Fatalf("facts = %+v", facts)
	}

	checkpoint := `{"manual_attempts":1,"last_manual_at":"2026-12-28T12:00:00Z"}`
	if err := s.SaveRescueCheckpoint(ctx, "user-1", "task-1", checkpoint, now); err != nil {
		t.Fatalf("save checkpoint: %v", err)
	}
	facts, found, err = s.LoadRescueFacts(ctx, "user-1", "task-1")
	if err != nil || !found || facts.CheckpointJSON != checkpoint {
		t.Fatalf("checkpoint facts=%+v found=%v err=%v", facts, found, err)
	}
	if err := s.SaveRescueCheckpoint(ctx, "user-2", "task-1", checkpoint, now); err != api.ErrNotFound {
		t.Fatalf("foreign save err = %v, want ErrNotFound", err)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
