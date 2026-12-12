// Package systeminfo owns the admin system performance snapshot: host identity
// fields, memory, disk and Redis pool DTOs, the per-platform collectors, and
// the coordinator adapter that reads and clears safe runtime caches.
//
// Non-goals: this package performs no authorization and no HTTP wiring. The
// process uptime clock stays with the Service lifetime, and the adapter never
// creates a second coordinator: it projects the runtime-owned source.
package systeminfo
