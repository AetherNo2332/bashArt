package assembly

import (
	"bashart/backend/capability/agent/tasklease"
	"bashart/backend/capability/task"
	"bashart/backend/foundation/toolapi"
)

// The concrete Task module is the production implementation of the agent
// task-lease consumer port. This compile-time assertion is the only place the
// adapter names the implementation; no capability/agent code imports task.
var _ tasklease.Tasks = (*task.Module)(nil)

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
