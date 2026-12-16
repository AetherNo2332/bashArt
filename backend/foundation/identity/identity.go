// Package identity is the business-neutral identity vocabulary shared by every
// domain that authorizes an action. It holds only pure value types and the
// capability ladder constants: no ports, no clock, no IO, no policy decision.
//
// Why this lives in foundation/ (not capability/identity/api): the G2 contract
// edge forbids one domain's api/ from importing another domain's api/. A consumer
// domain (e.g. modules/canvas) must be able to name Principal / AccessRequest /
// Capability in its own contract without an illegal api→api edge. Placing the
// shared DTOs here lets both capability/identity/api and modules/canvas/api
// alias to one definition, so an identity.Module satisfies a consumer's
// Authorizer port by plain structural typing — no translation adapter.
//
// The owner of minting, validation and fail-closed decisions remains
// capability/identity; this package only names the shapes those decisions use.
package identity

import "time"

// Capability is one permission axis of a principal. The four values are ranked
// read < write < manage < admin; the ranking itself is enforced by the owning
// capability, not here — these are just the vocabulary values.
type Capability string

// The capability ladder. It is the single declaration of these values: the
// identity capability and consuming domains both alias to these constants,
// so the literals "read"/"write"/... exist in exactly one place.
const (
	CapRead   Capability = "read"
	CapWrite  Capability = "write"
	CapManage Capability = "manage"
	CapAdmin  Capability = "admin"
)

// Principal is the resolved authorization subject. It is the full shape minted
// by the identity capability; a consumer never constructs one from request data.
type Principal struct {
	UserID       string       `json:"user_id"`
	SessionID    string       `json:"session_id,omitempty"`
	OwnerKind    string       `json:"owner_kind"`
	Actor        string       `json:"actor"`
	Role         string       `json:"role"`
	Status       string       `json:"status"`
	Capabilities []Capability `json:"capabilities"`
	IssuedAt     time.Time    `json:"issued_at"`
	ExpiresAt    time.Time    `json:"expires_at"`
}

// AccessRequest names the target scope a principal wants to reach. Kind,
// Capability and Owners are the single-decision shape read by Authorize.
//
// The remaining fields are the control-grant binding shape; Authorize ignores
// them, so adding a binding never widens the decision.
type AccessRequest struct {
	Kind       string     `json:"kind"`
	Capability Capability `json:"capability"`
	Owners     []string   `json:"owners"`

	TargetID string `json:"target_id,omitempty"`
	// OwnerUserID is the account that owns the target (control-grant binding).
	OwnerUserID string `json:"owner_user_id,omitempty"`
	// Epoch is the target's ownership epoch; zero and negative are refused.
	Epoch int64 `json:"epoch,omitempty"`
	// Capabilities is the set a control grant carries or requires.
	Capabilities []Capability `json:"capabilities,omitempty"`
}
