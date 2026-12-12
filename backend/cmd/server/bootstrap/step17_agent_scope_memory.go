package bootstrap

import (
	"yingce/backend/internal/agent/scopememory"
	scopememorystore "yingce/backend/internal/agent/scopememory/store"
	"yingce/backend/internal/repository"
)

func newStep17AgentScopeMemory(repo *repository.Repository) (*scopememory.Service, error) {
	return scopememorystore.NewService(repo)
}
