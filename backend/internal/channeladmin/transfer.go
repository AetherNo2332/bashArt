package channeladmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) ExportSystemChannels(actor *model.User, ids []string) (*SystemChannelExport, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	channels, err := s.repo.SystemChannels(true)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			wanted[id] = true
		}
	}
	result := &SystemChannelExport{Format: SystemChannelExportFormat, Version: SystemChannelExportVersion, ExportedAt: time.Now().UTC(), Channels: []SystemChannelExportChannel{}}
	for _, channel := range channels {
		if len(wanted) > 0 && !wanted[channel.ID] {
			continue
		}
		items, err := s.repo.ChannelModels(channel.ID, true)
		if err != nil {
			return nil, err
		}
		transport, err := s.channelMediaTransport(channel.ID)
		if err != nil {
			return nil, err
		}
		exported := SystemChannelExportChannel{
			MediaTransport: transport,
			Name:           channel.Name, BaseURL: channel.BaseURL, SortOrder: channel.SortOrder, Enabled: channel.Enabled,
			ConcurrencyLimit: channel.ConcurrencyLimit, CatalogProviderID: channel.CatalogProviderID,
			Models: make([]SystemChannelExportModel, 0, len(items)),
		}
		for _, item := range items {
			exportedModel, err := s.exportChannelModel(item)
			if err != nil {
				return nil, fmt.Errorf("导出渠道 %s 的模型 %s 失败：%w", channel.Name, item.ModelKey, err)
			}
			exported.Models = append(exported.Models, exportedModel)
		}
		result.Channels = append(result.Channels, exported)
	}
	return result, nil
}

func (s *Service) exportChannelModel(item model.ChannelModel) (SystemChannelExportModel, error) {
	var capabilityConfig *generation.ModelCapabilityConfig
	if s.deps.DecodeCapability != nil {
		decoded, err := s.deps.DecodeCapability(item.CapabilityConfigJSON)
		if err != nil {
			return SystemChannelExportModel{}, err
		}
		capabilityConfig = decoded
	}
	enabled := item.Enabled
	tiers := make([]ChannelModelPriceTierRequest, 0, len(item.PriceTiers))
	for _, tier := range item.PriceTiers {
		tierEnabled := tier.Enabled
		selector := tier.Selector
		if selector == nil {
			selector = model.DecodeSKUSelector(tier.SelectorJSON)
		}
		tiers = append(tiers, ChannelModelPriceTierRequest{
			CostPricing: tier.CostPricing, Selector: selector, Resolution: tier.Resolution, VideoSeconds: tier.VideoSeconds,
			ProviderModelKey: tier.ProviderModelKey, BillingMode: tier.BillingMode, UnitPriceMicrocredits: tier.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits: tier.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: tier.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits: tier.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
			ReferenceVideoUnitPriceMicrocredits:        tier.ReferenceVideoUnitPriceMicrocredits,
			ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
			PriceConfigured: tier.PriceConfigured, Enabled: &tierEnabled,
		})
	}
	priceCurrency := firstNonEmpty(item.PriceCurrency, model.PriceCurrencyCredits)
	referenceVideoBilling := item.ReferenceVideoBilling
	return SystemChannelExportModel{
		SortOrder: item.SortOrder,
		ChannelModelRequest: ChannelModelRequest{
			ModelKey: item.ModelKey, ProviderModelKey: item.ProviderModelKey, DisplayName: item.DisplayName, ChannelLabel: item.ChannelLabel,
			Tags: item.Tags, Description: item.Description, Icon: item.Icon, Capability: item.Capability, Protocol: string(item.Protocol),
			BillingMode: item.BillingMode, UnitPriceMicrocredits: item.UnitPriceMicrocredits, InputTokenPriceMicrocredits: item.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits: item.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: item.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: item.CacheWriteTokenPriceMicrocredits,
			PriceConfigured:                  item.PriceConfigured, Enabled: &enabled, CapabilityConfig: capabilityConfig, PriceTiers: tiers,
			PriceCurrency: &priceCurrency, ReferenceVideoBilling: &referenceVideoBilling,
		},
	}, nil
}

func (s *Service) ImportSystemChannels(ctx context.Context, actor *model.User, payload SystemChannelExport) (*SystemChannelImportResult, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	if payload.Format != SystemChannelExportFormat {
		return nil, kernel.BadAuthRequest("不是系统渠道导出文件")
	}
	if payload.Version != SystemChannelExportVersion {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("不支持的导出文件版本：%d", payload.Version))
	}
	if len(payload.Channels) == 0 {
		return nil, kernel.BadAuthRequest("导出文件中没有渠道")
	}
	if len(payload.Channels) > maxImportedSystemChannels {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("一次最多导入 %d 个渠道", maxImportedSystemChannels))
	}
	seenNames := map[string]bool{}
	for _, channel := range payload.Channels {
		name := strings.TrimSpace(channel.Name)
		if name == "" {
			return nil, kernel.BadAuthRequest("导出文件中存在未命名的渠道")
		}
		if seenNames[name] {
			return nil, kernel.BadAuthRequest("导出文件中渠道名称重复：" + name)
		}
		seenNames[name] = true
		if len(channel.Models) > maxImportedChannelModels {
			return nil, kernel.BadAuthRequest(fmt.Sprintf("渠道 %s 的模型超过 %d 个", name, maxImportedChannelModels))
		}
	}
	existing, err := s.repo.SystemChannels(true)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]model.ModelChannel, len(existing))
	for _, channel := range existing {
		if _, duplicate := byName[channel.Name]; !duplicate {
			byName[channel.Name] = channel
		}
	}
	result := &SystemChannelImportResult{CreatedChannels: []string{}, UpdatedChannels: []string{}, Errors: []string{}}
	for _, imported := range payload.Channels {
		name := strings.TrimSpace(imported.Name)
		channelID, created, err := s.importSystemChannel(ctx, actor, imported, byName)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("渠道 %s：%s", name, err.Error()))
			continue
		}
		if created {
			result.CreatedChannels = append(result.CreatedChannels, name)
		} else {
			result.UpdatedChannels = append(result.UpdatedChannels, name)
		}
		for _, importedModel := range imported.Models {
			if err := s.importChannelModel(actor, channelID, importedModel); err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("渠道 %s 模型 %s：%s", name, importedModel.ModelKey, err.Error()))
				continue
			}
			result.SavedModels++
		}
	}
	s.invalidateRouteCatalog()
	return result, nil
}

func (s *Service) importSystemChannel(ctx context.Context, actor *model.User, imported SystemChannelExportChannel, byName map[string]model.ModelChannel) (string, bool, error) {
	sortOrder := imported.SortOrder
	useGlobal := imported.ConcurrencyLimit <= 0
	req := ChannelInput{MediaTransport: imported.MediaTransport, Name: strings.TrimSpace(imported.Name), BaseURL: imported.BaseURL, SortOrder: &sortOrder, UseGlobalConcurrency: &useGlobal}
	if !useGlobal {
		limit := imported.ConcurrencyLimit
		req.ConcurrencyLimit = &limit
	}
	if current, ok := byName[req.Name]; ok {
		if _, err := s.UpdateSystemChannel(ctx, actor, current.ID, req); err != nil {
			return "", false, err
		}
		return current.ID, false, nil
	}
	disabled := false
	req.Enabled = &disabled
	channel, err := s.CreateImportedSystemChannel(ctx, actor, req)
	if err != nil {
		return "", false, err
	}
	if provider := strings.TrimSpace(imported.CatalogProviderID); provider != "" {
		_ = s.repo.UpdateSystemChannelCatalogProvider(channel.ID, provider, time.Now())
	}
	return channel.ID, true, nil
}

func (s *Service) importChannelModel(actor *model.User, channelID string, imported SystemChannelExportModel) error {
	modelKey := strings.TrimPrefix(strings.TrimSpace(imported.ModelKey), "models/")
	if modelKey == "" {
		return kernel.BadAuthRequest("缺少模型标识")
	}
	existingID := ""
	current, err := s.repo.ChannelModelByKeyIncludingDisabled(channelID, modelKey)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if current != nil {
		existingID = current.ID
	}
	saved, err := s.SaveAdminChannelModel(actor, channelID, existingID, imported.ChannelModelRequest)
	if err != nil {
		return err
	}
	if imported.SortOrder != saved.SortOrder && validateChannelSortOrder(imported.SortOrder) == nil {
		return s.repo.UpdateChannelModelSort(channelID, saved.ID, imported.SortOrder, time.Now())
	}
	return nil
}

func MarshalSystemChannelExport(value *SystemChannelExport) ([]byte, error) {
	return json.MarshalIndent(value, "", "  ")
}
