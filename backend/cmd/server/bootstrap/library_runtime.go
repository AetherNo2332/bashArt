package bootstrap

import (
	libraryapp "yingce/backend/internal/assets/library/application"
	projectadapters "yingce/backend/internal/project/adapters"
	"yingce/backend/internal/repository"
	librarystore "yingce/backend/internal/repository/librarystore"
)

func newLibraryRuntime(repo *repository.Repository, svc *Host) (*libraryapp.Service, error) {
	if repo == nil || svc == nil {
		return nil, libraryapp.ErrUnavailable
	}
	return libraryapp.New(librarystore.New(repo), projectadapters.NewLibraryProjection(svc.ProjectRuntime), svc.ResourceStorageLocker())
}
