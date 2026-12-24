// axis: none

package api

import (
	"context"
	"time"
)

// DatabaseProbe reads the connection pool of the process database handle. The
// composition root implements it over its own *sql.DB; the capability never sees
// database/sql, a driver type or a pool implementation.
type DatabaseProbe interface {
	// DatabaseStats returns the cumulative pool counters plus one ping round
	// trip. A failed ping is an error: the snapshot never reports a zero pool as
	// healthy.
	DatabaseStats(ctx context.Context) (DatabaseStats, error)
}

// RedisProbe reads the raw INFO reply of the process Redis server. The text is
// evidence, not a DTO: the projection belongs to the capability, so the adapter
// runs exactly one command and a test can replay a recorded reply.
type RedisProbe interface {
	// RedisInfo returns the `INFO` reply text (server, clients, memory and stats
	// sections). An unreachable server is an error, never an empty reply.
	RedisInfo(ctx context.Context) (string, error)
}

// RedisRuntimeStats is the optional richer read port of the Redis axis. It is
// the extension of RedisProbe over the RESP client: the adapter supplies the
// DBSize read and the client pool counters, while the capability never imports
// the driver or its pool type. A probe that implements no such read leaves the
// key count and pool counters at zero; it never fabricates them.
type RedisRuntimeStats interface {
	// RedisKeys returns the number of keys in the configured logical database
	// (DBSize).
	RedisKeys(ctx context.Context) (int64, error)
	// RedisPool returns the cumulative client pool counters.
	RedisPool(ctx context.Context) (RedisPoolStats, error)
}

// Deps is the complete dependency statement of the observability capability:
// the two read-only probes, the optional Redis runtime read, the static build
// summary, the process start instant and the clock. There is no option bag and no
// post-construction injection.
//
// Both probes are optional: a nil probe means that axis is not wired, and the
// snapshot answers with the classified ErrUnavailable instead of reporting
// zeros as if the backend were healthy.
type Deps struct {
	Database DatabaseProbe
	Redis    RedisProbe
	// RedisRuntime is the optional pool/DBSize read over the Redis axis. Nil
	// means the adapter exposes no such read; the counters stay zero.
	RedisRuntime RedisRuntimeStats
	// Build is the static build and wiring summary.
	Build BuildSummary
	// StartedAt is the process start instant used for the uptime. A zero value
	// means "the moment New ran".
	StartedAt time.Time
	// Now is the clock of collected_at. Required, so a test reads a fixed
	// timestamp instead of the wall clock.
	Now func() time.Time
}
