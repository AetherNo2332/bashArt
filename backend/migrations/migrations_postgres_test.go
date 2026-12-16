package migrations

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
)

// This file pins the Postgres branch without a live server. The brief defers the
// real pgx round-trip to CI/local Postgres (README/plan); pgFake records the
// statements, enforces the transaction-scoped advisory lock, and reports what a
// pgx server would reject (a `?` bind marker or a duplicate ledger insert).

// pgFake is one in-memory Postgres state shared by every connection opened via
// pgFakeConnector. advisory is a mutex standing in for pg_advisory_xact_lock: it
// is held from the lock statement until the owning transaction ends.
type pgFake struct {
	mu        sync.Mutex
	advisory  sync.Mutex
	applied   map[string]bool
	queries   []string
	insertSQL []string
	insertArg [][]driver.NamedValue
	isolation []driver.IsolationLevel
	commits   int
	rollbacks int
}

func newPGFake() *pgFake {
	return &pgFake{applied: map[string]bool{}}
}

type pgFakeConnector struct{ fake *pgFake }

func (c pgFakeConnector) Connect(context.Context) (driver.Conn, error) {
	return &pgFakeConn{fake: c.fake}, nil
}

func (c pgFakeConnector) Driver() driver.Driver { return pgFakeDriver{} }

type pgFakeDriver struct{}

func (pgFakeDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("pgFake: open through pgFakeConnector")
}

type pgFakeConn struct {
	fake *pgFake
	tx   *pgFakeTx
}

func (c *pgFakeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("pgFake: prepared statements are not used by the migrations runner")
}

func (c *pgFakeConn) Close() error { return nil }

func (c *pgFakeConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *pgFakeConn) BeginTx(_ context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.fake.mu.Lock()
	c.fake.isolation = append(c.fake.isolation, opts.Isolation)
	c.fake.mu.Unlock()
	tx := &pgFakeTx{conn: c}
	c.tx = tx
	return tx, nil
}

func (c *pgFakeConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	f := c.fake
	if query == advisoryLockSQL {
		f.mu.Lock()
		f.queries = append(f.queries, query)
		f.mu.Unlock()
		// A real server blocks here until the previous lock holder commits or
		// rolls back; so does the fake.
		f.advisory.Lock()
		if c.tx != nil {
			c.tx.locked = true
		}
		return driver.RowsAffected(0), nil
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, query)
	if strings.HasPrefix(query, "INSERT INTO schema_migrations") {
		if strings.Contains(query, "?") {
			return nil, errors.New(`pgx: syntax error at or near "?"`)
		}
		if len(args) != 3 {
			return nil, fmt.Errorf("pgFake: ledger insert got %d args, want 3", len(args))
		}
		f.insertSQL = append(f.insertSQL, query)
		f.insertArg = append(f.insertArg, append([]driver.NamedValue(nil), args...))
		version, _ := args[0].Value.(string)
		if f.applied[version] {
			return nil, fmt.Errorf("pgFake: duplicate key value violates unique constraint on schema_migrations.version %q", version)
		}
		if c.tx == nil {
			return nil, errors.New("pgFake: ledger insert outside a transaction")
		}
		c.tx.pending = append(c.tx.pending, version)
	}
	return driver.RowsAffected(1), nil
}

func (c *pgFakeConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	f := c.fake
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, query)
	if query != `SELECT version FROM schema_migrations` {
		return nil, fmt.Errorf("pgFake: unexpected query %q", query)
	}
	versions := make([]string, 0, len(f.applied))
	for version := range f.applied {
		versions = append(versions, version)
	}
	sort.Strings(versions)
	return &pgFakeRows{versions: versions}, nil
}

type pgFakeTx struct {
	conn    *pgFakeConn
	pending []string
	locked  bool
	done    bool
}

func (tx *pgFakeTx) Commit() error {
	if tx.done {
		return errors.New("pgFake: transaction already finished")
	}
	tx.done = true
	f := tx.conn.fake
	f.mu.Lock()
	for _, version := range tx.pending {
		f.applied[version] = true
	}
	f.commits++
	f.mu.Unlock()
	tx.conn.tx = nil
	if tx.locked {
		tx.locked = false
		f.advisory.Unlock()
	}
	return nil
}

func (tx *pgFakeTx) Rollback() error {
	if tx.done {
		return nil
	}
	tx.done = true
	f := tx.conn.fake
	f.mu.Lock()
	f.rollbacks++
	f.mu.Unlock()
	tx.conn.tx = nil
	if tx.locked {
		tx.locked = false
		f.advisory.Unlock()
	}
	return nil
}

type pgFakeRows struct {
	versions []string
	next     int
}

func (r *pgFakeRows) Columns() []string { return []string{"version"} }
func (r *pgFakeRows) Close() error      { return nil }

func (r *pgFakeRows) Next(dest []driver.Value) error {
	if r.next >= len(r.versions) {
		return io.EOF
	}
	dest[0] = r.versions[r.next]
	r.next++
	return nil
}

func openPGFake(t *testing.T, fake *pgFake) *sql.DB {
	t.Helper()
	db := sql.OpenDB(pgFakeConnector{fake: fake})
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestApplyDialect_PostgresUsesLockThenRereadsLedger pins the single-starter
// order: BEGIN READ COMMITTED, advisory lock, create ledger, re-read ledger,
// then DDL + one $1/$2/$3 ledger insert per pending migration, then COMMIT. A
// second start takes the lock, re-reads the ledger and inserts nothing.
func TestApplyDialect_PostgresUsesLockThenRereadsLedger(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	fake := newPGFake()
	db := openPGFake(t, fake)

	if err := ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("first postgres apply: %v", err)
	}

	fake.mu.Lock()
	if len(fake.isolation) != 1 || fake.isolation[0] != driver.IsolationLevel(sql.LevelReadCommitted) {
		fake.mu.Unlock()
		t.Fatalf("begin isolation = %v, want exactly one READ COMMITTED transaction", fake.isolation)
	}
	if len(fake.queries) < 4 {
		fake.mu.Unlock()
		t.Fatalf("recorded %d statements, want lock, ledger create/read and migration SQL", len(fake.queries))
	}
	for i, want := range []string{advisoryLockSQL, createLedgerSQL, `SELECT version FROM schema_migrations`} {
		if fake.queries[i] != want {
			fake.mu.Unlock()
			t.Fatalf("statement[%d] = %q, want %q", i, fake.queries[i], want)
		}
	}
	if fake.commits != 1 {
		fake.mu.Unlock()
		t.Fatalf("commits = %d, want 1", fake.commits)
	}
	const wantInsert = `INSERT INTO schema_migrations (version, name, applied_at) VALUES ($1, $2, $3)`
	if len(fake.insertSQL) != len(all) {
		fake.mu.Unlock()
		t.Fatalf("ledger inserts = %d, want %d (one per migration in All())", len(fake.insertSQL), len(all))
	}
	for i, migration := range all {
		if fake.insertSQL[i] != wantInsert {
			fake.mu.Unlock()
			t.Fatalf("ledger insert %d = %q, want %q", i, fake.insertSQL[i], wantInsert)
		}
		args := fake.insertArg[i]
		if got := args[0].Value; got != migration.Version {
			fake.mu.Unlock()
			t.Fatalf("insert %d version arg = %v, want %q", i, got, migration.Version)
		}
		if got := args[1].Value; got != migration.Name {
			fake.mu.Unlock()
			t.Fatalf("insert %d name arg = %v, want %q", i, got, migration.Name)
		}
		if appliedAt, _ := args[2].Value.(string); appliedAt == "" {
			fake.mu.Unlock()
			t.Fatalf("insert %d applied_at arg is empty", i)
		}
	}
	for _, query := range fake.queries {
		if strings.Contains(query, "?") {
			fake.mu.Unlock()
			t.Fatalf("postgres statement still contains '?': %s", query)
		}
	}
	fake.mu.Unlock()

	if err := ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("second postgres apply: %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.insertSQL) != len(all) {
		t.Fatalf("second apply inserted ledger rows: total inserts = %d, want %d", len(fake.insertSQL), len(all))
	}
	if fake.commits != 2 {
		t.Fatalf("commits after two applies = %d, want 2", fake.commits)
	}
	if got := len(fake.applied); got != len(all) {
		t.Fatalf("applied versions = %d, want %d", got, len(all))
	}
}

// TestApplyDialect_PostgresConcurrentStartersSerialiseOnAdvisoryLock runs two
// independent pools against one fake server. The second starter blocks on the
// advisory lock until the first commits, then re-reads the ledger and applies
// nothing: there is still exactly one ledger insert per migration.
func TestApplyDialect_PostgresConcurrentStartersSerialiseOnAdvisoryLock(t *testing.T) {
	ctx := context.Background()
	all := mustAll(t)
	fake := newPGFake()
	first := openPGFake(t, fake)
	second := openPGFake(t, fake)

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, db := range []*sql.DB{first, second} {
		wg.Add(1)
		go func(i int, db *sql.DB) {
			defer wg.Done()
			<-start
			errs[i] = ApplyDialect(ctx, db, "postgres")
		}(i, db)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("postgres starter %d: %v", i, err)
		}
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.commits != 2 {
		t.Fatalf("commits = %d, want 2", fake.commits)
	}
	if fake.rollbacks != 0 {
		t.Fatalf("rollbacks = %d, want 0", fake.rollbacks)
	}
	if len(fake.insertSQL) != len(all) {
		t.Fatalf("ledger inserts across two concurrent starters = %d, want exactly %d", len(fake.insertSQL), len(all))
	}
	if got := len(fake.applied); got != len(all) {
		t.Fatalf("applied versions = %d, want %d", got, len(all))
	}
	lockCalls, ledgerReads := 0, 0
	for _, query := range fake.queries {
		switch query {
		case advisoryLockSQL:
			lockCalls++
		case `SELECT version FROM schema_migrations`:
			ledgerReads++
		}
	}
	if lockCalls != 2 {
		t.Fatalf("advisory lock calls = %d, want 2 (one per starter)", lockCalls)
	}
	if ledgerReads != 2 {
		t.Fatalf("ledger reads = %d, want 2 (both starters re-read after taking the lock)", ledgerReads)
	}
}
