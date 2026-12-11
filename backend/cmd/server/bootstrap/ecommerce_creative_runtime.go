package bootstrap

import (
	"errors"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommerceagent/adapters"
	agentstore "yingce/backend/internal/ecommerceagent/store"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The composition root supplies the same catalog, provider and task authorities
// used elsewhere; this adapter owns persistence translation only.
func newEcommerceCreativeRuntime(repo *repository.Repository, deps ecommerceagent.CreativeDeps) (*ecommerceagent.CreativeApplication, error) {
	if repo == nil {
		return nil, errors.New("ecommerce creative repository is required")
	}
	return ecommerceagent.NewCreativeApplication(agentstore.NewCreative(repo), deps)
}

// mapEcommerceCreativeError keeps the existing bootstrap error-mapping test on
// the domain store's mapping.
func mapEcommerceCreativeError(err error) error { return agentstore.MapCreativeError(err) }

// ecommerceCreativeModels keeps the composition literal working while catalog
// projection lives in internal/ecommerceagent/adapters.
type ecommerceCreativeModels struct{ svc adapters.ModelSource }

var _ ecommerceagent.CreativeModelPort = ecommerceCreativeModels{}

func (m ecommerceCreativeModels) modelSource() (adapters.ModelSource, error) {
	host, _ := m.svc.(*Host)
	if host == nil || host.ModelRuntime == nil {
		return nil, kernel.NewAppError(503, "电商模型目录未配置")
	}
	return host, nil
}

func (m ecommerceCreativeModels) CreativeModelCatalog(actor *model.User) ([]ecommerceagent.CreativeCatalogModel, error) {
	source, err := m.modelSource()
	if err != nil {
		return nil, err
	}
	return adapters.NewCreativeModels(source).CreativeModelCatalog(actor)
}

func (m ecommerceCreativeModels) CreativeDefaultVisionModels() ([]ecommerceagent.CreativeCatalogModel, error) {
	source, err := m.modelSource()
	if err != nil {
		return nil, err
	}
	return adapters.NewCreativeModels(source).CreativeDefaultVisionModels()
}

func (m ecommerceCreativeModels) CreativeChannelMatches(id string, vision bool) (bool, error) {
	source, err := m.modelSource()
	if err != nil {
		return false, err
	}
	return adapters.NewCreativeModels(source).CreativeChannelMatches(id, vision)
}
