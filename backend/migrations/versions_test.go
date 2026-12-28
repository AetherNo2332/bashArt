package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"testing"

	_ "modernc.org/sqlite"

	"bashart/backend/migrations"
)

func openVersionsDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// modernc 的 :memory: 库按连接隔离，单连接让迁移与后续读取看到同一份 schema。
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func assertSortedUnique(t *testing.T, name string, versions []string) {
	t.Helper()
	if !sort.StringsAreSorted(versions) {
		t.Fatalf("%s not ascending: %v", name, versions)
	}
	for i := 1; i < len(versions); i++ {
		if versions[i] == versions[i-1] {
			t.Fatalf("%s has duplicate %q: %v", name, versions[i], versions)
		}
	}
}

// TestReadVersionsAfterApply 锁的是快照覆盖关系：Expected 必须派生自本包迁移清单，
// 成功迁移后账本的 Applied 要覆盖 Expected 全部元素。
func TestReadVersionsAfterApply(t *testing.T) {
	ctx := context.Background()
	db := openVersionsDB(t)
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect: %v", err)
	}
	got, err := migrations.ReadVersions(ctx, db)
	if err != nil {
		t.Fatalf("ReadVersions: %v", err)
	}
	if len(got.Expected) == 0 {
		t.Fatal("Expected is empty, want every embedded migration")
	}
	if got.Expected == nil || got.Applied == nil {
		t.Fatalf("snapshot slices must not be nil: %+v", got)
	}
	assertSortedUnique(t, "Expected", got.Expected)
	assertSortedUnique(t, "Applied", got.Applied)
	applied := make(map[string]bool, len(got.Applied))
	for _, version := range got.Applied {
		applied[version] = true
	}
	for _, version := range got.Expected {
		if !applied[version] {
			t.Fatalf("Applied misses expected version %q (applied=%v)", version, got.Applied)
		}
	}
}

// TestReadVersionsEmptyLedger 锁的是 wire 形状与空语义：账本可读但没有任何记录时，
// Applied 是空切片而非 nil，且不是错误——消费方据此算出未就绪，不会读到 null。
func TestReadVersionsEmptyLedger(t *testing.T) {
	ctx := context.Background()
	db := openVersionsDB(t)
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("ApplyDialect: %v", err)
	}
	// 迁移 runner 启动时会先建账本表；清掉记录即「账本可读、没有任何已应用版本」。
	if _, err := db.ExecContext(ctx, `DELETE FROM schema_migrations`); err != nil {
		t.Fatalf("clear ledger: %v", err)
	}
	got, err := migrations.ReadVersions(ctx, db)
	if err != nil {
		t.Fatalf("ReadVersions: %v", err)
	}
	if got.Applied == nil {
		t.Fatal("Applied is nil, want empty slice")
	}
	if len(got.Applied) != 0 {
		t.Fatalf("Applied = %v, want empty", got.Applied)
	}
	if len(got.Expected) == 0 {
		t.Fatal("Expected is empty, want every embedded migration")
	}
}

type failingQueryer struct{ err error }

func (f failingQueryer) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, f.err
}

// TestReadVersionsLedgerFailureReturnsError 锁的是失败不回落：读账本出错必须上抛，
// 不能用空 Applied 冒充「未应用任何迁移」。
func TestReadVersionsLedgerFailureReturnsError(t *testing.T) {
	sentinel := errors.New("ledger unavailable")
	got, err := migrations.ReadVersions(context.Background(), failingQueryer{err: sentinel})
	if err == nil {
		t.Fatalf("err = nil, want error (got %+v)", got)
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want wrapped sentinel", err)
	}
	if got.Applied != nil || got.Expected != nil {
		t.Fatalf("failed read must not return a snapshot: %+v", got)
	}
}
