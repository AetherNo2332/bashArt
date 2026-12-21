// Package migrations embeds the schema DDL of Slice 1 and applies it
// idempotently.
//
// The same files are the single source of truth for production and for tests:
// every store test opens a real SQLite database and calls Apply, so a syntax or
// index mistake in 00001..00005 fails `go test` instead of production.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
)

//go:embed *.sql
var embedded embed.FS

// Migration is one numbered SQL file.
type Migration struct {
	Version string // "00001"
	Name    string // "audit"
	File    string // "00001_audit.sql"
	SQL     string
}

// All returns the migrations in ascending version order.
func All() ([]Migration, error) {
	entries, err := embedded.ReadDir(".")
	if err != nil {
		return nil, fmt.Errorf("migrations: read embedded dir: %w", err)
	}
	var out []Migration
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, name, ok := split(entry.Name())
		if !ok {
			return nil, fmt.Errorf("migrations: %q must be named NNNNN_<capability>.sql", entry.Name())
		}
		body, err := embedded.ReadFile(entry.Name())
		if err != nil {
			return nil, fmt.Errorf("migrations: read %s: %w", entry.Name(), err)
		}
		out = append(out, Migration{Version: version, Name: name, File: entry.Name(), SQL: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	if len(out) == 0 {
		return nil, fmt.Errorf("migrations: no .sql files embedded")
	}
	for i := 1; i < len(out); i++ {
		if out[i-1].Version == out[i].Version {
			return nil, fmt.Errorf("migrations: duplicate version %s", out[i].Version)
		}
	}
	return out, nil
}

func split(name string) (version, capability string, ok bool) {
	base := strings.TrimSuffix(name, ".sql")
	idx := strings.IndexByte(base, '_')
	if idx <= 0 || idx == len(base)-1 {
		return "", "", false
	}
	version, capability = base[:idx], base[idx+1:]
	if len(version) != 5 {
		return "", "", false
	}
	if _, err := strconv.Atoi(version); err != nil {
		return "", "", false
	}
	return version, capability, true
}

// sqlDialect is the two-dialect vocabulary of the runner. The server passes
// cfg.Database.Driver ("postgres" or "sqlite", plus the driver aliases
// infra.OpenDatabase accepts); Apply pins sqlite for the store tests.
type sqlDialect int

const (
	dialectSQLite sqlDialect = iota
	dialectPostgres
)

const (
	createLedgerSQL = `CREATE TABLE IF NOT EXISTS schema_migrations (
  version    TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  applied_at TEXT NOT NULL
)`

	// ledgerInsertTemplate is written with portable `?` placeholders and rebound
	// per dialect. On Postgres it becomes VALUES ($1, $2, $3); pgx rejects `?`
	// bind markers outright.
	ledgerInsertTemplate = `INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`

	// advisoryLockSQL serialises concurrent Postgres starters. pg_advisory_xact_lock
	// is released only at COMMIT/ROLLBACK, so it is taken inside the same
	// transaction that re-reads the ledger and runs the pending migrations.
	advisoryLockSQL = `SELECT pg_advisory_xact_lock(hashtext('bashart:schema_migrations'))`

	// SQLite has no advisory locks. A second starter either gets SQLITE_BUSY
	// while the first holds the write lock (retried with backoff), or reaches its
	// ledger INSERT after the first committed and hits the schema_migrations
	// primary key (handled by re-reading the ledger and treating it as applied).
	sqliteMaxAttempts    = 100
	sqliteRetryBaseDelay = 2 * time.Millisecond
	sqliteRetryMaxDelay  = 50 * time.Millisecond
)

// parseDialect accepts the configuration vocabulary (postgres, sqlite) and the
// driver names infra.OpenDatabase normalises to pgx/sqlite.
func parseDialect(raw string) (sqlDialect, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "postgres", "postgresql", "pgx":
		return dialectPostgres, nil
	case "sqlite", "sqlite3":
		return dialectSQLite, nil
	default:
		return 0, fmt.Errorf("migrations: unsupported dialect %q (want postgres or sqlite)", raw)
	}
}

// ledgerInsertSQL rebinds the one argument-bearing migration statement through
// the shared pure SQL text rule. The embedded DDL stays literal and is executed
// verbatim.
func ledgerInsertSQL(d sqlDialect) string {
	if d == dialectPostgres {
		return sqltext.Rebind(ledgerInsertTemplate, string(sqltext.Postgres))
	}
	return sqltext.Rebind(ledgerInsertTemplate, string(sqltext.SQLite))
}

// applyPlan is the dialect decision in one value, so tests can pin the
// Postgres-only advisory lock and isolation choice without a live server.
type applyPlan struct {
	advisoryLock string
	isolation    sql.IsolationLevel
}

func planFor(d sqlDialect) applyPlan {
	if d == dialectPostgres {
		// READ COMMITTED: the first statement takes the advisory lock and may
		// block; the following ledger read must see what the previous lock
		// holder committed. REPEATABLE READ would freeze the snapshot too early.
		return applyPlan{advisoryLock: advisoryLockSQL, isolation: sql.LevelReadCommitted}
	}
	return applyPlan{}
}

// Apply executes every pending migration against SQLite. It is the convenience
// entry point for tests; the server calls ApplyDialect with cfg.Database.Driver.
func Apply(ctx context.Context, db *sql.DB) error {
	return ApplyDialect(ctx, db, "sqlite")
}

// ApplyDialect executes every pending migration inside the ledger table
// schema_migrations. Re-running is a no-op for already-applied versions, and the
// DDL itself is also written with IF NOT EXISTS so a partial failure is safe to
// retry. The two dialects serialise concurrent starts differently:
//
//   - Postgres: one transaction takes pg_advisory_xact_lock(hashtext(...)),
//     creates the ledger if needed, re-reads the ledger and applies the pending
//     migrations, then commits (which releases the lock). A second instance
//     blocks on the lock, then re-reads the ledger at READ COMMITTED and skips
//     what the first one applied. Postgres DDL is transactional, so a failure
//     rolls the whole batch back.
//   - SQLite: there are no advisory locks. Each pending migration is its own
//     transaction. A schema_migrations primary-key conflict means another
//     starter recorded that version first: the ledger is re-read and the version
//     is treated as applied. SQLITE_BUSY/SQLITE_LOCKED errors from a competing
//     writer restart from a fresh ledger read with bounded backoff.
func ApplyDialect(ctx context.Context, db *sql.DB, dialect string) error {
	if db == nil {
		return fmt.Errorf("migrations: nil database")
	}
	d, err := parseDialect(dialect)
	if err != nil {
		return err
	}
	if d == dialectPostgres {
		return applyPostgres(ctx, db)
	}
	return applySQLite(ctx, db)
}

func applyPostgres(ctx context.Context, db *sql.DB) error {
	plan := planFor(dialectPostgres)
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: plan.isolation})
	if err != nil {
		return fmt.Errorf("migrations: begin postgres: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, plan.advisoryLock); err != nil {
		return fmt.Errorf("migrations: postgres advisory lock: %w", err)
	}
	if _, err := tx.ExecContext(ctx, createLedgerSQL); err != nil {
		return fmt.Errorf("migrations: create ledger: %w", err)
	}
	applied, err := appliedVersions(ctx, tx)
	if err != nil {
		return err
	}
	all, err := All()
	if err != nil {
		return err
	}
	insertSQL := ledgerInsertSQL(dialectPostgres)
	for _, migration := range all {
		if applied[migration.Version] {
			continue
		}
		if err := execMigration(ctx, tx, migration, insertSQL); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migrations: commit postgres: %w", err)
	}
	return nil
}

func applySQLite(ctx context.Context, db *sql.DB) error {
	all, err := All()
	if err != nil {
		return err
	}
	var lastErr error
	for attempt := 1; attempt <= sqliteMaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("migrations: sqlite apply: %w", err)
		}
		lastErr = applySQLitePass(ctx, db, all)
		if lastErr == nil {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("migrations: sqlite apply: %w (last error: %v)", ctxErr, lastErr)
		}
		if !isSQLiteRetryable(lastErr) {
			return lastErr
		}
		if attempt == sqliteMaxAttempts {
			break
		}
		if err := sleepContext(ctx, sqliteRetryDelay(attempt)); err != nil {
			return fmt.Errorf("migrations: sqlite apply: %w (last error: %v)", err, lastErr)
		}
	}
	return fmt.Errorf("migrations: sqlite apply did not settle after %d attempts: %w", sqliteMaxAttempts, lastErr)
}

// applySQLitePass runs one pass over the ledger. A retryable error discards the
// pass; the next pass starts from a fresh ledger read, so versions that were
// already applied before the contention are not attempted again.
func applySQLitePass(ctx context.Context, db *sql.DB, all []Migration) error {
	if _, err := db.ExecContext(ctx, createLedgerSQL); err != nil {
		return fmt.Errorf("migrations: create ledger: %w", err)
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return err
	}
	for _, migration := range all {
		if applied[migration.Version] {
			continue
		}
		conflict, err := applySQLiteMigration(ctx, db, migration)
		if err != nil {
			return err
		}
		if conflict {
			// Another starter committed this version between our ledger read and
			// our INSERT. Re-read so the rest of the loop sees its rows too.
			applied, err = appliedVersions(ctx, db)
			if err != nil {
				return err
			}
			continue
		}
		applied[migration.Version] = true
	}
	return nil
}

// applySQLiteMigration applies one migration in its own transaction. A
// schema_migrations primary-key conflict is the expected multi-starter race,
// not a failure: re-read the ledger and confirm the other starter recorded
// that exact version. conflict=true tells the caller to refresh its snapshot.
//
// The same race shows up differently for an additive ALTER TABLE migration:
// with a busy timeout, the waiting starter wakes after the winner committed,
// re-runs its ADD COLUMN and sees "duplicate column name". That is also only
// benign when the ledger records the version as applied; without that proof the
// error is returned, never swallowed.
func applySQLiteMigration(ctx context.Context, db *sql.DB, migration Migration) (conflict bool, err error) {
	err = applyMigration(ctx, db, migration, ledgerInsertSQL(dialectSQLite))
	if err == nil {
		return false, nil
	}
	if !isSQLiteLedgerConflict(err) && !(isSQLiteDuplicateColumn(err) && isAdditiveAlter(migration)) {
		return false, err
	}
	applied, rereadErr := appliedVersions(ctx, db)
	if rereadErr != nil {
		return false, rereadErr
	}
	if !applied[migration.Version] {
		// Deliberately not wrapping the raw conflict error: the retry loop must
		// not spin on a conflict that the ledger does not explain.
		return false, fmt.Errorf("migrations: %s: schema conflict but version %s is not recorded", migration.File, migration.Version)
	}
	return true, nil
}

func applyMigration(ctx context.Context, db *sql.DB, migration Migration, insertSQL string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migrations: begin %s: %w", migration.File, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := execMigration(ctx, tx, migration, insertSQL); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migrations: commit %s: %w", migration.File, err)
	}
	return nil
}

func execMigration(ctx context.Context, tx *sql.Tx, migration Migration, insertSQL string) error {
	// Claim the version in the ledger before running its DDL. On SQLite every
	// pending migration is its own transaction and a concurrent starter reads
	// the ledger once per pass; inserting first makes the write lock and the
	// primary key the arbiter, so a starter that lost the race never replays an
	// older migration's DDL after a later migration has already dropped or
	// renamed a column. A failed DDL rolls the ledger insert back with it.
	if _, err := tx.ExecContext(ctx, insertSQL,
		migration.Version, migration.Name, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("migrations: ledger insert %s: %w", migration.File, err)
	}
	for _, statement := range SplitStatements(migration.SQL) {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrations: %s: %w", migration.File, err)
		}
	}
	return nil
}

// queryer is the subset of *sql.DB and *sql.Tx the ledger read needs.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func appliedVersions(ctx context.Context, q queryer) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("migrations: read ledger: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("migrations: scan ledger: %w", err)
		}
		out[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrations: ledger rows: %w", err)
	}
	return out, nil
}

// isSQLiteRetryable recognises contention errors raised while another
// connection holds SQLite's write lock. database/sql has no portable typed
// error for this, so the SQLite driver's stable message text is matched. Only
// the SQLite path calls this.
func isSQLiteRetryable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "SQLITE_BUSY") ||
		strings.Contains(msg, "SQLITE_LOCKED") ||
		strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked")
}

// isSQLiteLedgerConflict reports whether err is SQLite's primary-key violation
// on schema_migrations.version (modernc reports it as "UNIQUE constraint failed:
// schema_migrations.version"). A unique violation anywhere else must stay an
// error: only the ledger row proves that this migration is already applied.
func isSQLiteLedgerConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if !strings.Contains(msg, "schema_migrations.version") {
		return false
	}
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "PRIMARY KEY constraint failed")
}

// isSQLiteDuplicateColumn recognises the ADD COLUMN loser of a concurrent
// starter race: the winner committed the column and its ledger row while this
// starter waited on SQLite's write lock. Only applySQLiteMigration may treat
// it as benign, and only after re-reading the ledger.
func isSQLiteDuplicateColumn(err error) bool {
	return err != nil && strings.Contains(err.Error(), "duplicate column name")
}

// isAdditiveAlter narrows the duplicate-column race handling to migrations that
// actually add columns: a duplicate-column error from any other statement is
// not a concurrent-starter artifact and stays an error.
func isAdditiveAlter(migration Migration) bool {
	return strings.Contains(strings.ToUpper(migration.SQL), "ALTER TABLE")
}

func sqliteRetryDelay(attempt int) time.Duration {
	delay := sqliteRetryBaseDelay
	for i := 1; i < attempt && delay < sqliteRetryMaxDelay; i++ {
		delay *= 2
	}
	if delay > sqliteRetryMaxDelay {
		return sqliteRetryMaxDelay
	}
	return delay
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// SplitStatements splits a SQL script on semicolons that are outside string
// literals and line comments. It is deliberately conservative: the embedded
// scripts are plain DDL, and refusing to guess keeps a stray quote loud.
func SplitStatements(script string) []string {
	var (
		out      []string
		current  strings.Builder
		inSingle bool
		inLine   bool
	)
	flush := func() {
		statement := strings.TrimSpace(current.String())
		current.Reset()
		if statement != "" {
			out = append(out, statement)
		}
	}
	for i := 0; i < len(script); i++ {
		ch := script[i]
		switch {
		case inLine:
			if ch == '\n' {
				inLine = false
				current.WriteByte(ch)
			}
			continue
		case inSingle:
			current.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(script) && script[i+1] == '\'' {
					current.WriteByte(script[i+1])
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		switch ch {
		case '-':
			if i+1 < len(script) && script[i+1] == '-' {
				inLine = true
				i++
				continue
			}
			current.WriteByte(ch)
		case '\'':
			inSingle = true
			current.WriteByte(ch)
		case ';':
			flush()
		default:
			current.WriteByte(ch)
		}
	}
	flush()
	return out
}
