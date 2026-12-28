//go:build pg_live

package migrations_test

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"bashart/backend/migrations"
)

// TestReadVersionsPostgres 是 SQLite 用例的真人 PG 对照：真实 postgres 方言完整迁移后，
// 快照必须满足同样的覆盖关系。
func TestReadVersionsPostgres(t *testing.T) {
	dsn := os.Getenv("BASHART_TEST_PG_DSN")
	if dsn == "" {
		t.Fatal("BASHART_TEST_PG_DSN is required for the pg_live tag")
	}
	ctx := context.Background()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open pgx: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.ExecContext(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := migrations.ApplyDialect(ctx, db, "postgres"); err != nil {
		t.Fatalf("ApplyDialect postgres: %v", err)
	}
	got, err := migrations.ReadVersions(ctx, db)
	if err != nil {
		t.Fatalf("ReadVersions: %v", err)
	}
	if len(got.Expected) == 0 {
		t.Fatal("Expected is empty")
	}
	assertSortedUnique(t, "Expected", got.Expected)
	assertSortedUnique(t, "Applied", got.Applied)
	applied := make(map[string]bool, len(got.Applied))
	for _, version := range got.Applied {
		applied[version] = true
	}
	for _, version := range got.Expected {
		if !applied[version] {
			t.Fatalf("Applied misses expected version %q", version)
		}
	}
}
