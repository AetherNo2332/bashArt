package authz

import (
	"strings"
	"time"

	"yingce/backend/internal/identity"
)

var (
	userCapabilityCeiling = identity.NewCapabilitySet(
		identity.CapabilityRead,
		identity.CapabilityWrite,
	)
	adminCapabilityCeiling = identity.NewCapabilitySet(
		identity.CapabilityRead,
		identity.CapabilityWrite,
		identity.CapabilityManage,
		identity.CapabilityAdmin,
	)
	agentCapabilityCeiling = identity.NewCapabilitySet(
		identity.CapabilityRead,
		identity.CapabilityWrite,
	)
)

// Factory is the storage-free PrincipalFactory implementation.
type Factory struct {
	now func() time.Time
}

// NewFactory returns a factory using the system clock.
func NewFactory() *Factory {
	return &Factory{now: time.Now}
}

// User mints a principal for an authenticated account. Disabled or unknown
// statuses are denied, and requested capabilities are trimmed to the role
// ceiling.
func (f *Factory) User(facts UserFacts) (identity.Principal, error) {
	if f == nil {
		return identity.Principal{}, ErrFactoryUnavailable
	}
	if strings.TrimSpace(facts.ID) == "" {
		return identity.Principal{}, ErrInvalidUserFacts
	}
	if facts.Role != AccountRoleUser && facts.Role != AccountRoleAdmin {
		return identity.Principal{}, ErrInvalidUserFacts
	}
	if facts.Status != AccountStatusActive {
		return identity.Principal{}, ErrAccountNotActive
	}
	ceiling := userCapabilityCeiling
	if facts.Role == AccountRoleAdmin {
		ceiling = adminCapabilityCeiling
	}
	capabilities, err := permittedCapabilities(facts.Capabilities, ceiling, true)
	if err != nil {
		return identity.Principal{}, err
	}
	return identity.Principal{
		ID:           facts.ID,
		OwnerID:      facts.ID,
		ClientID:     facts.ClientID,
		Role:         string(facts.Role),
		Actor:        identity.ActorRef{Kind: identity.ActorUser, ID: facts.ID},
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: facts.ID},
		Capabilities: capabilities,
	}, nil
}

// Agent mints a principal for a validated worker run grant. The actor is the
// run, never the human owner, and expired or incomplete facts are denied.
func (f *Factory) Agent(facts AgentFacts) (identity.Principal, error) {
	if f == nil {
		return identity.Principal{}, ErrFactoryUnavailable
	}
	if strings.TrimSpace(facts.WorkerID) == "" ||
		strings.TrimSpace(facts.OwnerID) == "" ||
		strings.TrimSpace(facts.UserID) == "" ||
		strings.TrimSpace(facts.RunID) == "" ||
		facts.Epoch <= 0 {
		return identity.Principal{}, ErrInvalidAgentFacts
	}
	if facts.ExpiresAt.IsZero() || !f.currentTime().Before(facts.ExpiresAt) {
		return identity.Principal{}, ErrGrantExpired
	}
	capabilities, err := permittedCapabilities(facts.Capabilities, agentCapabilityCeiling, false)
	if err != nil {
		return identity.Principal{}, err
	}
	return identity.Principal{
		ID:           "agent:" + facts.RunID,
		OwnerID:      facts.OwnerID,
		ClientID:     facts.ClientID,
		Role:         string(AccountRoleAgent),
		Actor:        identity.ActorRef{Kind: identity.ActorAgent, ID: facts.RunID},
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: facts.OwnerID},
		Capabilities: capabilities,
	}, nil
}

func (f *Factory) currentTime() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

// permittedCapabilities trims requested capabilities to the ceiling. When the
// request is empty, an optional request receives the ceiling and a required
// request is denied.
func permittedCapabilities(requested, ceiling identity.CapabilitySet, optional bool) (identity.CapabilitySet, error) {
	if requested.Empty() {
		if optional {
			return ceiling.Clone(), nil
		}
		return nil, ErrInvalidCapability
	}
	if !requested.Valid() {
		return nil, ErrInvalidCapability
	}
	trimmed := requested.Intersect(ceiling)
	if trimmed.Empty() {
		return nil, ErrCapabilityNotAllowed
	}
	return trimmed, nil
}
