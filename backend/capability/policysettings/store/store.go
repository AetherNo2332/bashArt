// Package store is the SQL persistence adapter of capability/policysettings. It
// owns the only write path to system_settings and speaks a narrow DB port, so the
// SQL logic is exercisable without a live database. Drivers are registered by
// cmd/, never here: this package never opens a connection.
//
// It owns rows only. The version broadcast that follows a committed write is the
// Module's step, which keeps this adapter row-neutral: its fake DB needs no KV
// port, and a lost broadcast cannot be mistaken for a lost row.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/store/internal/query"
)

// Dialect selects the placeholder and upsert rules.
type Dialect string

// The two dialects the migration is written for. Both support
// INSERT ... ON CONFLICT (key) DO UPDATE.
const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// Rows is the narrow read port (satisfied by *sql.Rows).
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}

// DB is the narrow persistence port: two methods, so a fake can cover every SQL
// branch of this package.
type DB interface {
	Exec(ctx context.Context, statement string, args ...any) (int64, error)
	Query(ctx context.Context, statement string, args ...any) (Rows, error)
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
	rows, err := s.db.Query(ctx, query.Rebind(getSQL, string(s.dialect)), key)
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

// Set upserts one row. created_at is written on insert only: re-saving a switch
// must not rewrite when it first appeared.
func (s *S) Set(ctx context.Context, setting api.Setting) error {
	_, err := s.db.Exec(ctx, query.Rebind(upsertSQL, string(s.dialect)),
		setting.Key,
		string(setting.Value),
		setting.UpdatedBy,
		setting.CreatedAt.UTC().Format(time.RFC3339Nano),
		setting.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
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
	getSQL = `SELECT key, value_json, updated_by, created_at, updated_at
	FROM system_settings WHERE key = ?`

	upsertSQL = `INSERT INTO system_settings (key, value_json, updated_by, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?)
	ON CONFLICT (key) DO UPDATE SET
	value_json = excluded.value_json,
	updated_by = excluded.updated_by,
	updated_at = excluded.updated_at`
)

// snapshotSQL builds the multi-key read; the placeholder count is the only thing
// that varies, so the statement is never concatenated from user input.
func snapshotSQL(keys int) string {
	return `SELECT key, value_json, updated_by, created_at, updated_at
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
	if err := rows.Scan(&setting.Key, &value, &setting.UpdatedBy, &created, &updated); err != nil {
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
	conn *sql.DB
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
