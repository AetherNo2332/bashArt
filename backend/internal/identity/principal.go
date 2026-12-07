package identity

// Principal is minted by the authz layer, never reconstructed by consumers from
// user IDs, bindings, command bodies, metadata, cookies, or persisted rows.
// ID/OwnerID/Role/Scopes are legacy compatibility during migration; new code
// reads Actor/Owner/Capabilities and treats the legacy fields as aliases only.
type Principal struct {
	ID       string   `json:"id"`
	OwnerID  string   `json:"ownerId"`
	ClientID string   `json:"clientId"`
	Role     string   `json:"role"`
	Scopes   []string `json:"scopes"`

	Actor        ActorRef      `json:"actor,omitempty"`
	Owner        OwnerScope    `json:"owner,omitempty"`
	Capabilities CapabilitySet `json:"capabilities,omitempty"`
}

// Subject returns the canonical grant subject ("<actor-kind>:<actor-id>"), or
// the legacy ID for an unmigrated principal without an Actor. Target authorizers
// must return a Grant whose Subject equals this value.
func (p Principal) Subject() string {
	if p.Actor.Valid() {
		return p.Actor.String()
	}
	return p.ID
}

// HasCapability reports whether the authz-minted capability snapshot contains
// capability. Legacy Scopes are deliberately not consulted.
func (p Principal) HasCapability(capability Capability) bool {
	return p.Capabilities.Has(capability)
}

// HasScope reports legacy scope membership for unmigrated consumers. New code
// must use HasCapability with a capability minted by authz.
func (p Principal) HasScope(scope string) bool {
	for _, allowed := range p.Scopes {
		if allowed == scope {
			return true
		}
	}
	return false
}

// OwnerScopes is legacy compatibility for unmigrated callers. New code must
// obtain capabilities from authz and must not mint an owner-wide principal.
//
// Deprecated: consumers must not call this to construct principals, owner
// scopes, capabilities, or grants. Migrated call sites must receive them from
// authz and fail closed when unavailable.
func OwnerScopes() []string {
	return []string{"canvas.read", "canvas.write", "resource.read", "resource.write", "generation.submit", "settings.write", "share.manage"}
}
