// Package order owns order-level estimates, immutable drafts, billing review
// summaries, auto-refund rules and the ledger state machine. It is an internal
// subpackage of internal/billing and talks to persistence only through narrow
// ports.
//
// Owner: the billing domain.
// Non-goals: task retry orchestration, HTTP handling, administrator
// authorization and direct repository access.
package order
