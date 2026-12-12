package bootstrap

import (
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/accessstore"
)

func newGroupRuntime(repo *repository.Repository, host modelaccess.GroupHost) (*modelaccess.GroupService, error) {
	if repo == nil {
		return nil, modelaccess.ErrGroupsUnavailable
	}
	return modelaccess.NewGroupService(accessstore.New(repo), host)
}
