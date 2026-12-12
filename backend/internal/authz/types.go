package authz

import (
	"context"
	"time"

	"yingce/backend/internal/identity"
)

// AccountStatus is a pure account status fact supplied by the authentication
// boundary. authz deliberately does not import model; adapters map the
// authenticated account status onto this type.
type AccountStatus string

const (
	AccountStatusActive   AccountStatus = "active"
	AccountStatusDisabled AccountStatus = "disabled"
)

// AccountRole is a pure account role fact supplied by the authentication
// boundary.
type AccountRole string

const (
	AccountRoleUser  AccountRole = "user"
	AccountRoleAdmin AccountRole = "admin"
	// AccountRoleAgent is reserved for the legacy Role field on agent
	// principals; it is not accepted as a user fact.
	AccountRoleAgent AccountRole = "agent"
)

// UserFacts are the authenticated facts required to mint a user principal.
// They must come from auth.CurrentUser, never from request bodies or metadata.
// Capabilities is an optional request snapshot; the factory intersects it with
// the role ceiling and denies if the intersection is empty.
type UserFacts struct {
	ID           string
	Role         AccountRole
	Status       AccountStatus
	ClientID     string
	Capabilities identity.CapabilitySet
}

// AgentFacts are the facts of an already-validated worker run grant. They must
// come from the worker grant validator, never from request fields.
type AgentFacts struct {
	WorkerID     string
	OwnerID      string
	UserID       string
	RunID        string
	Epoch        int64
	ExpiresAt    time.Time
	ClientID     string
	Capabilities identity.CapabilitySet
}

// PrincipalFactory mints principals from pure facts. Implementations must not
// read storage or call consumer code.
type PrincipalFactory interface {
	User(UserFacts) (identity.Principal, error)
	Agent(AgentFacts) (identity.Principal, error)
}

// TargetAuthorizer decides whether a principal holds capability on target.
// Implementations must return an explicit grant or a stable error; they must
// never fall back to allow when target ownership cannot be resolved.
type TargetAuthorizer interface {
	Authorize(ctx context.Context, principal identity.Principal, capability identity.Capability, target identity.ResourceRef) (identity.Grant, error)
}

// Authorizer is the authorization surface used by consumers.
type Authorizer = TargetAuthorizer

// TargetRegistry resolves a target kind to its registered authorizer. It is
// fail-closed: unregistered kinds are denied instead of receiving a default
// authorizer.
type TargetRegistry interface {
	Authorizer
	RegisterTarget(kind identity.ResourceKind, authorizer TargetAuthorizer) error
}
