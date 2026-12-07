// Package billing is the single entry point for billing decisions in the
// backend. Callers import this package only; subdomains such as billing/video
// stay internal to it and are re-exported here with zero-logic aliases and
// pass-through functions.
//
// Owner: the billing domain owns estimate formulas, credit and wallet DTOs,
// order drafts, ledger transition rules and reservation arithmetic.
//
// Non-goals: HTTP handling, repository implementations, user or task lookups,
// consumer retry orchestration and payment-provider integration. Nested
// credit/order/video packages are implementation details; callers import this
// facade only.
package billing
