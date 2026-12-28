//go:build pg_live

package sqldb_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/foundation/sqldb"
)

// TestPG_Live_DatabaseBytes checks the PostgreSQL reading against a real
// server. pg_database_size is whole-database, so the assertion stays at "at
// least as large after a table with rows was added".
func TestPG_Live_DatabaseBytes(t *testing.T) {
	ctx := context.Background()
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	raw, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	raw.SetMaxOpenConns(2)

	db, err := sqldb.Open(raw, "postgres")
	if err != nil {
		t.Fatalf("sqldb open: %v", err)
	}

	before, err := db.DatabaseBytes(ctx)
	if err != nil {
		t.Fatalf("database bytes: %v", err)
	}
	if before <= 0 {
		t.Fatalf("database bytes = %d, want > 0", before)
	}

	if _, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS sqldb_database_bytes_probe (id BIGINT PRIMARY KEY, payload TEXT)`); err != nil {
		t.Fatalf("create probe table: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(context.Background(), `DROP TABLE IF EXISTS sqldb_database_bytes_probe`)
	})

	insert := `INSERT INTO sqldb_database_bytes_probe (id, payload) VALUES (?, ?)`
	for i := 1; i <= 500; i++ {
		if _, err := db.Exec(ctx, insert, int64(i), fmt.Sprintf("payload-%06d", i)); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}

	after, err := db.DatabaseBytes(ctx)
	if err != nil {
		t.Fatalf("database bytes after growth: %v", err)
	}
	if after < before {
		t.Fatalf("database bytes shrank: %d -> %d", before, after)
	}
	t.Logf("pg_database_size: %d -> %d bytes", before, after)
}
