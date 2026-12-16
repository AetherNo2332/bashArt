// Package store is the SQL persistence adapter of capability/audit. It owns the
// only write path to admin_audit_events and speaks a narrow DB port so the SQL
// logic is testable without a live database.
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bashart/backend/capability/audit/api"
	"bashart/backend/capability/audit/store/internal/query"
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

// S is the audit store.
type S struct {
	db      tx.DB
	dialect Dialect
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("audit/store: Deps.DB is required")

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

// Insert appends one row. There is no update or delete statement in this package.
func (s *S) Insert(ctx context.Context, entry api.Entry) error {
	return s.insert(ctx, s.db, entry)
}

// InsertTx appends one row through the caller's open transaction. The caller's
// store owns commit/rollback, so an audit failure rolls the business write back
// with it and a business failure never reaches this method.
func (s *S) InsertTx(ctx context.Context, txn tx.Tx, entry api.Entry) error {
	if txn == nil {
		return api.ErrInvalidEntry
	}
	return s.insert(ctx, txn, entry)
}

func (s *S) insert(ctx context.Context, db tx.Tx, entry api.Entry) error {
	metadata, err := query.MetadataJSON(entry.Metadata)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, sqltext.Rebind(insertSQL, string(s.dialect)),
		entry.ID,
		entry.ActorUserID,
		entry.Action,
		entry.TargetType,
		entry.TargetID,
		entry.Summary,
		metadata,
		timestamp(entry.CreatedAt),
		entry.Reason,
		entry.RequestID,
		entry.TraceID,
	)
	return err
}

// Page reads one page plus the total count.
func (s *S) Page(ctx context.Context, filter api.Filter) ([]api.Entry, int64, error) {
	where, args := query.Where(filter)
	total, err := s.count(ctx, where, args)
	if err != nil {
		return nil, 0, err
	}

	limit, offset := query.Window(filter)
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(ctx, sqltext.Rebind(pageStatement(where), string(s.dialect)), pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []api.Entry
	for rows.Next() {
		var (
			entry    api.Entry
			metadata string
			created  string
		)
		if err := rows.Scan(&entry.ID, &entry.ActorUserID, &entry.Action, &entry.TargetType,
			&entry.TargetID, &entry.Summary, &metadata, &created, &entry.Reason,
			&entry.RequestID, &entry.TraceID); err != nil {
			return nil, 0, err
		}
		decoded, err := query.DecodeMetadata(metadata)
		if err != nil {
			return nil, 0, err
		}
		entry.Metadata = decoded
		parsed, err := time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, 0, err
		}
		// The column holds whatever offset the writer used; the port always
		// returns UTC so a page cannot depend on the server's local zone.
		entry.CreatedAt = parsed.UTC()
		out = append(out, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// count reads the filtered total. The read port is closed before the caller
// issues the page query, so a one-connection pool (SQLite in tests) cannot
// deadlock on a held row cursor.
func (s *S) count(ctx context.Context, where string, args []any) (int64, error) {
	rows, err := s.db.Query(ctx, sqltext.Rebind(countStatement(where), string(s.dialect)), args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return total, nil
}

// countStatement and pageStatement are the only two read statements, and they
// are built from the same WHERE string so placeholder numbering can be asserted
// per dialect without a live database.
func countStatement(where string) string { return countSQLPrefix + where }

func pageStatement(where string) string { return pageSQLPrefix + where + pageSQLSuffix }

const (
	insertSQL = `INSERT INTO admin_audit_events
	(id, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at, reason, request_id, trace_id)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	countSQLPrefix = `SELECT COUNT(*) FROM admin_audit_events`

	pageSQLPrefix = `SELECT id, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at, reason, request_id, trace_id
	FROM admin_audit_events`

	pageSQLSuffix = " ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"
)

// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md).
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction: commit only when fn returns nil,
// rollback otherwise. Audit's own writes are single statements, but the port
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
	res, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx = (*sqlTx)(nil)
	_ tx.DB = (*sqlDB)(nil)
)

// timestampLayout is fixed width (always nine fractional digits) so the stored
// text sorts in the same order as the instant: ORDER BY created_at DESC over a
// variable-width RFC3339Nano string puts ".5Z" before "Z" inside one second.
const timestampLayout = "2006-01-02T15:04:05.000000000Z07:00"

func timestamp(t time.Time) string { return t.UTC().Format(timestampLayout) }
