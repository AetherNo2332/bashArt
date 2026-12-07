// Package billing is the single entry point for billing decisions in the
// backend. Callers import this package only; subdomains such as billing/video
// stay internal to it and are re-exported here with zero-logic aliases and
// pass-through functions.
//
// Owner: the billing domain owns estimate formulas, billing DTOs and the
// reservation arithmetic. It does not own HTTP handling, repository access,
// user or task lookups, or Service methods; those stay in internal/app, which
// assembles the aggregate tokenBillingEstimate and calls into this package.
//
// This slice carries only the video Token/estimate formulas. Credit, order,
// payment and settlement subdomains are not moved yet.
package billing
