package infra

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// OpenDatabase must reach a real driver now that drivers.go links pgx and
// modernc/sqlite: the SQLite round-trip below proves the factory is not a stub.
func TestOpenDatabase_SQLiteRoundTrip(t *testing.T) {
	db, err := OpenDatabase(DatabaseConfig{
		Driver:       "sqlite",
		DSN:          ":memory:",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
		PingTimeout:  5 * time.Second,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = CloseDatabase(db) }()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE probe (id TEXT PRIMARY KEY, n BIGINT NOT NULL)`); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO probe (id, n) VALUES (?, ?)`, "a", 7); err != nil {
		t.Fatalf("insert: %v", err)
	}
	var n int64
	if err := db.QueryRowContext(ctx, `SELECT n FROM probe WHERE id = ?`, "a").Scan(&n); err != nil {
		t.Fatalf("select: %v", err)
	}
	if n != 7 {
		t.Fatalf("n = %d", n)
	}
}

func TestOpenDatabase_NormalisesDriverNames(t *testing.T) {
	cases := map[string]string{
		"sqlite3":    "sqlite",
		"SQLite":     "sqlite",
		"postgres":   "pgx",
		"postgresql": "pgx",
		"pgx":        "pgx",
	}
	for in, want := range cases {
		if got := normaliseDriver(in); got != want {
			t.Errorf("normaliseDriver(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOpenDatabase_RejectsUnlinkedDriver(t *testing.T) {
	_ = RegisteredDrivers()
	if _, err := OpenDatabase(DatabaseConfig{}); !errors.Is(err, ErrMissingDriver) {
		t.Fatalf("empty driver: %v", err)
	}
	_, err := OpenDatabase(DatabaseConfig{Driver: "definitely-not-linked", DSN: "x", MaxOpenConns: 1})
	if !errors.Is(err, ErrMissingDriver) {
		t.Fatalf("unknown driver: %v", err)
	}
	if !strings.Contains(err.Error(), "registered") {
		t.Fatalf("error must list registered drivers: %v", err)
	}
	if err := CloseDatabase(nil); err != nil {
		t.Fatalf("close nil: %v", err)
	}
}

func TestRegisteredDrivers_ContainsBothProductionDrivers(t *testing.T) {
	drivers := RegisteredDrivers()
	want := map[string]bool{"pgx": false, "sqlite": false}
	for _, d := range drivers {
		if _, ok := want[d]; ok {
			want[d] = true
		}
	}
	for name, ok := range want {
		if !ok {
			t.Fatalf("driver %q is not registered (have %v)", name, drivers)
		}
	}
	if !sort.StringsAreSorted(drivers) {
		t.Fatalf("driver list is not sorted: %v", drivers)
	}
}

func TestOpenDatabase_SQLiteAppliesSingleWriterAndWAL(t *testing.T) {
	db, err := OpenDatabase(DatabaseConfig{
		Driver:       "sqlite",
		DSN:          filepath.Join(t.TempDir(), "wal-check.db"),
		MaxOpenConns: 20,
		MaxIdleConns: 5,
		PingTimeout:  5 * time.Second,
	})
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	defer func() { _ = CloseDatabase(db) }()
	if got := db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("MaxOpenConnections = %d, want 1", got)
	}
	var mode string
	if err := db.QueryRowContext(context.Background(), `PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	var busyTimeout int
	if err := db.QueryRowContext(context.Background(), `PRAGMA busy_timeout`).Scan(&busyTimeout); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", busyTimeout)
	}
}
