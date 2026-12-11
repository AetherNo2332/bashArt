package bootstrap

import (
	"time"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/providercatalog"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/channelstore"
)

func newProviderCatalog(repo *repository.Repository, runtime *channeladmin.Runtime, dataDir string) (*channeladmin.CatalogService, error) {
	if repo == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return channeladmin.NewCatalog(channelstore.New(repo), runtime, providercatalog.NewSource(dataDir, outbound.OutboundHTTPClient(15*time.Second)))
}
