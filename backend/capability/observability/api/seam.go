// axis: none

package api

// Seam value shapes of the observability read ports. They are port payloads, not
// wire DTOs: they carry no json tags and never reach the generated TS artifact.
// They live outside deps.go on purpose — deps.go holds only the declared port
// interfaces and the Deps statement, while a seam value must stay nameable by
// the capability's own invariant subpackage that projects it (guard G3).

// seam: observability/redis INFO read — raw reply text plus command round trip
type RedisInfo struct {
	// Text is the raw INFO reply. The projection stays in the capability.
	Text string
	// LatencyMs is the measured round trip of the INFO command, at least 1 when
	// the read succeeded.
	LatencyMs int64
}

// seam: observability/schema migration state — applied and expected version sets
type SchemaVersions struct {
	// Applied is the version set recorded as applied, in applied order.
	Applied []string
	// Expected is the version set this binary ships.
	Expected []string
}
