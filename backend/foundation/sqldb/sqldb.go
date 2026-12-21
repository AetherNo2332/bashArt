// Package sqldb is the dialect-aware execution face for a standard library SQL
// connection. It implements the neutral foundation/tx DB and Tx ports: stores
// hand it an already-open *sql.DB, write statements with the portable `?`
// placeholder, and never hold a dialect field or call Rebind themselves.
//
// Dependency direction (one way, no cycle):
//
//	sqldb -> foundation/tx        (implements its DB/Tx ports)
//	sqldb -> foundation/sqltext   (dialect vocabulary, Rebind, uniqueness check)
//	sqldb -> stdlib database/sql  (the only foundation package allowed to import it)
//
// sqldb does not register a driver, does not call sql.Open and does not read
// environment configuration: the connection and its dialect are injected by
// the composition root.
//
// It is also the single allowed source, for store code, of the database/sql
// value types and sentinel it needs (see nulls.go): NullString, NullFloat64
// and ErrNoRows are aliases / re-exports of the stdlib values, so stores do
// not import database/sql themselves and Scan/Value plus errors.Is semantics
// stay identical.
package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect reuses the sqltext vocabulary so there is no second dialect
// enumeration in the foundation layer. The constants below are aliases of the
// same vocabulary, not a second set of values.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// DB holds an open connection pool together with the frozen dialect. It
// satisfies tx.DB.
type DB struct {
	conn    *sql.DB
	dialect sqltext.Dialect
}

// ErrMissingConn is returned by Open when the injected pool is nil.
var ErrMissingConn = errors.New("sqldb: connection pool is required")

// ErrUnknownDialect is returned by Open for a dialect this package cannot speak.
var ErrUnknownDialect = errors.New("sqldb: dialect must be postgres or sqlite")

// Open wraps an already-open connection pool and freezes the dialect. An
// empty dialect defaults to Postgres, matching the existing store templates;
// an unknown dialect returns ErrUnknownDialect. Open never registers a
// driver, never opens a connection itself and never reads environment
// variables.
func Open(conn *sql.DB, dialect string) (*DB, error) {
	if conn == nil {
		return nil, ErrMissingConn
	}
	d := sqltext.Dialect(strings.TrimSpace(dialect))
	if d == "" {
		d = sqltext.Postgres
	}
	if d != sqltext.Postgres && d != sqltext.SQLite {
		return nil, ErrUnknownDialect
	}
	return &DB{conn: conn, dialect: d}, nil
}

// Dialect returns the frozen dialect (read-only).
func (db *DB) Dialect() Dialect { return db.dialect }

// Exec runs one statement. Placeholders are rebound for the frozen dialect
// inside this method; callers write `?` only. It returns the rows affected.
func (db *DB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := db.conn.ExecContext(ctx, sqltext.Rebind(statement, string(db.dialect)), args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Query runs one statement and returns the neutral row cursor. Placeholders
// are rebound inside this method; callers write `?` only.
func (db *DB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return db.conn.QueryContext(ctx, sqltext.Rebind(statement, string(db.dialect)), args...)
}

// Atomic runs fn inside one transaction: commit only when fn returns nil,
// rollback otherwise. The closure receives the neutral tx.Tx view (the
// wrapped *sql.Tx), so a cross-capability write shares the same unit of work
// without seeing the driver handle.
//
// The closure must not commit or roll back itself and must not open a nested
// Atomic: the store that owns the transaction controls its lifecycle.
// Panic behavior follows the database/sql standard: a propagated panic is
// not recovered here, matching the existing store templates.
func (db *DB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := db.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&Tx{tx: txn, dialect: db.dialect}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

// Tx wraps one open *sql.Tx together with the frozen dialect. It satisfies
// tx.Tx. Statements are rebound once, inside Exec/Query, so a callback that
// passes this handle on to another capability must not Rebind again.
type Tx struct {
	tx      *sql.Tx
	dialect sqltext.Dialect
}

// Exec runs one statement on the transaction. Placeholders are rebound inside
// this method; callers write `?` only.
func (t *Tx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := t.tx.ExecContext(ctx, sqltext.Rebind(statement, string(t.dialect)), args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Query runs one statement on the transaction and returns the neutral row
// cursor. Placeholders are rebound inside this method; callers write `?` only.
func (t *Tx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return t.tx.QueryContext(ctx, sqltext.Rebind(statement, string(t.dialect)), args...)
}

// Dialect returns the frozen dialect carried by the transaction.
func (t *Tx) Dialect() Dialect { return t.dialect }

// dialectCarrier is the structural shape a handle exposes to announce its
// frozen dialect. *DB and *Tx both satisfy it; a test double that does not is
// treated as dialect-agnostic.
type dialectCarrier interface{ Dialect() Dialect }

// DialectOf returns the dialect carried by a handle produced by Open/Atomic.
// Handles that do not carry a dialect (e.g. test doubles) fall back to
// Postgres, matching the previous store templates' empty-dialect default.
func DialectOf(handle any) Dialect {
	if carrier, ok := handle.(dialectCarrier); ok {
		return carrier.Dialect()
	}
	return sqltext.Postgres
}

var (
	_ tx.DB = (*DB)(nil)
	_ tx.Tx = (*Tx)(nil)
)
