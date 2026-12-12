package bootstrap

import (
	agentapp "yingce/backend/internal/ecommerceagent/application"
	agentstore "yingce/backend/internal/ecommerceagent/store"
	"yingce/backend/internal/repository"
)

func newEcommerceAgentRuntime(repo *repository.Repository, deps agentapp.Dependencies) (*agentapp.Runtime, error) {
	if repo == nil {
		return nil, agentapp.ErrUnavailable
	}
	deps.Store = agentstore.New(repo)
	return agentapp.New(deps)
}

// ecommerceAgentRepositoryHook keeps the bootstrap-facing TaskCreateHook factory
// while the transaction-scoped binding store lives in the domain package.
func ecommerceAgentRepositoryHook(hook agentapp.BindingHook) repository.TaskCreateHook {
	return agentstore.NewTaskCreateHook(hook)
}
