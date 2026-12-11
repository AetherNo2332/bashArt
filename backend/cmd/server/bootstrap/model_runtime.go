package bootstrap

import (
	"time"

	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/modelstore"
)

func newModelRuntime(repo *repository.Repository, coordinator *platform.Coordinator, deps logicalmodel.RuntimeDependencies) (*logicalmodel.Runtime, error) {
	if repo == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	deps.Store = modelstore.New(repo)
	deps.VersionCache = platform.NewBoundedReadCache[string, int64](1, 1024, 1, 250*time.Millisecond)
	deps.Coordinator = logicalmodel.NewPlatformCoordinator(coordinator)
	return logicalmodel.NewRuntime(deps)
}
