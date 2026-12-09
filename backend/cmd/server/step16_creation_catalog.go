package main

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/analytics"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/service"
)

type step16CreationCatalog struct{ svc *service.Service }

// CreationModelCatalog projects the existing group-filtered model catalogs;
// visibility, pricing and capability matching remain owned by ModelRuntime.
func (h step16CreationCatalog) CreationModelCatalog(userID string, capability cp.Capability) (cp.ModelCatalog, error) {
	s := h.svc
	if s == nil || s.ModelRuntime == nil {
		return cp.ModelCatalog{}, cpapp.ErrApplicationUnavailable
	}
	access, err := s.ModelUserAccess(userID)
	if err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	intent, err := json.Marshal(&logicalmodel.Intent{Capability: string(capability)})
	if err != nil {
		return cp.ModelCatalog{}, err
	}
	raw, err := s.ModelRuntime.PublicSystemChannelCatalogStateRaw(access, intent)
	if err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	channels, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	catalog := cp.ModelCatalog{Models: []cp.ModelOption{}}
	for _, channel := range channels.Channels {
		for _, item := range channel.Models {
			if analytics.NormalizeCapability(item.Capability) != string(capability) {
				continue
			}
			label := kernel.FirstNonEmpty(item.DisplayName, item.ModelKey)
			if name := strings.TrimSpace(kernel.FirstNonEmpty(channel.DisplayName, channel.Name)); name != "" {
				label = name + " · " + label
			}
			catalog.Models = append(catalog.Models, cp.ModelOption{
				Selection: cp.ModelSelection{ChannelID: channel.ID, ModelKey: item.ModelKey}, Capability: capability,
				Label: label, BillingMode: item.PricingMode, Available: item.Available,
			})
		}
	}
	frontend, err := s.Platform().FeatureEnabled(service.FeatureFrontendModels)
	if err != nil || !frontend {
		return catalog, err
	}
	raw, err = s.ModelRuntime.PublicLogicalModelsStateRaw(access, intent)
	if err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	var logical []logicalmodel.PublicLogicalModel
	if err := logicalmodel.DecodeStateJSON(raw, &logical); err != nil {
		return cp.ModelCatalog{}, cpapp.PlatformError(err)
	}
	for _, item := range logical {
		if analytics.NormalizeCapability(item.Capability) != string(capability) {
			continue
		}
		catalog.Models = append(catalog.Models, cp.ModelOption{
			Selection: cp.ModelSelection{LogicalModelID: item.ID}, Capability: capability,
			Label: kernel.FirstNonEmpty(item.Name, item.Code), BillingMode: item.BillingMode, Available: true,
		})
	}
	return catalog, nil
}
