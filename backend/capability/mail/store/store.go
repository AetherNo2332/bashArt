// Package store is the SQL persistence adapter of capability/mail. It owns the
// only write paths to email_logs (append one delivery row, purge rows older
// than the retention cutoff) and speaks a narrow DB port so the SQL logic is
// testable without a live database.
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect selects SQL placeholder and literal rules. It is the shared pure
// foundation/sqltext vocabulary, aliased here so this store's Deps surface keeps
// its package-local name.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
}

// S is the mail store.
type S struct {
	db      tx.DB
	dialect Dialect
}

// ErrMissingDB is returned when the store is built without a database port or
// with an unknown dialect.
var ErrMissingDB = errors.New("mail/store: Deps.DB is required")

// New validates the port and freezes the dialect.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB, dialect: dialect}, nil
}

// LogDelivery appends one delivery-log row.
func (s *S) LogDelivery(ctx context.Context, entry api.EmailLog) error {
	_, err := s.db.Exec(ctx, sqltext.Rebind(insertSQL, string(s.dialect)),
		entry.ID, entry.UserID, entry.ToAddress, entry.Template, entry.Subject,
		entry.Status, entry.Error, timestamp(entry.CreatedAt))
	return err
}

// PurgeLogs deletes delivery-log rows older than before and returns the count.
func (s *S) PurgeLogs(ctx context.Context, before time.Time) (int64, error) {
	return s.db.Exec(ctx, sqltext.Rebind(purgeSQL, string(s.dialect)), timestamp(before))
}

const (
	insertSQL = `INSERT INTO email_logs
	(id, user_id, to_address, template, subject, status, error, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

	purgeSQL = `DELETE FROM email_logs WHERE created_at < ?`
)

// timestampLayout is fixed width (UTC, millisecond precision) so lexicographic
// order equals chronological order and the created_at cutoff comparison in SQL
// is exact.
const timestampLayout = "2006-01-02T15:04:05.000Z"

func timestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timestampLayout)
}

// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md). Drivers are registered by cmd/, never here.
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction: commit only when fn returns nil,
// rollback otherwise. Mail's own writes are single statements, but the port
// shape is the shared tx.DB so every capability store speaks one transaction
// vocabulary.
func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: txn}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

// sqlTx is the transactional handle satisfied by *sql.Tx.
type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx = (*sqlTx)(nil)
	_ tx.DB = (*sqlDB)(nil)
)