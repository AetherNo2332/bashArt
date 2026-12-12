package channeladmin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

func (s *CatalogService) buildCatalogChannelModel(channel *model.ModelChannel, entry providercatalog.Model, markup int64, sortOrder int) (model.ChannelModel, []model.ChannelModelPriceTier, error) {
	if s == nil || nilRuntimePort(s.store) || s.runtime == nil || channel == nil {
		return model.ChannelModel{}, nil, ErrRuntimeUnavailable
	}
	protocolID, reason := s.catalogModelProtocol(entry)
	if reason != "" {
		return model.ChannelModel{}, nil, kernel.BadAuthRequest(reason)
	}
	capabilityJSON, tiersRaw, tiers, err := s.prepareCatalogModelPricing(entry, protocolID, markup)
	if err != nil {
		return model.ChannelModel{}, nil, err
	}
	protocolType := model.ChannelInterfaceType(protocolID)

	modelID, err := s.store.NextPrefixedID("MODEL")
	if err != nil {
		return model.ChannelModel{}, nil, err
	}
	tags := make([]model.ChannelModelTag, 0, len(entry.Tags))
	for _, tag := range entry.Tags {
		tags = append(tags, model.ChannelModelTag{Text: tag.Text, Color: tag.Color})
	}
	tags, err = providercatalog.NormalizeChannelModelTags(tags)
	if err != nil {
		return model.ChannelModel{}, nil, err
	}
	if len([]rune(entry.ChannelLabel)) > 80 {
		return model.ChannelModel{}, nil, kernel.BadAuthRequest("渠道展示名不能超过 80 字")
	}
	item := model.ChannelModel{
		ID: modelID, ChannelID: channel.ID, ModelKey: entry.ModelKey, ProviderModelKey: entry.ProviderModelKey,
		DisplayName: entry.DisplayName, ChannelLabel: entry.ChannelLabel, Tags: tags, Description: entry.Description, Icon: entry.Icon,
		SortOrder: sortOrder, Capability: entry.Capability, Protocol: protocolType, Enabled: true, PriceVersion: 1,
		CapabilityConfigJSON: capabilityJSON, CatalogModelKey: entry.ModelKey,
	}
	if capabilityJSON != "" {
		item.CapabilityVersion = 1
	}
	for index := range tiers {
		tiers[index].ChannelModelID = item.ID
	}
	itemRaw, err := json.Marshal(snapshotModel(item))
	if err != nil {
		return model.ChannelModel{}, nil, err
	}
	summarized, err := s.runtime.ApplyChannelModelPriceTierSummaryRaw(itemRaw, tiersRaw)
	if err != nil {
		return model.ChannelModel{}, nil, err
	}
	var wire modelSnapshot
	if err := decodeSnapshot(summarized, &wire); err != nil {
		return model.ChannelModel{}, nil, err
	}
	return wire.record(), tiers, nil
}

func (s *CatalogService) prepareCatalogModelPricing(entry providercatalog.Model, protocolID string, markup int64) (string, json.RawMessage, []model.ChannelModelPriceTier, error) {
	capabilityConfig, err := catalogCapabilityConfig(entry, protocolID)
	if err != nil {
		return "", nil, nil, err
	}
	capabilityRaw, err := json.Marshal(capabilityConfig)
	if err != nil {
		return "", nil, nil, err
	}
	normalizedRaw, err := s.runtime.NormalizeCapabilityRaw(entry.Capability, protocolID, entry.ProviderModelKey, capabilityRaw)
	if err != nil {
		return "", nil, nil, err
	}
	var normalized *generation.ModelCapabilityConfig
	if err := decodeSnapshot(normalizedRaw, &normalized); err != nil {
		return "", nil, nil, err
	}

	req := ChannelModelRequest{CapabilityConfig: normalized}
	for _, tier := range entry.PriceTiers {
		price := providercatalog.PriceFor(entry.Capability, tier, markup)
		enabled := true
		req.PriceTiers = append(req.PriceTiers, ChannelModelPriceTierRequest{
			CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: price.CostUnit, InputTokenPriceMicrocredits: price.CostInput, OutputTokenPriceMicrocredits: price.CostOutput, CachedTokenPriceMicrocredits: price.CostCached},
			Selector:    tier.Selector, ProviderModelKey: tier.ProviderModelKey, BillingMode: tier.BillingMode,
			UnitPriceMicrocredits: price.SaleUnit, InputTokenPriceMicrocredits: price.SaleInput, OutputTokenPriceMicrocredits: price.SaleOutput, CachedTokenPriceMicrocredits: price.SaleCached,
			PriceConfigured: true, Enabled: &enabled,
		})
	}
	protocolType := model.ChannelInterfaceType(protocolID)
	requestRaw, err := json.Marshal(req)
	if err != nil {
		return "", nil, nil, err
	}
	tiersRaw, err := s.runtime.NormalizeChannelModelPriceTiersRaw(requestRaw, entry.Capability, protocolType, entry.ProviderModelKey)
	if err != nil {
		return "", nil, nil, err
	}
	tierModels, err := decodeModels(tiersRaw, nil)
	if err != nil {
		return "", nil, nil, err
	}
	if len(tierModels) != 1 {
		return "", nil, nil, ErrRuntimeUnavailable
	}
	tiers := tierModels[0].PriceTiers
	capabilityJSON := ""
	if normalized != nil {
		capabilityJSON = string(normalizedRaw)
	}
	if err := s.runtime.ValidateChannelModelTierCapabilitiesRaw(tiersRaw, capabilityJSON, entry.Capability, protocolID); err != nil {
		return "", nil, nil, err
	}

	return capabilityJSON, tiersRaw, tiers, nil
}

// catalogCapabilityConfig 优先使用目录下发的能力配置，否则按协议默认能力补齐。
func catalogCapabilityConfig(entry providercatalog.Model, protocolID string) (*generation.ModelCapabilityConfig, error) {
	if len(entry.CapabilityConfig) > 0 && string(entry.CapabilityConfig) != "null" {
		var config generation.ModelCapabilityConfig
		if err := decodeSnapshot(entry.CapabilityConfig, &config); err != nil {
			return nil, kernel.WrapAppError(400, "目录中的能力配置无效", err)
		}
		return &config, nil
	}
	defaults := generation.DefaultModelCapabilityConfigForModel(protocolID, entry.ProviderModelKey)
	switch entry.Capability {
	case "text":
		return &generation.ModelCapabilityConfig{Version: 1, Text: defaults.Text}, nil
	case "image":
		return &generation.ModelCapabilityConfig{Version: 1, Image: defaults.Image}, nil
	case "video":
		return &generation.ModelCapabilityConfig{Version: 1, Video: defaults.Video}, nil
	}
	return nil, nil
}

func prefixAppError(prefix string, err error) error {
	if appErr, ok := err.(*kernel.AppError); ok && appErr.Status < http.StatusInternalServerError {
		copy := *appErr
		copy.Message = fmt.Sprintf("%s：%s", prefix, appErr.Message)
		return &copy
	}
	return err
}

func (s *CatalogService) InstallProviderCatalogRaw(ctx context.Context, actor *model.User, id string, req providercatalog.InstallRequest) (json.RawMessage, error) {
	value, err := s.installProviderCatalog(ctx, actor, id, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
