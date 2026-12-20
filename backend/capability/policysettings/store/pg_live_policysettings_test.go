//go:build pg_live

package store_test

// PostgreSQL live tests for policysettings revision CAS and the audit hook. They
// run against a real PostgreSQL 17 database with the production migration runner
// and the production store; SQLite cannot prove the conditional-UPDATE race.
//
// Run (dedicated test database; the test resets the public schema):
//
//	BASHART_TEST_PG_DSN=postgres://postgres:postgres@127.0.0.1:5432/bashart_slice1_test?sslmode=disable \
//	  go test -tags pg_live ./capability/policysettings/store -run '^TestPG_Live_' -count=1 -v

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/capability/policysettings"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
	policystore "bashart/backend/capability/policysettings/store"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

func pgPolicyDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	return dsn
}

func pgPolicyCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

// openPGPolicy resets the schema, applies the migrations twice (idempotence) and
// builds a real store plus Module over PostgreSQL. The audit recorder is the
// in-memory contract double; failing it proves the real store rolls the write
// back when the callback fails.
func openPGPolicy(t *testing.T) (*policystore.S, *policysettings.Module, *contracttest.Memory, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("pgx", pgPolicyDSN(t))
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
		t.Fatalf("list migrations: %v", err)
	}
	if got := pgPolicyCount(t, db, `SELECT COUNT(*) FROM schema_migrations`); got != len(all) {
		t.Fatalf("schema_migrations rows = %d, want %d", got, len(all))
	}
	if got := pgPolicyCount(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_name = 'system_settings' AND column_name = 'revision'`); got != 1 {
		t.Fatalf("system_settings.revision column present = %d, want 1", got)
	}
	wrapped, err := sqldb.Open(db, "postgres")
	if err != nil {
		t.Fatalf("sqldb.Open: %v", err)
	}
	st, err := policystore.New(policystore.Deps{DB: wrapped})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	memory := contracttest.NewMemory()
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	memory.Now = func() time.Time { return now }
	deps := memory.Deps()
	deps.Values = st
	deps.Audit = memory.Audit
	module, err := policysettings.New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	return st, module, memory, db
}

// TestPG_Live_PolicysettingsRevisionCAS: eight writers read revision 1 and race
// one conditional UPDATE on PostgreSQL; exactly one wins (revision → 2), every
// loser gets ErrRevisionConflict and writes neither a value nor an audit row.
func TestPG_Live_PolicysettingsRevisionCAS(t *testing.T) {
	ctx := context.Background()
	_, module, memory, db := openPGPolicy(t)
	key := api.KeyAllowUserS3

	created, err := module.Set(ctx, "admin-1", key, json.RawMessage(`false`), 0)
	if err != nil || created.Revision != 1 {
		t.Fatalf("create: setting=%+v err=%v", created, err)
	}

	const writers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]error, writers)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			_, err := module.Set(ctx, fmt.Sprintf("admin-%d", worker), key, json.RawMessage(`true`), 1)
			results[worker] = err
		}(w)
	}
	close(start)
	wg.Wait()

	successes, conflicts := 0, 0
	for _, err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, api.ErrRevisionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if successes != 1 || conflicts != writers-1 {
		t.Fatalf("successes=%d conflicts=%d, want 1 and %d", successes, conflicts, writers-1)
	}
	got, ok, err := module.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if got.Revision != 2 || string(got.Value) != `true` {
		t.Fatalf("final row = %+v, want revision 2 with true", got)
	}
	if entries := memory.Audit.Entries(); len(entries) != 2 {
		t.Fatalf("audit entries = %d, want 2 (one create + one winning update)", len(entries))
	}
	if rows := pgPolicyCount(t, db, `SELECT COUNT(*) FROM system_settings WHERE key = $1 AND revision = 2`, key); rows != 1 {
		t.Fatalf("rows at revision 2 = %d, want 1", rows)
	}
}

// TestPG_Live_PolicysettingsSetAuditRollback: when the audit callback fails the
// PostgreSQL transaction rolls the value write back — both for a create and for
// an update — and the same write succeeds again once the recorder is healthy.
func TestPG_Live_PolicysettingsSetAuditRollback(t *testing.T) {
	ctx := context.Background()
	_, module, memory, db := openPGPolicy(t)

	memory.Audit.FailNext = errors.New("audit store down")
	if _, err := module.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("create with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	if n := pgPolicyCount(t, db, `SELECT COUNT(*) FROM system_settings WHERE key = $1`, api.KeyAllowUserS3); n != 0 {
		t.Fatalf("failed-audit create left %d rows", n)
	}

	if _, err := module.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("create after audit recovered: %v", err)
	}
	memory.Audit.FailNext = errors.New("audit store down")
	if _, err := module.Set(ctx, "admin-2", api.KeyAllowUserS3, json.RawMessage(`false`), 1); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("update with failing audit: err = %v, want ErrStoreUnavailable", err)
	}
	got, ok, err := module.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if string(got.Value) != `true` || got.UpdatedBy != "admin-1" || got.Revision != 1 {
		t.Fatalf("rolled-back update leaked: %+v", got)
	}
	if entries := memory.Audit.Entries(); len(entries) != 1 {
		t.Fatalf("audit entries = %d, want only the one successful write", len(entries))
	}
	if _, err := module.Set(ctx, "admin-2", api.KeyAllowUserS3, json.RawMessage(`false`), 1); err != nil {
		t.Fatalf("update after audit recovered: %v", err)
	}
	got, _, _ = module.Get(ctx, api.KeyAllowUserS3)
	if string(got.Value) != `false` || got.Revision != 2 {
		t.Fatalf("final row = %+v", got)
	}
}

// TestPG_Live_PolicysettingsSeedDefaults: the five switch defaults insert on
// PostgreSQL, a second run inserts nothing, storage.* stays absent and no audit
// row is written by StoreDefaults.
func TestPG_Live_PolicysettingsSeedDefaults(t *testing.T) {
	ctx := context.Background()
	_, module, memory, db := openPGPolicy(t)

	inserted, err := module.SeedDefaults(ctx)
	if err != nil {
		t.Fatalf("seed defaults: %v", err)
	}
	if inserted != 14 {
		t.Fatalf("inserted = %d, want 14", inserted)
	}
	if n := pgPolicyCount(t, db, `SELECT COUNT(*) FROM system_settings`); n != 14 {
		t.Fatalf("system_settings rows = %d, want 14", n)
	}
	if n := pgPolicyCount(t, db, `SELECT COUNT(*) FROM system_settings WHERE key = 'storage.system' OR key LIKE 'storage.setting.%'`); n != 0 {
		t.Fatalf("storage keys seeded = %d, want 0", n)
	}
	again, err := module.SeedDefaults(ctx)
	if err != nil || again != 0 {
		t.Fatalf("second seed: inserted=%d err=%v, want 0", again, err)
	}
	if entries := memory.Audit.Entries(); len(entries) != 0 {
		t.Fatalf("seed wrote %d audit entries, want 0", len(entries))
	}
}
