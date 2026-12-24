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
	"encoding/json"
	"errors"
	"fmt"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement.
type Deps struct {
	DB tx.DB
}

// S is the system_settings store. Its only state is the injected port, so one
// value serves every request concurrently.
type S struct {
	db tx.DB
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("policysettings/store: Deps.DB is required")

// New validates the port. The dialect is frozen by sqldb.Open on the injected
// handle; the store no longer carries or validates a dialect itself.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB}, nil
}

// Get reads one row. ok=false means the key has no row; a value_json that is not
// valid JSON is returned verbatim, because refusing to parse it is the typed
// reader's job (it fails closed instead of yielding a zero value).
func (s *S) Get(ctx context.Context, key string) (api.Setting, bool, error) {
	return s.getWith(ctx, s.db, key)
}

func (s *S) getWith(ctx context.Context, q tx.Tx, key string) (api.Setting, bool, error) {
	rows, err := q.Query(ctx, getSQL, key)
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
			affected, err = txn.Exec(ctx, insertOnlySQL,
				setting.Key,
				string(setting.Value),
				setting.UpdatedBy,
				sqldb.TimeText(setting.CreatedAt),
				sqldb.TimeText(setting.UpdatedAt),
			)
		} else {
			affected, err = txn.Exec(ctx, updateCASSQL,
				string(setting.Value),
				setting.UpdatedBy,
				sqldb.TimeText(setting.UpdatedAt),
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

// Delete removes one row and runs the caller's audit callback in the same
// transaction. A missing row reports ErrMissingKey; the callback failure rolls
// the deletion back. The row is gone before the callback runs, matching the
// Set transaction shape.
func (s *S) Delete(ctx context.Context, key string, then func(tx.Tx) error) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, deleteSQL, key)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrMissingKey
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
}

// Seed inserts a default row only when the key is absent. An existing row is
// never updated: an administrator's value always wins over the default. The
// boolean reports whether a row was inserted.
func (s *S) Seed(ctx context.Context, setting api.Setting) (bool, error) {
	affected, err := s.db.Exec(ctx, seedSQL,
		setting.Key,
		string(setting.Value),
		setting.UpdatedBy,
		sqldb.TimeText(setting.CreatedAt),
		sqldb.TimeText(setting.UpdatedAt),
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
	rows, err := s.db.Query(ctx, snapshotSQL(len(keys)), args...)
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

	// deleteSQL backs the appearance reset axis only: it removes the row so the
	// typed reader fails closed to the empty appearance instead of reading a
	// stale default.
	deleteSQL = `DELETE FROM system_settings WHERE key = ?`
)

// snapshotSQL builds the multi-key read; the placeholder count is the only thing
// that varies, so the statement is never concatenated from user input.
func snapshotSQL(keys int) string {
	return `SELECT key, value_json, updated_by, created_at, updated_at, revision
	FROM system_settings WHERE key IN (` + sqltext.Placeholders(keys) + `)`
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
	createdAt, err := sqldb.ParseTimeText(created)
	if err != nil {
		return api.Setting{}, err
	}
	updatedAt, err := sqldb.ParseTimeText(updated)
	if err != nil {
		return api.Setting{}, err
	}
	setting.CreatedAt = createdAt
	setting.UpdatedAt = updatedAt
	return setting, nil
}
