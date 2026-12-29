// Package internal holds pure validation and token-estimation rules for agent
// skill defaults.
package internal

import (
	"fmt"
	"strings"

	"bashart/backend/capability/skills/api"
)

// Invalid wraps a defaults validation failure under api.ErrInvalidRequest.
func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", api.ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// NormalizeScope validates global | canvas | drama | platform (empty defaults to global).
func NormalizeScope(scope string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(scope))
	if s == "" {
		return api.DefaultScopeGlobal, nil
	}
	switch s {
	case api.DefaultScopeGlobal, api.DefaultScopeCanvas, api.DefaultScopeDrama, api.DefaultScopePlatform, api.DefaultScopeHome:
		return s, nil
	default:
		return "", Invalid("unsupported agent skill defaults scope %q", scope)
	}
}

// ValidateItems checks non-empty unique skill IDs without rejecting dangling
// references (deleted skills remain preserved and surfaced as dangling).
func ValidateItems(items []api.AgentSkillDefaultInput) ([]api.AgentSkillDefaultInput, error) {
	seen := make(map[string]bool, len(items))
	out := make([]api.AgentSkillDefaultInput, 0, len(items))
	for _, it := range items {
		skillID := strings.TrimSpace(it.SkillID)
		if skillID == "" {
			return nil, Invalid("default skill_id is required")
		}
		if seen[skillID] {
			return nil, Invalid("duplicate default skill_id %q", skillID)
		}
		seen[skillID] = true
		out = append(out, api.AgentSkillDefaultInput{
			SkillID:   skillID,
			VersionID: strings.TrimSpace(it.VersionID),
			SortOrder: it.SortOrder,
			Enabled:   it.Enabled,
		})
	}
	return out, nil
}

// EstimateTokens computes a deterministic byte-based token estimate.
func EstimateTokens(byteCount int64) int64 {
	if byteCount <= 0 {
		return 0
	}
	return (byteCount + 3) / 4
}
