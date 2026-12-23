// axis: identity.api.principal | root: Principal

package api

import (
	"bashart/backend/foundation/identity"
)

// The permission ladder, the resolved principal and the access request are one
// invariant: one authorization decision reads all three. The three shapes are
// declared once in foundation/identity so a
// consumer domain can name them without an api→api import edge.

// Capability is the single permission axis of a principal. The four values are
// ranked read < write < manage < admin; a principal may only show the ladder up
// to the ceiling its role earned, and a request may never ask above it.
//
// The value type and its vocabulary are declared once in foundation/identity so
// consumer domains can name the same shapes without an api→api import edge.
type Capability = identity.Capability

// Principal is the resolved authorization subject. Declared in
// foundation/identity so consumer domains can name it without an api→api edge.
type Principal = identity.Principal

// AccessRequest names the target scope a principal wants to reach. Kind,
// Capability and Owners are the single-decision shape read by Authorize.
//
// The remaining fields are the control-grant binding shape read by
// IssueControlGrant, VerifyControlGrant and RevokeControlGrant: the target
// identity (Kind + TargetID), the owning account (OwnerUserID), the target's
// ownership epoch and the read/write capability set the grant carries.
// Authorize ignores them, so adding a binding never widens the existing
// decision.
type AccessRequest = identity.AccessRequest
