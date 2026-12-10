// Package authz is the single place that mints identity.Principal values and
// decides whether a principal may act on a target resource.
//
// The package is storage-free: callers pass facts gathered at the
// authentication boundary or from an already-validated worker grant. It never
// reads repositories, databases, task state, or consumer domain state.
//
// Consumers must not construct principals, owner scopes, capabilities, or
// grants themselves, and must not install local fallback authorizers. Empty,
// unregistered, mismatched, expired, or failed authorization input always
// denies. This package must not import repository, database, app, task, or
// consumer domain packages.
package authz
