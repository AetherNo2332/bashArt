package sqldb_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// TestDatabaseBytesSQLite measures the real temporary database file. The
// assertion is deliberately loose: the exact page count is a driver detail, so
// only the invariant "measured, positive, never shrinking under growth" is
// locked.
func TestDatabaseBytesSQLite(t *testing.T) {
	ctx := context.Background()
	raw, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "database-bytes.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	raw.SetMaxOpenConns(1)

	db, err := sqldb.Open(raw, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	if _, err := db.Exec(ctx, `CREATE TABLE bytes_probe (id INTEGER PRIMARY KEY, payload TEXT)`); err != nil {
		t.Fatalf("create table: %v", err)
	}

	insert := func(from, to int) {
		t.Helper()
		err := db.Atomic(ctx, func(txn tx.Tx) error {
			for i := from; i < to; i++ {
				if _, err := txn.Exec(ctx, `INSERT INTO bytes_probe (id, payload) VALUES (?, ?)`, i, fmt.Sprintf("payload-%06d", i)); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("insert %d..%d: %v", from, to, err)
		}
	}

	insert(1, 129)
	before, err := db.DatabaseBytes(ctx)
	if err != nil {
		t.Fatalf("database bytes: %v", err)
	}
	if before <= 0 {
		t.Fatalf("database bytes = %d, want > 0", before)
	}

	insert(129, 2049)
	after, err := db.DatabaseBytes(ctx)
	if err != nil {
		t.Fatalf("database bytes after growth: %v", err)
	}
	if after < before {
		t.Fatalf("database bytes shrank: %d -> %d", before, after)
	}
}

// TestDatabaseBytesClosedPool covers the "no measurement" path through the
// public face only: a closed pool must surface an error, never a zero size.
func TestDatabaseBytesClosedPool(t *testing.T) {
	raw, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "closed.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	wrapped, err := sqldb.Open(raw, "sqlite")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close pool: %v", err)
	}
	if size, err := wrapped.DatabaseBytes(context.Background()); err == nil {
		t.Fatalf("closed pool returned size %d, want error", size)
	}
}
