// Package store is the SQL persistence adapter of capability/policysettings. It
// owns the only write path to system_settings and speaks a narrow DB port, so the
// SQL logic is exercisable without a live database. Drivers are registered by
// cmd/, never here: this package never opens a connection.
//
// Set owns one transaction: the revision-guarded write, the read-back and the
// caller's audit callback commit or roll back together. Seed inserts missing
// defaults only and never touches an existing row. It owns rows only; whether a
// write is audited is the Module's decision, expressed through the callback.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/store/internal/query"
	"bashart/backend/foundation/tx"
)

// Dialect selects the placeholder and upsert rules.
type Dialect string

// The two dialects the migration is written for. Both support
// INSERT ... ON CONFLICT (key) DO NOTHING.
const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// DB is the narrow persistence port: Exec/Query for single statements plus
// Atomic, the only place a transaction is opened. The closure receives the
// neutral transaction view; *sql.Tx never leaves this package.
type DB interface {
	Exec(ctx context.Context, statement string, args ...any) (int64, error)
	Query(ctx context.Context, statement string, args ...any) (Rows, error)
	Atomic(ctx context.Context, fn func(tx.Tx) error) error
}

// Deps is the store's complete dependency statement.
type Deps struct {
	DB      DB
	Dialect Dialect
}

// S is the system_settings store. Its only state is the injected port and the
// dialect, so one value serves every request concurrently.
type S struct {
	db      DB
	dialect Dialect
}

// ErrMissingDB is returned when the store is built without a database port or
// with an unknown dialect.
var ErrMissingDB = errors.New("policysettings/store: Deps.DB is required")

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

// Get reads one row. ok=false means the key has no row; a value_json that is not
// valid JSON is returned verbatim, because refusing to parse it is the typed
// reader's job (it fails closed instead of yielding a zero value).
func (s *S) Get(ctx context.Context, key string) (api.Setting, bool, error) {
	return s.getWith(ctx, s.db, key)
}

func (s *S) getWith(ctx context.Context, q tx.Tx, key string) (api.Setting, bool, error) {
	rows, err := q.Query(ctx, query.Rebind(getSQL, string(s.dialect)), key)
	if err != nil {
		return api.Setting{}, false, err
	}
	defer rows.Close()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Setting{}, false, err
		}
		return api.Setting{}, false, nil
	}
	setting, err := scanSetting(rows)
	if err != nil {
		return api.Setting{}, false, err
	}
	return setting, true, nil
}

// Set writes one row under optimistic concurrency and runs the caller's audit
// callback in the same transaction.
//
//   - expectedRevision == 0: create only. The INSERT ... ON CONFLICT DO NOTHING
//     affects zero rows when the key already exists → ErrRevisionConflict.
//   - expectedRevision > 0: update only when the row is still at that revision.
//     Zero affected rows means the row is missing or someone else wrote first →
//     ErrRevisionConflict; the contender never overwrites the winner.
//
// On success the row is read back inside the transaction and returned with its
// new revision; the callback then runs as the last step. Any error from the
// callback rolls the value write back.
func (s *S) Set(ctx context.Context, setting api.Setting, expectedRevision int64, then func(tx.Tx) error) (api.Setting, error) {
	if expectedRevision < 0 {
		return api.Setting{}, fmt.Errorf("%w: expected_revision must be >= 0", api.ErrInvalidValue)
	}
	var stored api.Setting
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		var (
			affected int64
			err      error
		)
		if expectedRevision == 0 {
			affected, err = txn.Exec(ctx, query.Rebind(insertOnlySQL, string(s.dialect)),
				setting.Key,
				string(setting.Value),
				setting.UpdatedBy,
				setting.CreatedAt.UTC().Format(time.RFC3339Nano),
				setting.UpdatedAt.UTC().Format(time.RFC3339Nano),
			)
		} else {
			affected, err = txn.Exec(ctx, query.Rebind(updateCASSQL, string(s.dialect)),
				string(setting.Value),
				setting.UpdatedBy,
				setting.UpdatedAt.UTC().Format(time.RFC3339Nano),
				setting.Key,
				expectedRevision,
			)
		}
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrRevisionConflict
		}
		row, ok, err := s.getWith(ctx, txn, setting.Key)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: written key %q could not be read back", api.ErrStoreUnavailable, setting.Key)
		}
		stored = row
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.Setting{}, err
	}
	return stored, nil
}

// Seed inserts a default row only when the key is absent. An existing row is
// never updated: an administrator's value always wins over the default. The
// boolean reports whether a row was inserted.
func (s *S) Seed(ctx context.Context, setting api.Setting) (bool, error) {
	affected, err := s.db.Exec(ctx, query.Rebind(seedSQL, string(s.dialect)),
		setting.Key,
		string(setting.Value),
		setting.UpdatedBy,
		setting.CreatedAt.UTC().Format(time.RFC3339Nano),
		setting.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return false, err
	}
	return affected == 1, nil
}

// Snapshot reads several rows in one round trip. Keys with no row are simply
// absent from the result, which is what makes the typed readers fail closed.
func (s *S) Snapshot(ctx context.Context, keys []string) (map[string]api.Setting, error) {
	out := make(map[string]api.Setting, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	args := make([]any, len(keys))
	for i, key := range keys {
		args[i] = key
	}
	statement := query.Rebind(snapshotSQL(len(keys)), string(s.dialect))
	rows, err := s.db.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		setting, err := scanSetting(rows)
		if err != nil {
			return nil, err
		}
		out[setting.Key] = setting
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

const (
	getSQL = `SELECT key, value_json, updated_by, created_at, updated_at, revision
	FROM system_settings WHERE key = ?`

	// insertOnlySQL creates a row at revision 1. DO NOTHING on conflict is what
	// turns "expected_revision=0" into "create only": the loser of a race
	// affects zero rows and reports ErrRevisionConflict instead of overwriting.
	insertOnlySQL = `INSERT INTO system_settings (key, value_json, updated_by, created_at, updated_at, revision)
	VALUES (?, ?, ?, ?, ?, 1)
	ON CONFLICT (key) DO NOTHING`

	// updateCASSQL moves revision forward only if the row still carries the
	// revision the caller read. Zero affected rows means stale or absent.
	updateCASSQL = `UPDATE system_settings
	SET value_json = ?, updated_by = ?, updated_at = ?, revision = revision + 1
	WHERE key = ? AND revision = ?`

	seedSQL = `INSERT INTO system_settings (key, value_json, updated_by, created_at, updated_at, revision)
	VALUES (?, ?, ?, ?, ?, 1)
	ON CONFLICT (key) DO NOTHING`
)

// snapshotSQL builds the multi-key read; the placeholder count is the only thing
// that varies, so the statement is never concatenated from user input.
func snapshotSQL(keys int) string {
	return `SELECT key, value_json, updated_by, created_at, updated_at, revision
	FROM system_settings WHERE key IN (` + query.Placeholders(keys) + `)`
}

// scanSetting decodes one row; the timestamps are stored as RFC3339Nano text.
func scanSetting(rows Rows) (api.Setting, error) {
	var (
		setting api.Setting
		value   string
		created string
		updated string
	)
	if err := rows.Scan(&setting.Key, &value, &setting.UpdatedBy, &created, &updated, &setting.Revision); err != nil {
		return api.Setting{}, err
	}
	setting.Value = json.RawMessage(value)
	createdAt, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return api.Setting{}, err
	}
	updatedAt, err := time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return api.Setting{}, err
	}
	setting.CreatedAt = createdAt
	setting.UpdatedAt = updatedAt
	return setting, nil
}

// sqlDB adapts *sql.DB to the DB port.
type sqlDB struct {
	conn    *sql.DB
	dialect Dialect
}

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB, _ Dialect) DB { return &sqlDB{conn: conn} }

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
// rollback otherwise. The closure receives the neutral transaction view.
func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: tx}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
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
	_ DB    = (*sqlDB)(nil)
	_ tx.Tx = (DB)(nil)
)
