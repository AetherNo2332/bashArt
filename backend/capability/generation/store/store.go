// Package store is the small SQL adapter for generation_capability_cache. The
// generation engine itself is stateless; this cache only persists immutable
// capability-profile projections supplied by a trusted consumer.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/generation/api"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect selects placeholder numbering. It is the shared pure
// foundation/sqltext vocabulary, aliased here so this store's Deps surface keeps
// its package-local name.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Deps is the store dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
}

// S is the SQL adapter.
type S struct {
	db      tx.DB
	dialect Dialect
}

// New validates and freezes the adapter.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("generation/store: Deps.DB is required")
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, fmt.Errorf("generation/store: unsupported dialect %q", dialect)
	}
	return &S{db: deps.DB, dialect: dialect}, nil
}

func (s *S) rebind(statement string) string {
	return sqltext.Rebind(statement, string(s.dialect))
}

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// Put stores one immutable capability profile projection.
func (s *S) Put(ctx context.Context, profile api.CachedProfile) error {
	_, err := s.db.Exec(ctx, s.rebind(`INSERT INTO generation_capability_cache
		(id, capability, capability_version, spec_json, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (capability, capability_version) DO UPDATE SET
		spec_json=excluded.spec_json, created_at=excluded.created_at`),
		profile.ID, profile.Capability, profile.CapabilityVersion, profile.SpecJSON, ts(profile.CreatedAt))
	return err
}

// Get reads one profile by capability and version.
func (s *S) Get(ctx context.Context, capability string, version int64) (api.CachedProfile, error) {
	rows, err := s.db.Query(ctx, s.rebind(`SELECT id, capability, capability_version, spec_json, created_at
		FROM generation_capability_cache WHERE capability=? AND capability_version=?`), capability, version)
	if err != nil {
		return api.CachedProfile{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.CachedProfile{}, err
		}
		return api.CachedProfile{}, api.ErrCacheMiss
	}
	return scanProfile(rows)
}

// Latest reads the highest-version profile for a capability.
func (s *S) Latest(ctx context.Context, capability string) (api.CachedProfile, error) {
	rows, err := s.db.Query(ctx, s.rebind(`SELECT id, capability, capability_version, spec_json, created_at
		FROM generation_capability_cache WHERE capability=?
		ORDER BY capability_version DESC, created_at DESC LIMIT 1`), capability)
	if err != nil {
		return api.CachedProfile{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.CachedProfile{}, err
		}
		return api.CachedProfile{}, api.ErrCacheMiss
	}
	return scanProfile(rows)
}

func scanProfile(rows tx.Rows) (api.CachedProfile, error) {
	var profile api.CachedProfile
	var created string
	if err := rows.Scan(&profile.ID, &profile.Capability, &profile.CapabilityVersion, &profile.SpecJSON, &created); err != nil {
		return api.CachedProfile{}, err
	}
	parsed, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return api.CachedProfile{}, err
	}
	profile.CreatedAt = parsed.UTC()
	return profile, nil
}

var _ api.ProfileCache = (*S)(nil)

// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md).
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

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction: commit only when fn returns nil,
// rollback otherwise. The closure receives the neutral transaction view.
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

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx = (*sqlTx)(nil)
	_ tx.DB = (*sqlDB)(nil)
)
