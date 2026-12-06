package identity

// Principal is minted by the authz layer, never reconstructed by consumers from
// users, bindings, command bodies, or metadata. The ID/OwnerID/Scopes fields are
// legacy compatibility during migration; new code uses Actor/Owner/Capabilities.
type Principal struct {
	ID       string   `json:"id"`
	OwnerID  string   `json:"ownerId"`
	ClientID string   `json:"clientId"`
	Role     string   `json:"role"`
	Scopes   []string `json:"scopes"`
}

func (p Principal) HasScope(scope string) bool {
	for _, allowed := range p.Scopes {
		if allowed == scope {
			return true
		}
	}
	return false
}

// OwnerScopes is deprecated compatibility for unmigrated callers. New code must
// obtain capabilities from authz and must not mint an owner-wide principal.
func OwnerScopes() []string {
	return []string{"canvas.read", "canvas.write", "resource.read", "resource.write", "generation.submit", "settings.write", "share.manage"}
}
