package adminstore

import (
	"context"

	"yingce/backend/internal/repository"
	"yingce/backend/internal/systeminfo"
)

var _ systeminfo.Store = (*Store)(nil)

func (s *Store) DatabaseRuntimeStats(ctx context.Context) (systeminfo.DatabaseRuntimeStats, error) {
	v, err := s.Repository.DatabaseRuntimeStats(ctx)
	return projectDatabaseStats(v), err
}

// projectDatabaseStats preserves partial failure facts and leaves absent
// Postgres data nil.
func projectDatabaseStats(v repository.DatabaseRuntimeStats) systeminfo.DatabaseRuntimeStats {
	out := systeminfo.DatabaseRuntimeStats{
		Driver: v.Driver, Connected: v.Connected, LatencyMs: v.LatencyMs, DatabaseBytes: v.DatabaseBytes,
		Schema: systeminfo.SchemaStatus{Current: v.Schema.Current, Expected: v.Schema.Expected, Ready: v.Schema.Ready},
		Pool:   systeminfo.DatabasePoolStats(v.Pool),
	}
	if v.Postgres != nil {
		p := systeminfo.PostgresRuntimeStats(*v.Postgres)
		out.Postgres = &p
	}
	return out
}
