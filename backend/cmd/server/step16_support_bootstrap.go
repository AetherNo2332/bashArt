package main

import (
	"fmt"

	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

// prepareStep16Support runs after project/channel composition and before routes.
// Build both owners before publishing either; retries retain installed instances.
func prepareStep16Support(repo *repository.Repository, svc *service.Service, dataDir string) error {
	if repo == nil || svc == nil || svc.HostRepository() != repo {
		return fmt.Errorf("support bootstrap: %w", libraryapp.ErrUnavailable)
	}
	if svc.ProjectRuntime == nil {
		return fmt.Errorf("support project dependency: %w", libraryapp.ErrUnavailable)
	}
	if svc.ChannelRuntime == nil || svc.ChannelRuntime.Legacy == nil {
		return fmt.Errorf("support channel dependency: %w", channeladmin.ErrRuntimeUnavailable)
	}
	library := svc.LibraryApplication
	if library == nil {
		var err error
		library, err = newStep16LibraryRuntime(repo, svc)
		if err != nil {
			return fmt.Errorf("asset library bootstrap: %w", err)
		}
	}
	catalog := svc.ProviderCatalogApplication
	if catalog == nil {
		var err error
		catalog, err = newStep16ProviderCatalog(repo, svc.ChannelRuntime, dataDir)
		if err != nil {
			return fmt.Errorf("provider catalog bootstrap: %w", err)
		}
	}
	svc.LibraryApplication, svc.ProviderCatalogApplication = library, catalog
	return nil
}
