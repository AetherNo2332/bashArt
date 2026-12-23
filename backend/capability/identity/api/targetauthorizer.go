// axis: identity.api.target-authorizer | root: TargetAuthorizer

package api

import (
	"context"
)

// TargetAuthorizer is the one place that answers "may this principal touch this
// target" and that issues, verifies and revokes the control grants a consumer
// presents for a later target operation. It is fail-closed: anything it does
// not explicitly recognise is a denial.
//
// A control grant is a 24-hour HMAC bearer token bound to one target identity
// (Kind + TargetID), its owner account (OwnerUserID), the target's ownership
// epoch and a non-empty subset of the read/write capabilities. It is unrelated
// to the five-minute, one-shot worker grants of WorkerGrantManager: verifying a
// control grant never spends a nonce and may be repeated. The owning entity of
// a target is resolved by the consuming domain before it calls these methods;
// identity only authenticates the principal and enforces the bindings it is
// given.
type TargetAuthorizer interface {
	Authorize(ctx context.Context, principal Principal, request AccessRequest) error
	// IssueControlGrant mints a control grant. It first runs the same
	// fail-closed Authorize decision as for any target request (live active
	// user principal, registered target kind, capability ceiling), then
	// requires OwnerUserID == principal.UserID, Owners empty or naming only the
	// principal, a non-empty TargetID, Epoch > 0 and a non-empty Capabilities
	// set drawn from {read, write} (an empty set is derived from Capability).
	// The lifetime is fixed at 24 hours; a caller cannot ask for a longer one.
	IssueControlGrant(ctx context.Context, principal Principal, request AccessRequest) (Grant, error)
	// VerifyControlGrant authenticates raw as a control grant and binds it to
	// expected: the bearer subject and OwnerUserID must both equal
	// expected.OwnerUserID, and TargetKind, TargetID and Epoch must equal
	// expected.Kind, expected.TargetID and expected.Epoch. expected.Capability
	// (when set) and every entry of expected.Capabilities must be carried by
	// the grant. It rejects an unknown or rotated-out key, a bad signature, a
	// non-control kind, a malformed, expired or future-issued token, a
	// revoked grant (including an unreadable revocation ledger), and an owner
	// account that is no longer active. A valid grant verifies repeatedly:
	// nonces are not consumed. Claims is zero on error.
	VerifyControlGrant(ctx context.Context, raw string, expected AccessRequest) (Claims, error)
	// RevokeControlGrant records a revocation marker for the grant raw. The
	// token must verify against expected first; an already expired or already
	// revoked grant is an idempotent nil for an authorised actor. Only the
	// grant's subject/owner or an administrator (Role "admin" or an admin
	// capability) may revoke; anyone else is denied. A revocation that cannot
	// be recorded is returned as an error (fail-closed), never reported as
	// success.
	RevokeControlGrant(ctx context.Context, actor Principal, expected AccessRequest, raw string) error
}
