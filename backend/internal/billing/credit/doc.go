// Package credit owns credit policy, wallet-facing DTOs, redemption values and
// credit arithmetic. It is an internal subpackage of internal/billing and must
// not import app, handler, service or repository.
//
// Owner: the billing domain.
// Non-goals: HTTP handling, administrator authorization, storage transactions
// and task orchestration.
package credit
