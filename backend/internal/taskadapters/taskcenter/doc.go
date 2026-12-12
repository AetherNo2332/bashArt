// Package taskcenter is the single query-side aggregation point for the task
// center. It consumes task.ControlPlane plus authz.ScopeRegistry and never
// reads repositories directly.
//
// Scope handling:
//   - An empty scope list means "the caller's own owner", never "all owners".
//   - Explicit scopes are resolved by authz and then narrowed with
//     authz.NarrowPrincipal before any task query.
//   - Multi-owner results are bounded and labeled with their source owner.
//
// Dependency direction is taskadapters/taskcenter -> task + authz + identity.
// This package must not import repository, database, app, handler, or consumer
// domain packages.
//
// Migration debt:
//   - SCOPE-02: this adapter is the first ScopeRegistry consumer; handler and
//     web still use the old task list path until R6c.
//   - TASKCENTER-01: handler still calls TasksWithOptions(userID, ...); R6c
//     owns the switch to this adapter.
package taskcenter
