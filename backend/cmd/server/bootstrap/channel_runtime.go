package bootstrap

import (
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/channeladmin/adapters"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/channelstore"
)

func newChannelRuntime(repo *repository.Repository, registry protocol.ProtocolRegistryPort, routes channeladmin.RouteCatalogInvalidator, legacyDeps channeladmin.Deps, modelTests channeladmin.ModelTestPort, catalog channeladmin.CatalogHTTPPort) (*channeladmin.Runtime, error) {
	if repo == nil || registry == nil || routes == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	legacy := channeladmin.New(repo, legacyDeps)
	return channeladmin.NewRuntime(legacy, channeladmin.RuntimeDependencies{
		Store: channelstore.NewRuntimeStore(repo), Registry: registry, Routes: routes,
		ModelTests: modelTests, Catalog: catalog,
		Pricing: adapters.PricingValidator{}, ScreenSpec: adapters.ScreenSpecNormalizer{},
	})
}
