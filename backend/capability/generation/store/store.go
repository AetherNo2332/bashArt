// Package store is the small SQL adapter for generation_capability_cache. The
// generation engine itself is stateless; this cache only persists immutable
// capability-profile projections supplied by a trusted consumer.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"bashart/backend/capability/generation/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Deps is the store dependency statement.
type Deps struct {
	DB tx.DB
}

// S is the SQL adapter.
type S struct {
	db tx.DB
}

// New validates and builds the adapter. The dialect is frozen by sqldb.Open on
// the injected handle; the store no longer carries or validates a dialect itself.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("generation/store: Deps.DB is required")
	}
	return &S{db: deps.DB}, nil
}

// Put stores one immutable capability profile projection.
func (s *S) Put(ctx context.Context, profile api.CachedProfile) error {
	spec, err := json.Marshal(profile.Spec)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO generation_capability_cache
		(id, capability, capability_version, spec_json, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (capability, capability_version) DO UPDATE SET
		spec_json=excluded.spec_json, created_at=excluded.created_at`,
		profile.ID, profile.Capability, profile.CapabilityVersion, string(spec), sqldb.TimeText(profile.CreatedAt))
	return err
}

// Get reads one profile by capability and version.
func (s *S) Get(ctx context.Context, capability string, version int64) (api.CachedProfile, error) {
	rows, err := s.db.Query(ctx, `SELECT id, capability, capability_version, spec_json, created_at
		FROM generation_capability_cache WHERE capability=? AND capability_version=?`, capability, version)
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
	rows, err := s.db.Query(ctx, `SELECT id, capability, capability_version, spec_json, created_at
		FROM generation_capability_cache WHERE capability=?
		ORDER BY capability_version DESC, created_at DESC LIMIT 1`, capability)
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
	var specRaw, created string
	if err := rows.Scan(&profile.ID, &profile.Capability, &profile.CapabilityVersion, &specRaw, &created); err != nil {
		return api.CachedProfile{}, err
	}
	if trimmed := strings.TrimSpace(specRaw); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &profile.Spec); err != nil {
			return api.CachedProfile{}, err
		}
	}
	parsed, err := sqldb.ParseTimeText(created)
	if err != nil {
		return api.CachedProfile{}, err
	}
	profile.CreatedAt = parsed.UTC()
	return profile, nil
}

var _ api.ProfileCache = (*S)(nil)
