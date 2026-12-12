package channeladmin

import (
	"context"
	"encoding/json"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

func (s *CatalogService) AdminProviderCatalog(ctx context.Context, actor *model.User, refresh bool) (*providercatalog.CatalogView, error) {
	if err := s.readyAdmin(actor); err != nil {
		return nil, err
	}
	source := s.source
	var snapshot providercatalog.Snapshot
	if refresh {
		snapshot = source.Refresh(ctx)
	} else {
		snapshot = source.Get(ctx)
	}
	view := &providercatalog.CatalogView{Source: snapshot.State, Tags: []providercatalog.Tag{}, Providers: []providercatalog.CatalogItem{}}
	if snapshot.State == providercatalog.SourceUnavailable {
		view.Notice = "无法访问 ai.yingce.tv 服务商目录，请确认远程目录已部署且 HTTPS 可用。可继续使用自定义配置。"
	} else if snapshot.State == providercatalog.SourceCache {
		view.Notice = "远程目录暂不可用，正在使用本地缓存。"
	}
	if snapshot.Catalog == nil {
		return view, nil
	}
	fetchedAt := snapshot.FetchedAt
	view.FetchedAt = &fetchedAt
	view.UpdatedAt = snapshot.Catalog.UpdatedAt
	view.Tags = append(view.Tags, snapshot.Catalog.Tags...)
	counts, err := s.store.CatalogProviderChannelCounts()
	if err != nil {
		return nil, err
	}
	for _, provider := range snapshot.Catalog.Active(source.Now()) {
		view.Providers = append(view.Providers, s.providerCatalogItem(provider, catalogInstalledCount(counts, provider.ID)))
	}
	return view, nil
}

func (s *CatalogService) providerCatalogItem(provider providercatalog.Provider, installed int64) providercatalog.CatalogItem {
	return providercatalog.BuildCatalogItem(provider, installed, s.catalogModelProtocol)
}

// catalogModelProtocol 解析目录模型的协议；返回不支持原因时该模型不可接入。
func (s *CatalogService) catalogModelProtocol(entry providercatalog.Model) (string, string) {
	registry := s.runtime.protocolRegistry()
	if registry == nil {
		return "", "当前版本不支持该模型协议"
	}
	adapter, ok := registry.Resolve(entry.Protocol)
	if !ok || !adapter.Metadata().Enabled || adapter.Metadata().UnavailableReason != "" {
		return "", "当前版本不支持该模型协议"
	}
	protocolID := adapter.Metadata().ID
	if expected := ProtocolCapabilityFromMetadata(adapter.Metadata()); expected != "" && expected != entry.Capability {
		return "", "模型能力与协议不匹配"
	}
	if model.ChannelInterfaceType(protocolID) == model.ChannelInterfaceVolcengineJiMengImage || model.ChannelInterfaceType(protocolID) == model.ChannelInterfaceVolcengineJiMengVideo {
		return "", "该协议需要 AK/SK，请使用自定义配置"
	}
	return protocolID, ""
}

func (s *CatalogService) activeCatalogProvider(ctx context.Context, id string) (providercatalog.Provider, error) {
	source := s.source
	snapshot := source.Get(ctx)
	if snapshot.Catalog == nil {
		return providercatalog.Provider{}, kernel.NotFound("服务商不存在或推广期已结束")
	}
	provider, ok := snapshot.Catalog.FindActive(strings.TrimSpace(id), source.Now())
	if !ok {
		return providercatalog.Provider{}, kernel.NotFound("服务商不存在或推广期已结束")
	}
	return provider, nil
}

func (s *CatalogService) VerifyProviderCatalogKey(ctx context.Context, actor *model.User, providerID string, req providercatalog.VerifyRequest) (*providercatalog.VerifyResult, error) {
	if err := s.readyAdmin(actor); err != nil {
		return nil, err
	}
	provider, err := s.activeCatalogProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		return nil, kernel.BadAuthRequest("请填写 API Key")
	}
	models, err := s.runtime.FetchChannelModels(ctx, actor, ChannelModelsRequest{BaseURL: provider.Connection.BaseURL, APIKey: apiKey, APIFormat: "openai"})
	if err != nil {
		return nil, err
	}
	upstream := make(map[string]bool, len(models))
	for _, name := range models {
		upstream[ChannelModelCatalogKey(name)] = true
	}
	result := providercatalog.BuildVerifyResult(provider, upstream, ChannelModelCatalogKey)
	return &result, nil
}

func (s *CatalogService) installProviderCatalog(ctx context.Context, actor *model.User, providerID string, req providercatalog.InstallRequest) (*PublicChannel, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	if s == nil || nilRuntimePort(s.store) || s.runtime == nil || s.runtime.Legacy == nil || s.source == nil {
		return nil, ErrRuntimeUnavailable
	}
	provider, err := s.activeCatalogProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		return nil, kernel.BadAuthRequest("请填写 API Key")
	}
	markup, err := providercatalog.MarkupBasisPoints(req.MarkupPercent)
	if err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	if len(req.Models) == 0 {
		return nil, kernel.BadAuthRequest("请至少选择一个推荐模型")
	}
	return s.installCatalogProvider(provider, actor.ID, apiKey, markup, req)
}

func (s *CatalogService) installCatalogProvider(provider providercatalog.Provider, actorID, apiKey string, markup int64, req providercatalog.InstallRequest) (*PublicChannel, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = provider.Name
	}
	useGlobal := true
	enabled := req.Enabled == nil || *req.Enabled
	channelID, err := s.store.NextPrefixedID("CHANNEL")
	if err != nil {
		return nil, err
	}
	channel, err := ChannelFromRequest(ChannelInput{Name: name, BaseURL: provider.Connection.BaseURL, APIKey: apiKey, UseGlobalConcurrency: &useGlobal, Enabled: &enabled}, model.ModelChannel{ID: channelID, UserID: actorID, Scope: model.ChannelScopeSystem, Enabled: true})
	if err != nil {
		return nil, err
	}
	channel.CatalogProviderID = provider.ID
	channelModels, priceTiers, modelKeys, err := s.buildCatalogSelection(&channel, provider, req.Models, markup)
	if err != nil {
		return nil, err
	}
	return s.persistCatalogChannel(channel, channelModels, priceTiers, modelKeys)
}

func (s *CatalogService) persistCatalogChannel(channel model.ModelChannel, channelModels []model.ChannelModel, priceTiers []model.ChannelModelPriceTier, modelKeys []string) (*PublicChannel, error) {
	modelsJSON, err := json.Marshal(modelKeys)
	if err != nil {
		return nil, err
	}
	channel.ModelsJSON = string(modelsJSON)
	if err := s.runtime.Legacy.EncryptSystemChannelSecrets(&channel); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(catalogCreationWire{Channel: snapshotChannel(channel), Models: snapshotModels(channelModels), Tiers: snapshotCatalogTiers(priceTiers)})
	if err != nil {
		return nil, err
	}
	if err := s.store.CreateCatalogChannel(raw); err != nil {
		return nil, err
	}
	s.runtime.invalidateRouteCatalog()
	items, err := s.store.ChannelModels(channel.ID, true)
	if err != nil {
		return nil, err
	}
	raw = items
	projection, err := s.runtime.PublicChannel(channel, true, raw)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(projection)
	if err != nil {
		return nil, err
	}
	var public PublicChannel
	if err := decodeSnapshot(encoded, &public); err != nil {
		return nil, err
	}
	return &public, nil
}

func (s *CatalogService) buildCatalogSelection(channel *model.ModelChannel, provider providercatalog.Provider, choices []providercatalog.InstallModel, defaultMarkup int64) ([]model.ChannelModel, []model.ChannelModelPriceTier, []string, error) {
	byKey := make(map[string]providercatalog.Model, len(provider.Models))
	for _, entry := range provider.Models {
		byKey[entry.ModelKey] = entry
	}
	channelModels := make([]model.ChannelModel, 0, len(choices))
	priceTiers := make([]model.ChannelModelPriceTier, 0)
	modelKeys := make([]string, 0, len(choices))
	seen := make(map[string]bool, len(choices))
	for _, choice := range choices {
		entry, ok := byKey[strings.TrimSpace(choice.ModelKey)]
		if !ok {
			return nil, nil, nil, kernel.BadAuthRequest("所选模型不在该服务商的推荐列表中：" + choice.ModelKey)
		}
		if seen[entry.ModelKey] {
			continue
		}
		seen[entry.ModelKey] = true
		markup := defaultMarkup
		if choice.MarkupPercent != nil {
			if parsed, err := providercatalog.MarkupBasisPoints(*choice.MarkupPercent); err != nil {
				return nil, nil, nil, kernel.BadAuthRequest(entry.DisplayName + "：" + err.Error())
			} else {
				markup = parsed
			}
		}
		item, tiers, buildErr := s.buildCatalogChannelModel(channel, entry, markup, len(channelModels))
		if buildErr != nil {
			return nil, nil, nil, prefixAppError(entry.DisplayName, buildErr)
		}
		channelModels = append(channelModels, item)
		priceTiers = append(priceTiers, tiers...)
		modelKeys = append(modelKeys, entry.ModelKey)
	}
	return channelModels, priceTiers, modelKeys, nil
}
