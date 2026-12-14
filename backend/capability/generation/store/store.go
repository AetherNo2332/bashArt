// Package store is the small SQL adapter for generation_capability_cache. The
// generation engine itself is stateless; this cache only persists immutable
// capability-profile projections supplied by a trusted consumer.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/generation/api"
)

// Dialect selects placeholder numbering.
type Dialect string

const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// Deps is the store dependency statement.
type Deps struct {
	DB      *sql.DB
	Dialect Dialect
}

// S is the SQL adapter.
type S struct {
	db      *sql.DB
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
	if s.dialect != Postgres {
		return statement
	}
	var out strings.Builder
	index := 1
	for i := 0; i < len(statement); i++ {
		if statement[i] == '?' {
			out.WriteString(fmt.Sprintf("$%d", index))
			index++
		} else {
			out.WriteByte(statement[i])
		}
	}
	return out.String()
}

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// Put stores one immutable capability profile projection.
func (s *S) Put(ctx context.Context, profile api.CachedProfile) error {
	_, err := s.db.ExecContext(ctx, s.rebind(`INSERT INTO generation_capability_cache
		(id, capability, capability_version, spec_json, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (capability, capability_version) DO UPDATE SET
		spec_json=excluded.spec_json, created_at=excluded.created_at`),
		profile.ID, profile.Capability, profile.CapabilityVersion, profile.SpecJSON, ts(profile.CreatedAt))
	return err
}

// Get reads one profile by capability and version.
func (s *S) Get(ctx context.Context, capability string, version int64) (api.CachedProfile, error) {
	rows, err := s.db.QueryContext(ctx, s.rebind(`SELECT id, capability, capability_version, spec_json, created_at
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
	rows, err := s.db.QueryContext(ctx, s.rebind(`SELECT id, capability, capability_version, spec_json, created_at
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

func scanProfile(rows *sql.Rows) (api.CachedProfile, error) {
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
