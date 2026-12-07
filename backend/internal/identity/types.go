package identity

import (
	"strings"
	"time"
)

// OwnerKind identifies the namespace of an OwnerScope. Only user owners exist
// today; workspace or team owners can reuse the same scope and grant shape.
type OwnerKind string

const OwnerUser OwnerKind = "user"

// OwnerScope is the canonical owner of resources and grants. It keeps the owner
// namespace and ID together instead of treating a bare user ID as ownership.
type OwnerScope struct {
	Kind OwnerKind `json:"kind"`
	ID   string    `json:"id"`
}

// Valid reports whether the scope has a non-blank kind and ID.
func (s OwnerScope) Valid() bool {
	return strings.TrimSpace(string(s.Kind)) != "" && strings.TrimSpace(s.ID) != ""
}

// ActorKind identifies the kind of acting subject.
type ActorKind string

const (
	ActorUser   ActorKind = "user"
	ActorAgent  ActorKind = "agent"
	ActorWorker ActorKind = "worker"
	ActorSystem ActorKind = "system"
)

// ActorRef identifies the acting subject without carrying account profile data.
type ActorRef struct {
	Kind ActorKind `json:"kind"`
	ID   string    `json:"id"`
}

// Valid reports whether the actor has a non-blank kind and ID.
func (a ActorRef) Valid() bool {
	return strings.TrimSpace(string(a.Kind)) != "" && strings.TrimSpace(a.ID) != ""
}

// String returns the canonical "<kind>:<id>" subject form used by grants.
func (a ActorRef) String() string {
	if !a.Valid() {
		return ""
	}
	return string(a.Kind) + ":" + a.ID
}

// Capability is a typed permission granted for a target resource.
type Capability string

const (
	CapabilityRead   Capability = "read"
	CapabilityWrite  Capability = "write"
	CapabilityManage Capability = "manage"
	CapabilityAdmin  Capability = "admin"
)

// CapabilitySet is an ordered set of capabilities with membership helpers.
type CapabilitySet []Capability

// NewCapabilitySet builds a de-duplicated set, dropping blank entries.
func NewCapabilitySet(capabilities ...Capability) CapabilitySet {
	set := make(CapabilitySet, 0, len(capabilities))
	for _, capability := range capabilities {
		if strings.TrimSpace(string(capability)) == "" || set.Has(capability) {
			continue
		}
		set = append(set, capability)
	}
	return set
}

// Has reports whether capability is present in the set.
func (s CapabilitySet) Has(capability Capability) bool {
	for _, allowed := range s {
		if allowed == capability {
			return true
		}
	}
	return false
}

// Empty reports whether the set contains no capabilities.
func (s CapabilitySet) Empty() bool {
	return len(s) == 0
}

// Valid reports whether the set is non-empty and has no blank capability.
func (s CapabilitySet) Valid() bool {
	if len(s) == 0 {
		return false
	}
	for _, capability := range s {
		if strings.TrimSpace(string(capability)) == "" {
			return false
		}
	}
	return true
}

// Intersect returns the capabilities present in both sets, de-duplicated.
func (s CapabilitySet) Intersect(allowed CapabilitySet) CapabilitySet {
	intersection := make(CapabilitySet, 0, len(s))
	for _, capability := range s {
		if !allowed.Has(capability) || intersection.Has(capability) {
			continue
		}
		intersection = append(intersection, capability)
	}
	return intersection
}

// Clone returns an independent copy of the capability set.
func (s CapabilitySet) Clone() CapabilitySet {
	if s == nil {
		return nil
	}
	clone := make(CapabilitySet, len(s))
	copy(clone, s)
	return clone
}

// ResourceKind identifies a target resource namespace registered by a consumer.
type ResourceKind string

// ResourceRef identifies a target resource without embedding consumer state.
type ResourceRef struct {
	Kind ResourceKind `json:"kind"`
	ID   string       `json:"id"`
}

// Valid reports whether the target has a non-blank kind and ID.
func (r ResourceRef) Valid() bool {
	return strings.TrimSpace(string(r.Kind)) != "" && strings.TrimSpace(r.ID) != ""
}

// Grant is the authorization decision for a subject, owner, target, and epoch.
// It is minted by authz and must not be constructed by consumers.
type Grant struct {
	ID           string        `json:"id"`
	Subject      string        `json:"subject"`
	Owner        OwnerScope    `json:"owner"`
	Target       ResourceRef   `json:"target"`
	Capabilities CapabilitySet `json:"capabilities"`
	Epoch        int64         `json:"epoch"`
	ExpiresAt    time.Time     `json:"expiresAt"`
}

// ValidAt reports whether the grant is structurally complete and unexpired.
func (g Grant) ValidAt(now time.Time) bool {
	return strings.TrimSpace(g.ID) != "" &&
		strings.TrimSpace(g.Subject) != "" &&
		g.Owner.Valid() &&
		g.Target.Valid() &&
		g.Capabilities.Valid() &&
		g.Epoch > 0 &&
		now.Before(g.ExpiresAt)
}
