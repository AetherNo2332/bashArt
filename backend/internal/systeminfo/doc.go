// Package systeminfo owns the read-only host metrics snapshot used by the
// admin system performance endpoint: host identity fields, memory, disk and
// Redis pool DTOs plus the per-platform disk and memory collectors.
//
// Non-goals: this package performs no authorization, no database or Redis
// queries, no HTTP wiring and no cache clearing. Runtime cache inspection and
// mutation stay in cmd/server/bootstrap, which owns the Service coordinator. The
// process uptime clock also stays with the Service lifetime.
package systeminfo
