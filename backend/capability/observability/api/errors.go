// axis: none

package api

import "bashart/backend/foundation/errclass"

// Classified error sentinels of the read-only snapshot. Callers match with
// errors.Is and never parse an error string; the HTTP surface maps each one to
// a status and a stable code.
var (
	// ErrUnavailable rejects a snapshot request whose collecting port was not
	// injected. Reporting a zero pool or an empty Redis projection instead would
	// present an unwired process as a healthy one.
	ErrUnavailable = errclass.NewError(errclass.ClassUnavailable, "observability.unavailable", "snapshot source is not wired")
	// ErrDatabaseUnavailable reports a failed database pool read or ping.
	ErrDatabaseUnavailable = errclass.NewError(errclass.ClassUnavailable, "observability.database.unavailable", "database statistics are unavailable")
	// ErrRedisUnavailable reports a failed Redis INFO read.
	ErrRedisUnavailable = errclass.NewError(errclass.ClassUnavailable, "observability.redis.unavailable", "redis statistics are unavailable")
)
