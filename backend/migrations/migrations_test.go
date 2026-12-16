package migrations

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func openSQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// modernc's :memory: database is per-connection; a single connection makes the
	// schema visible to every later query in the test.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func openSQLiteFile(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	// One connection per pool models one instance's single SQLite session and
	// keeps the file lock behaviour of two independent starters deterministic.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustAll(t *testing.T) []Migration {
	t.Helper()
	all, err := All()
	if err != nil {
		t.Fatalf("all: %v", err)
	}
	return all
}

// verifyLedgerVersions asserts the ledger holds exactly one row per embedded
// migration, in version order. Every expected version comes from All(), so a
// new 0000N_*.sql is covered without editing this helper.
func verifyLedgerVersions(t *testing.T, ctx context.Context, db *sql.DB, all []Migration) {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			t.Fatalf("scan ledger: %v", err)
		}
		got = append(got, version)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("ledger rows: %v", err)
	}
	if len(got) != len(all) {
		t.Fatalf("ledger versions = %v, want exactly one row for each of %d migrations", got, len(all))
	}
	for i, migration := range all {
		if got[i] != migration.Version {
			t.Fatalf("ledger[%d] = %q, want %q (ledger=%v)", i, got[i], migration.Version, got)
		}
	}
}

func TestSplitStatements(t *testing.T) {
	script := `-- comment; with a semicolon
CREATE TABLE a (id TEXT);
CREATE TABLE b (note TEXT DEFAULT 'semi;colon');
CREATE TABLE c (quote TEXT DEFAULT 'it''s; fine');
`
	got := SplitStatements(script)
	if len(got) != 3 {
		t.Fatalf("statements = %d: %#v", len(got), got)
	}
	if !strings.Contains(got[1], "semi;colon") {
		t.Fatalf("string literal was split: %q", got[1])
	}
	if !strings.Contains(got[2], "it''s; fine") {
		t.Fatalf("escaped quote was split: %q", got[2])
	}
}

func TestAll_IsOrderedAndUnique(t *testing.T) {
	all := mustAll(t)
	// The Slice 1 baseline keeps its names. Later waves append 00006+; nothing
	// below fixes the total count or the newest version.
	wantBaseline := []string{"audit", "policysettings", "identity", "assets", "billing"}
	if len(all) < len(wantBaseline) {
		t.Fatalf("migrations = %d, want at least the %d Slice 1 baseline files", len(all), len(wantBaseline))
	}
	seen := make(map[string]bool, len(all))
	for i, migration := range all {
		if seen[migration.Version] {
			t.Fatalf("duplicate version %q", migration.Version)
		}
		seen[migration.Version] = true
		if i > 0 && all[i-1].Version >= migration.Version {
			t.Fatalf("migrations out of order: %q before %q", all[i-1].Version, migration.Version)
		}
		if want := migration.Version + "_" + migration.Name + ".sql"; migration.File != want {
			t.Fatalf("migration file = %q, want %q", migration.File, want)
		}
		if len(SplitStatements(migration.SQL)) == 0 {
			t.Fatalf("migration %s has no statements", migration.File)
		}
	}
	for i, want := range wantBaseline {
		if all[i].Name != want {
			t.Fatalf("migration %d = %q, want %q", i, all[i].Name, want)
		}
	}
}

func TestApply_CreatesEveryTableOnSQLite(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	db := openSQLite(t)
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for _, table := range []string{
		"admin_audit_events", "system_settings",
		"users", "auth_sessions", "user_identities", "oauth_states", "verification_codes", "email_logs",
		"resources", "resource_deletion_jobs", "resource_offload_jobs", "upload_reservations",
		"chunk_upload_sessions", "user_storage_grants", "user_storage_states",
		"asset_folders", "assets", "asset_versions", "asset_representations",
		"credit_accounts", "credit_ledger_entries", "billing_orders", "redeem_batches", "redeem_codes",
		"model_pricings", "topup_products", "payment_provider_configs", "payment_orders",
		"payment_notifications", "payment_reconciliation_runs", "payment_reconciliation_items",
		"referral_profiles", "referral_bindings", "referral_commissions",
		"schema_migrations",
	} {
		var name string
		err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}
	verifyLedgerVersions(t, ctx, db, all)
	var version string
	if err := db.QueryRowContext(ctx, `SELECT version FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&version); err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if want := all[len(all)-1].Version; version != want {
		t.Fatalf("last version = %q, want %q (from All())", version, want)
	}
}

func TestApply_IsIdempotent(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	db := openSQLite(t)
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("second apply must be a no-op: %v", err)
	}
	verifyLedgerVersions(t, ctx, db, all)
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != len(all) {
		t.Fatalf("ledger rows = %d, want %d (one per migration in All())", count, len(all))
	}
}

func TestParseDialect_ConfigVocabulary(t *testing.T) {
	cases := []struct {
		in   string
		want sqlDialect
	}{
		{"postgres", dialectPostgres},
		{"PostgreSQL", dialectPostgres},
		{" pgx ", dialectPostgres},
		{"sqlite", dialectSQLite},
		{"SQLite3", dialectSQLite},
	}
	for _, tc := range cases {
		got, err := parseDialect(tc.in)
		if err != nil {
			t.Errorf("parseDialect(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseDialect(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "mysql", "oracle", "postgresql2"} {
		if _, err := parseDialect(bad); err == nil {
			t.Errorf("parseDialect(%q) succeeded, want an unsupported-dialect error", bad)
		}
	}
}

// The Postgres ledger INSERT used to be the literal `VALUES (?, ?, ?)`, which
// pgx rejects: every bound statement must use $1..$n. This pins the rebound SQL
// without needing a live Postgres server.
func TestLedgerInsert_RebindsPostgresPlaceholders(t *testing.T) {
	const wantPostgres = `INSERT INTO schema_migrations (version, name, applied_at) VALUES ($1, $2, $3)`
	pg := ledgerInsertSQL(dialectPostgres)
	if pg != wantPostgres {
		t.Fatalf("postgres ledger insert = %q, want %q", pg, wantPostgres)
	}
	if strings.Contains(pg, "?") {
		t.Fatalf("postgres ledger insert still carries '?': %s", pg)
	}
	for _, placeholder := range []string{"$1", "$2", "$3"} {
		if !strings.Contains(pg, placeholder) {
			t.Fatalf("postgres ledger insert is missing %s: %s", placeholder, pg)
		}
	}
	if got := strings.Count(pg, "$"); got != 3 {
		t.Fatalf("postgres ledger insert has %d placeholders, want 3: %s", got, pg)
	}

	sqlite := ledgerInsertSQL(dialectSQLite)
	if sqlite != ledgerInsertTemplate {
		t.Fatalf("sqlite ledger insert = %q, want the portable template %q", sqlite, ledgerInsertTemplate)
	}
	if strings.Contains(sqlite, "$1") || strings.Count(sqlite, "?") != 3 {
		t.Fatalf("sqlite ledger insert must keep three '?' placeholders: %s", sqlite)
	}
}

func TestRebind_OnlyPostgresRewritesPlaceholders(t *testing.T) {
	const statement = `SELECT ?, ? FROM t WHERE a = ?`
	if got, want := rebind(statement, dialectPostgres), `SELECT $1, $2 FROM t WHERE a = $3`; got != want {
		t.Fatalf("rebind postgres = %q, want %q", got, want)
	}
	if got := rebind(statement, dialectSQLite); got != statement {
		t.Fatalf("rebind sqlite = %q, want the statement unchanged", got)
	}
}

// A Postgres starter must take the transaction-scoped advisory lock before
// reading the ledger (the xact lock is only released on COMMIT/ROLLBACK), and
// must read at READ COMMITTED so the ledger read after the lock sees what the
// previous lock holder committed. SQLite must never emit the Postgres lock.
func TestApplyPlan_AdvisoryLockIsPostgresOnly(t *testing.T) {
	const wantLock = `SELECT pg_advisory_xact_lock(hashtext('bashart:schema_migrations'))`
	pg := planFor(dialectPostgres)
	if pg.advisoryLock != wantLock {
		t.Fatalf("postgres advisory lock = %q, want %q", pg.advisoryLock, wantLock)
	}
	if pg.isolation != sql.LevelReadCommitted {
		t.Fatalf("postgres isolation = %v, want READ COMMITTED so the post-lock ledger reread sees committed rows", pg.isolation)
	}

	sq := planFor(dialectSQLite)
	if sq.advisoryLock != "" {
		t.Fatalf("sqlite plan must not issue the postgres advisory lock: %q", sq.advisoryLock)
	}
	if sq.isolation != sql.LevelDefault {
		t.Fatalf("sqlite isolation = %v, want the driver default", sq.isolation)
	}
}

func TestApplyDialect_RejectsUnknownDialectWithoutTouchingDatabase(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	err := ApplyDialect(ctx, db, "mysql")
	if err == nil || !strings.Contains(err.Error(), "unsupported dialect") {
		t.Fatalf("ApplyDialect(mysql) error = %v, want unsupported dialect", err)
	}
	var name string
	if qerr := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='schema_migrations'`).Scan(&name); qerr == nil {
		t.Fatal("rejected dialect must not create schema_migrations")
	}
	if err := ApplyDialect(ctx, nil, "sqlite"); err == nil || !strings.Contains(err.Error(), "nil database") {
		t.Fatalf("ApplyDialect(nil db) error = %v, want nil database", err)
	}
}

func TestApplyDialect_AcceptsSQLiteAliases(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	for _, dialect := range []string{"sqlite", "sqlite3", "SQLite"} {
		db := openSQLite(t)
		if err := ApplyDialect(ctx, db, dialect); err != nil {
			t.Errorf("ApplyDialect(%q): %v", dialect, err)
			continue
		}
		verifyLedgerVersions(t, ctx, db, all)
	}
}

// TestApply_ConcurrentStartsIdempotent models two server instances starting
// against the same SQLite file. The runner serialises per-version transactions,
// retries SQLITE_BUSY, and treats a schema_migrations primary-key conflict as
// "the other starter applied it first". Both calls must succeed and the ledger
// must end with exactly one row per migration.
func TestApply_ConcurrentStartsIdempotent(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	cases := []struct {
		name string
		dsn  func(path string) string
	}{
		// No busy timeout: the loser of the write lock gets SQLITE_BUSY and
		// restarts from a fresh ledger read.
		{"default_dsn_busy_retry", func(path string) string { return path }},
		// With a busy timeout the loser waits for the winner's transaction, then
		// reaches its own ledger INSERT and hits the primary key.
		{"busy_timeout_dsn_ledger_conflict", func(path string) string {
			return "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A few fresh files give the race several chances to land on the
			// busy-retry and unique-conflict windows instead of passing by luck.
			for round := 0; round < 3; round++ {
				path := filepath.Join(t.TempDir(), "concurrent-starts.db")
				dsn := tc.dsn(path)
				first := openSQLiteFile(t, dsn)
				second := openSQLiteFile(t, dsn)
				start := make(chan struct{})
				errs := make([]error, 2)
				var wg sync.WaitGroup
				for i, db := range []*sql.DB{first, second} {
					wg.Add(1)
					go func(i int, db *sql.DB) {
						defer wg.Done()
						<-start
						errs[i] = ApplyDialect(ctx, db, "sqlite")
					}(i, db)
				}
				close(start)
				wg.Wait()

				for i, err := range errs {
					if err != nil {
						t.Fatalf("round %d: concurrent starter %d: %v", round, i, err)
					}
				}
				verifyLedgerVersions(t, ctx, first, all)
				// A later start (for example a rolling restart) must be a no-op as well.
				if err := ApplyDialect(ctx, second, "sqlite"); err != nil {
					t.Fatalf("round %d: apply after concurrent starts: %v", round, err)
				}
				verifyLedgerVersions(t, ctx, first, all)
			}
		})
	}
}

// TestApplySQLite_RetriesWhileAnotherWriterHoldsTheLock makes the SQLITE_BUSY
// branch deterministic: a separate connection holds the write lock while
// ApplyDialect starts, so the first pass must fail and a later pass (after the
// blocker commits) must succeed from a fresh ledger read.
func TestApplySQLite_RetriesWhileAnotherWriterHoldsTheLock(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	path := filepath.Join(t.TempDir(), "busy.db")

	blocker := openSQLiteFile(t, path)
	tx, err := blocker.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin blocker: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE blocker (id TEXT PRIMARY KEY)`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("take the sqlite write lock: %v", err)
	}
	release := make(chan struct{})
	released := make(chan error, 1)
	go func() {
		<-release
		released <- tx.Commit()
	}()

	db := openSQLiteFile(t, path)
	applyDone := make(chan error, 1)
	go func() {
		applyDone <- ApplyDialect(ctx, db, "sqlite")
	}()
	// Let ApplyDialect hit the held write lock and enter its retry backoff.
	time.Sleep(30 * time.Millisecond)
	close(release)
	if err := <-released; err != nil {
		t.Fatalf("release blocker: %v", err)
	}
	if err := <-applyDone; err != nil {
		t.Fatalf("apply while another writer held the lock: %v", err)
	}
	verifyLedgerVersions(t, ctx, db, all)
}

// TestApplySQLite_LedgerConflictIsTreatedAsApplied forces the exact race a
// second starter sees: it read the ledger before the first starter committed,
// then its own idempotent DDL runs and the ledger INSERT hits the primary key.
// The conflict must be recognised, the ledger re-read, and the version treated
// as applied rather than returned as an error.
func TestApplySQLite_LedgerConflictIsTreatedAsApplied(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	db := openSQLiteFile(t, filepath.Join(t.TempDir(), "conflict.db"))
	migration := all[0]

	if _, err := db.ExecContext(ctx, createLedgerSQL); err != nil {
		t.Fatalf("create ledger: %v", err)
	}
	if _, err := db.ExecContext(ctx, ledgerInsertSQL(dialectSQLite),
		migration.Version, migration.Name, "2026-12-15T00:00:00Z"); err != nil {
		t.Fatalf("seed already-applied row: %v", err)
	}

	conflict, err := applySQLiteMigration(ctx, db, migration)
	if err != nil {
		t.Fatalf("ledger conflict must be treated as applied, got error: %v", err)
	}
	if !conflict {
		t.Fatal("applySQLiteMigration did not report the schema_migrations conflict")
	}
	var rows int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, migration.Version).Scan(&rows); err != nil {
		t.Fatalf("count ledger rows: %v", err)
	}
	if rows != 1 {
		t.Fatalf("ledger rows for %s = %d, want 1", migration.Version, rows)
	}
}

func TestSQLiteErrorClassification(t *testing.T) {
	ledgerConflict := errors.New("migrations: ledger insert 00001_audit.sql: constraint failed: UNIQUE constraint failed: schema_migrations.version (1555)")
	if !isSQLiteLedgerConflict(ledgerConflict) {
		t.Fatal("schema_migrations.version conflict was not recognised")
	}
	if isSQLiteLedgerConflict(errors.New("constraint failed: UNIQUE constraint failed: users.email (2067)")) {
		t.Fatal("an unrelated unique constraint must not be swallowed as a ledger conflict")
	}
	if isSQLiteRetryable(ledgerConflict) {
		t.Fatal("a ledger conflict is resolved by re-reading the ledger, not by a blind retry")
	}
	duplicateColumn := errors.New("migrations: 00006_billing.sql: SQL logic error: duplicate column name: billing_mode (1)")
	if !isSQLiteDuplicateColumn(duplicateColumn) {
		t.Fatal("the ADD COLUMN concurrent-starter loser was not recognised")
	}
	if isSQLiteDuplicateColumn(errors.New("no such column: billing_mode")) {
		t.Fatal("an unrelated schema error was classified as a duplicate column")
	}
	cases := []struct {
		err  error
		want bool
	}{
		{errors.New("migrations: 00001_audit.sql: database is locked (5) (SQLITE_BUSY)"), true},
		{errors.New("migrations: create ledger: database table is locked (6) (SQLITE_LOCKED)"), true},
		{errors.New("migrations: 00001_audit.sql: near \"CREATE\": syntax error"), false},
	}
	for _, tc := range cases {
		if got := isSQLiteRetryable(tc.err); got != tc.want {
			t.Errorf("isSQLiteRetryable(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

// TestApplySQLite_DuplicateColumnIsBenignOnlyWhenLedgerRecordsIt models the
// busy-timeout loser of two concurrent starters on the additive 00006
// migration: it wakes after the winner committed and re-runs ADD COLUMN, which
// raises "duplicate column name". The error is only benign while the ledger
// records that version; removing the ledger row must make it loud again.
func TestApplySQLite_DuplicateColumnIsBenignOnlyWhenLedgerRecordsIt(t *testing.T) {
	ctx := context.Background()
	db := openSQLiteFile(t, filepath.Join(t.TempDir(), "duplicate-column.db"))
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("apply: %v", err)
	}
	all := mustAll(t)
	var billing Migration
	for _, migration := range all {
		if migration.Version == "00006" {
			billing = migration
		}
	}
	if billing.File == "" {
		t.Fatal("00006_billing.sql is not embedded in All()")
	}

	// With the ledger row present this is the expected concurrent-starter loser.
	conflict, err := applySQLiteMigration(ctx, db, billing)
	if err != nil || !conflict {
		t.Fatalf("duplicate column with recorded ledger: conflict=%v err=%v; want conflict=true, nil", conflict, err)
	}
	// Without the ledger proof the same duplicate-column error must stay loud.
	if _, err := db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = ?`, billing.Version); err != nil {
		t.Fatalf("remove ledger proof: %v", err)
	}
	if conflict, err := applySQLiteMigration(ctx, db, billing); err == nil {
		t.Fatalf("duplicate column without a ledger row was swallowed (conflict=%v)", conflict)
	}
}

// TestSQLiteDuplicateColumnRaceOnlyAppliesToAdditiveAlter narrows the race
// handling to migrations that actually add columns; a duplicate-column error
// from any other statement stays a plain error.
func TestSQLiteDuplicateColumnRaceOnlyAppliesToAdditiveAlter(t *testing.T) {
	if !isAdditiveAlter(Migration{SQL: "ALTER TABLE billing_orders ADD COLUMN billing_mode TEXT NOT NULL DEFAULT 'token';"}) {
		t.Fatal("the additive ALTER migration was not recognised")
	}
	if isAdditiveAlter(Migration{SQL: "CREATE TABLE x (id TEXT PRIMARY KEY);"}) {
		t.Fatal("a non-ALTER migration was treated as additive ALTER")
	}
}

// TestUniqueIndexesIgnoreEmptyValues pins the P0 fix: a partial unique index must
// let many rows carry "" while still rejecting real duplicates. This is exactly
// the old-schema bug (a second user without an email used to collide).
func TestUniqueIndexesIgnoreEmptyValues(t *testing.T) {
	ctx := context.Background()
	db := openSQLite(t)
	if err := Apply(ctx, db); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for i, id := range []string{"u1", "u2"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO users (id, username, email, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			id, "", "", "2026-12-14T00:00:00Z", "2026-12-14T00:00:00Z"); err != nil {
			t.Fatalf("empty email insert %d must succeed: %v", i, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO users (id, username, email, created_at, updated_at) VALUES ('u3','', 'dup@example.com','2026-12-14T00:00:00Z','2026-12-14T00:00:00Z')`); err != nil {
		t.Fatalf("first real email: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO users (id, username, email, created_at, updated_at) VALUES ('u4','', 'dup@example.com','2026-12-14T00:00:00Z','2026-12-14T00:00:00Z')`); err == nil {
		t.Fatal("duplicate real email was accepted")
	}

	for i, id := range []string{"r1", "r2"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO resources (id, user_id, upload_key, created_at, updated_at) VALUES (?, 'u1', '', 'now', 'now')`, id); err != nil {
			t.Fatalf("empty upload_key insert %d must succeed: %v", i, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO resources (id, user_id, upload_key, created_at, updated_at) VALUES ('r3','u1','k1','now','now')`); err != nil {
		t.Fatalf("first real upload key: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO resources (id, user_id, upload_key, created_at, updated_at) VALUES ('r4','u1','k1','now','now')`); err == nil {
		t.Fatal("duplicate upload key was accepted")
	}

	for i, id := range []string{"l1", "l2"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO credit_ledger_entries (id, user_id, entry_type, amount_microcredits, available_after, reserved_after, reference_key, created_at)
			 VALUES (?, 'u1', 'admin_grant', 1, 1, 0, '', 'now')`, id); err != nil {
			t.Fatalf("empty reference_key insert %d must succeed: %v", i, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO credit_ledger_entries (id, user_id, entry_type, amount_microcredits, available_after, reserved_after, reference_key, created_at)
		 VALUES ('l3','u1','admin_grant',1,1,0,'ref-1','now')`); err != nil {
		t.Fatalf("first reference key: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO credit_ledger_entries (id, user_id, entry_type, amount_microcredits, available_after, reserved_after, reference_key, created_at)
		 VALUES ('l4','u1','admin_grant',1,1,0,'ref-1','now')`); err == nil {
		t.Fatal("duplicate reference key was accepted")
	}
}
