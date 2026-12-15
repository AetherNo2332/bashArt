package tx

import (
	"context"
	"testing"
)

// sqlLike is a minimal in-memory implementation of both interfaces. It proves
// that a store's transaction handle satisfies Tx without importing any driver
// package: the foundation stays standard-library only.
type sqlLike struct{}

func (sqlLike) Exec(_ context.Context, _ string, _ ...any) (int64, error) { return 0, nil }
func (sqlLike) Query(_ context.Context, _ string, _ ...any) (Rows, error) { return rowsLike{}, nil }

type rowsLike struct{}

func (rowsLike) Next() bool          { return false }
func (rowsLike) Scan(_ ...any) error { return nil }
func (rowsLike) Err() error          { return nil }
func (rowsLike) Close() error        { return nil }

var _ Tx = sqlLike{}
var _ Rows = rowsLike{}

func TestTx_IsSatisfiedByAStoreTransactionHandle(t *testing.T) {
	var handle Tx = sqlLike{}
	if _, err := handle.Exec(context.Background(), "UPDATE t SET a = 1"); err != nil {
		t.Fatalf("exec: %v", err)
	}
	rows, err := handle.Query(context.Background(), "SELECT a FROM t")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		t.Fatal("empty cursor yielded a row")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
}
