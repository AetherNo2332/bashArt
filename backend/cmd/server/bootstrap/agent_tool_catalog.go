package bootstrap

import (
	agentregistry "yingce/backend/internal/agent/registry"
	agentskill "yingce/backend/internal/agent/skill"
)

// ToolCatalog compiles the real domain schemas without constructing a Host,
// opening a repository, starting workers, or installing a process-global catalog.
func ToolCatalog() (*agentregistry.Catalog, error) {
	return agentregistry.NewCatalog(cloudAgentCatalogSchemas, agentskill.ReadToolSchema(piNativeSkillReadMaxRunes))
}
