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

// DB is the neutral root persistence port for capability stores. It has no
// driver, no connection lifecycle and no business semantics: a store's own
// adapter implements it over database/sql, while callers use Exec/Query for
// one-statement work and Atomic for a multi-statement unit.
//
// Atomic owns commit and rollback; the closure must not commit itself. The
// closure receives the same neutral Tx view that cross-capability callbacks
// receive, so a capability's write and a caller's then-hook share one unit of
// work without exposing *sql.Tx. A store that exposes a transaction-scoped view
// as a DB (if any) must make Atomic join the enclosing transaction; the
// canonical adapter here only hands Tx to the closure.
//
// The concrete dialect-aware adapter is foundation/sqldb (the only foundation
// package allowed to import database/sql, G2 whitelist); stores receive a
// tx.DB handle opened by assembly and never define a local adapter. This
// interface is the only shared shape.
type DB interface {
	Exec(ctx context.Context, statement string, args ...any) (int64, error)
	Query(ctx context.Context, statement string, args ...any) (Rows, error)
	Atomic(ctx context.Context, fn func(Tx) error) error
}
