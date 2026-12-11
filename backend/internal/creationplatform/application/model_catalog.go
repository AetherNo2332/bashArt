package application

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/analytics"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/platform"
)

// ModelCatalogSource is the narrow owner surface used to project the existing
// group-filtered model catalogs. Visibility, pricing and capability matching
// remain owned by the model runtime; the feature gate stays explicit.
type ModelCatalogSource struct {
	UserAccess                   func(string) (*logicalmodel.Access, error)
	SystemChannelCatalogStateRaw func(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error)
	LogicalModelsStateRaw        func(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error)
	FeatureEnabled               func(string) (bool, error)
}

// ModelCatalogAdapter projects system-channel and logical-model catalogs into
// the platform contract.
type ModelCatalogAdapter struct{ source ModelCatalogSource }

var _ ModelCatalogPort = (*ModelCatalogAdapter)(nil)

func NewModelCatalog(source ModelCatalogSource) (*ModelCatalogAdapter, error) {
	if source.UserAccess == nil || source.SystemChannelCatalogStateRaw == nil ||
		source.LogicalModelsStateRaw == nil || source.FeatureEnabled == nil {
		return nil, ErrApplicationUnavailable
	}
	return &ModelCatalogAdapter{source: source}, nil
}

func (h *ModelCatalogAdapter) CreationModelCatalog(userID string, capability cp.Capability) (cp.ModelCatalog, error) {
	if h == nil {
		return cp.ModelCatalog{}, ErrApplicationUnavailable
	}
	access, err := h.source.UserAccess(userID)
	if err != nil {
		return cp.ModelCatalog{}, PlatformError(err)
	}
	intent, err := json.Marshal(&logicalmodel.Intent{Capability: string(capability)})
	if err != nil {
		return cp.ModelCatalog{}, err
	}
	raw, err := h.source.SystemChannelCatalogStateRaw(access, intent)
	if err != nil {
		return cp.ModelCatalog{}, PlatformError(err)
	}
	channels, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return cp.ModelCatalog{}, PlatformError(err)
	}
	catalog := cp.ModelCatalog{Models: []cp.ModelOption{}}
	for _, channel := range channels.Channels {
		for _, item := range channel.Models {
			if analytics.NormalizeCapability(item.Capability) != string(capability) {
				continue
			}
			label := kernel.FirstNonEmpty(item.DisplayName, item.ModelKey)
			if name := strings.TrimSpace(kernel.FirstNonEmpty(channel.DisplayName, channel.Name)); name != "" {
				label = name + " 路 " + label
			}
			catalog.Models = append(catalog.Models, cp.ModelOption{
				Selection: cp.ModelSelection{ChannelID: channel.ID, ModelKey: item.ModelKey}, Capability: capability,
				Label: label, BillingMode: item.PricingMode, Available: item.Available,
			})
		}
	}
	frontend, err := h.source.FeatureEnabled(platform.FeatureFrontendModels)
	if err != nil || !frontend {
		return catalog, err
	}
	raw, err = h.source.LogicalModelsStateRaw(access, intent)
	if err != nil {
		return cp.ModelCatalog{}, PlatformError(err)
	}
	var logical []logicalmodel.PublicLogicalModel
	if err := logicalmodel.DecodeStateJSON(raw, &logical); err != nil {
		return cp.ModelCatalog{}, PlatformError(err)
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
