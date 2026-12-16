package assembly

import "bashart/backend/foundation/toolapi"

// AgentToolProviders is the single explicit registration list for Agent tools.
// T25/T26 add capability/tools, capability/agentmemory and the domain
// surface/agent/tools providers here; the offline schema export reads this
// same list, so a second catalog can never drift.
//
// The list is intentionally empty until those providers land: an empty catalog
// is valid, a fabricated provider is not.
func AgentToolProviders() []toolapi.Provider {
	return []toolapi.Provider{}
}
