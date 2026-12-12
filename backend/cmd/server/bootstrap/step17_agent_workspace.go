package bootstrap

import (
	agentworkspace "yingce/backend/internal/agent/workspace"
	agentworkspacestore "yingce/backend/internal/agent/workspace/store"
	"yingce/backend/internal/repository"
)

func newStep17AgentWorkspace(repo *repository.Repository) (*agentworkspace.Service, error) {
	return agentworkspacestore.NewService(repo)
}
