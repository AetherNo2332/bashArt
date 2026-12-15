// Package tx is the neutral transaction view shared by capability stores and
// the capabilities that write through them. It has no database driver, no
// identity and no lifecycle: a store owns the transaction and hands this view
// to a callback that runs inside it, so a second capability can append its own
// row in the same unit of work without ever seeing *sql.Tx.
package tx

import "context"

// Tx is one open transaction. Exec and Query run on the same connection and
// take part in the same commit or rollback; the caller never commits or rolls
// back — the store that opened the transaction does that when the callback
// returns.
type Tx interface {
	Exec(ctx context.Context, statement string, args ...any) (int64, error)
	Query(ctx context.Context, statement string, args ...any) (Rows, error)
}

// Rows is the narrow row cursor returned by a query on Tx.
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}
