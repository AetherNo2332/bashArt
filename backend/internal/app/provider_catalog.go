// 服务商目录：读取 ai.yingce.tv 托管的推荐服务商，验证管理员 Key，并一键创建
// 系统渠道 + 推荐模型 + 规格档（成本与加价售价）。
//
// 目录只提供模板；Base URL、协议、成本一律从服务端快照重新读取，不信任浏览器传值。
// 已接入渠道与目录解耦：推广期结束只影响目录展示和新接入，不改动已有渠道。

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/outbound"

	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

type (
	ProviderCatalogView           = providercatalog.CatalogView
	ProviderCatalogItem           = providercatalog.CatalogItem
	ProviderCatalogModel          = providercatalog.CatalogModel
	ProviderCatalogPriceTier      = providercatalog.CatalogPriceTier
	ProviderCatalogVerifyRequest  = providercatalog.VerifyRequest
	ProviderCatalogVerifyResult   = providercatalog.VerifyResult
	ProviderCatalogInstallModel   = providercatalog.InstallModel
	ProviderCatalogInstallRequest = providercatalog.InstallRequest
)

func catalogProviderForAdmin(channel model.ModelChannel, admin bool) string {
	if !admin {
		return ""
	}
	return channel.CatalogProviderID
}

func (s *Service) providerCatalogSource() *providercatalog.Source {
	s.providerCatalogOnce.Do(func() {
		if s.providerCatalog == nil {
			s.providerCatalog = providercatalog.NewSource(s.dataDir, outbound.OutboundHTTPClient(15*time.Second))
		}
	})
	return s.providerCatalog
}

func (s *Service) AdminProviderCatalog(ctx context.Context, actor *model.User, refresh bool) (*ProviderCatalogView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	source := s.providerCatalogSource()
	var snapshot providercatalog.Snapshot
	if refresh {
		snapshot = source.Refresh(ctx)
	} else {
		snapshot = source.Get(ctx)
	}
	view := &ProviderCatalogView{Source: snapshot.State, Tags: []providercatalog.Tag{}, Providers: []ProviderCatalogItem{}}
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
	counts, err := s.repo.CatalogProviderChannelCounts()
	if err != nil {
		return nil, err
	}
	for _, provider := range snapshot.Catalog.Active(source.Now()) {
		view.Providers = append(view.Providers, s.providerCatalogItem(provider, counts[provider.ID]))
	}
	return view, nil
}

func (s *Service) providerCatalogItem(provider providercatalog.Provider, installed int64) ProviderCatalogItem {
	return providercatalog.BuildCatalogItem(provider, installed, s.catalogModelProtocol)
}

// catalogModelProtocol 解析目录模型的协议；返回不支持原因时该模型不可接入。
func (s *Service) catalogModelProtocol(entry providercatalog.Model) (string, string) {
	registry := s.protocolRegistry()
	if registry == nil {
		return "", "当前版本不支持该模型协议"
	}
	adapter, ok := registry.Resolve(entry.Protocol)
	if !ok || !adapter.Metadata().Enabled || adapter.Metadata().UnavailableReason != "" {
		return "", "当前版本不支持该模型协议"
	}
	protocolID := adapter.Metadata().ID
	if expected := channeladmin.ProtocolCapabilityFromMetadata(adapter.Metadata()); expected != "" && expected != entry.Capability {
		return "", "模型能力与协议不匹配"
	}
	if model.ChannelInterfaceType(protocolID) == model.ChannelInterfaceVolcengineJiMengImage || model.ChannelInterfaceType(protocolID) == model.ChannelInterfaceVolcengineJiMengVideo {
		return "", "该协议需要 AK/SK，请使用自定义配置"
	}
	return protocolID, ""
}

func (s *Service) activeCatalogProvider(ctx context.Context, id string) (providercatalog.Provider, error) {
	source := s.providerCatalogSource()
	snapshot := source.Get(ctx)
	provider, ok := snapshot.Catalog.FindActive(strings.TrimSpace(id), source.Now())
	if !ok {
		return providercatalog.Provider{}, NotFound("服务商不存在或推广期已结束")
	}
	return provider, nil
}

func (s *Service) VerifyProviderCatalogKey(ctx context.Context, actor *model.User, providerID string, req ProviderCatalogVerifyRequest) (*ProviderCatalogVerifyResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	provider, err := s.activeCatalogProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		return nil, BadAuthRequest("请填写 API Key")
	}
	models, err := s.FetchChannelModels(ctx, actor, channeladmin.ChannelModelsRequest{BaseURL: provider.Connection.BaseURL, APIKey: apiKey, APIFormat: "openai"})
	if err != nil {
		return nil, err
	}
	upstream := make(map[string]bool, len(models))
	for _, name := range models {
		upstream[channeladmin.ChannelModelCatalogKey(name)] = true
	}
	result := providercatalog.BuildVerifyResult(provider, upstream, channeladmin.ChannelModelCatalogKey)
	return &result, nil
}

func (s *Service) InstallProviderCatalog(ctx context.Context, actor *model.User, providerID string, req ProviderCatalogInstallRequest) (*channeladmin.PublicChannel, error) {
	if err := channeladmin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if s == nil || s.repo == nil || s.ChannelRuntime == nil || s.ChannelRuntime.Legacy == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	provider, err := s.activeCatalogProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		return nil, BadAuthRequest("请填写 API Key")
	}
	markup, err := providercatalog.MarkupBasisPoints(req.MarkupPercent)
	if err != nil {
		return nil, BadAuthRequest(err.Error())
	}
	if len(req.Models) == 0 {
		return nil, BadAuthRequest("请至少选择一个推荐模型")
	}
	return s.installCatalogProvider(provider, actor.ID, apiKey, markup, req)
}

func (s *Service) installCatalogProvider(provider providercatalog.Provider, actorID, apiKey string, markup int64, req ProviderCatalogInstallRequest) (*channeladmin.PublicChannel, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = provider.Name
	}
	useGlobal := true
	enabled := req.Enabled == nil || *req.Enabled
	channelID, err := s.repo.NextPrefixedID("CHANNEL")
	if err != nil {
		return nil, err
	}
	channel, err := channeladmin.ChannelFromRequest(channeladmin.ChannelInput{Name: name, BaseURL: provider.Connection.BaseURL, APIKey: apiKey, UseGlobalConcurrency: &useGlobal, Enabled: &enabled}, model.ModelChannel{ID: channelID, UserID: actorID, Scope: model.ChannelScopeSystem, Enabled: true})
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

func (s *Service) persistCatalogChannel(channel model.ModelChannel, channelModels []model.ChannelModel, priceTiers []model.ChannelModelPriceTier, modelKeys []string) (*channeladmin.PublicChannel, error) {
	modelsJSON, err := json.Marshal(modelKeys)
	if err != nil {
		return nil, err
	}
	channel.ModelsJSON = string(modelsJSON)
	if err := s.ChannelRuntime.Legacy.EncryptSystemChannelSecrets(&channel); err != nil {
		return nil, err
	}
	if err := s.repo.CreateDuplicatedSystemChannel(&channel, channelModels, priceTiers); err != nil {
		return nil, err
	}
	s.invalidateRouteCatalog()
	items, err := s.repo.ChannelModels(channel.ID, true)
	if err != nil {
		return nil, err
	}
	raw, err := encodeCatalogChannelModels(items)
	if err != nil {
		return nil, err
	}
	projection, err := s.ChannelRuntime.PublicChannel(channel, true, raw)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(projection)
	if err != nil {
		return nil, err
	}
	var public channeladmin.PublicChannel
	if err := decodeCatalogChannelJSON(encoded, &public); err != nil {
		return nil, err
	}
	return &public, nil
}

func (s *Service) buildCatalogSelection(channel *model.ModelChannel, provider providercatalog.Provider, choices []ProviderCatalogInstallModel, defaultMarkup int64) ([]model.ChannelModel, []model.ChannelModelPriceTier, []string, error) {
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
			return nil, nil, nil, BadAuthRequest("所选模型不在该服务商的推荐列表中：" + choice.ModelKey)
		}
		if seen[entry.ModelKey] {
			continue
		}
		seen[entry.ModelKey] = true
		markup := defaultMarkup
		if choice.MarkupPercent != nil {
			if parsed, err := providercatalog.MarkupBasisPoints(*choice.MarkupPercent); err != nil {
				return nil, nil, nil, BadAuthRequest(entry.DisplayName + "：" + err.Error())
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

func (s *Service) buildCatalogChannelModel(channel *model.ModelChannel, entry providercatalog.Model, markup int64, sortOrder int) (model.ChannelModel, []model.ChannelModelPriceTier, error) {
	if s == nil || s.repo == nil || s.ChannelRuntime == nil || channel == nil {
		return model.ChannelModel{}, nil, channeladmin.ErrRuntimeUnavailable
	}
	protocolID, reason := s.catalogModelProtocol(entry)
	if reason != "" {
		return model.ChannelModel{}, nil, BadAuthRequest(reason)
	}
	capabilityJSON, tiersRaw, tiers, err := s.prepareCatalogModelPricing(entry, protocolID, markup)
	if err != nil {
		return model.ChannelModel{}, nil, err
	}
	protocolType := model.ChannelInterfaceType(protocolID)

	modelID, err := s.repo.NextPrefixedID("MODEL")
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
		return model.ChannelModel{}, nil, BadAuthRequest("渠道展示名不能超过 80 字")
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
	itemRaw, err := json.Marshal(catalogChannelSnapshot(item))
	if err != nil {
		return model.ChannelModel{}, nil, err
	}
	summarized, err := s.ChannelRuntime.ApplyChannelModelPriceTierSummaryRaw(itemRaw, tiersRaw)
	if err != nil {
		return model.ChannelModel{}, nil, err
	}
	var wire catalogChannelModelWire
	if err := decodeCatalogChannelJSON(summarized, &wire); err != nil {
		return model.ChannelModel{}, nil, err
	}
	return wire.record(), tiers, nil
}

func (s *Service) prepareCatalogModelPricing(entry providercatalog.Model, protocolID string, markup int64) (string, json.RawMessage, []model.ChannelModelPriceTier, error) {
	capabilityConfig, err := catalogCapabilityConfig(entry, protocolID)
	if err != nil {
		return "", nil, nil, err
	}
	capabilityRaw, err := json.Marshal(capabilityConfig)
	if err != nil {
		return "", nil, nil, err
	}
	normalizedRaw, err := s.ChannelRuntime.NormalizeCapabilityRaw(entry.Capability, protocolID, entry.ProviderModelKey, capabilityRaw)
	if err != nil {
		return "", nil, nil, err
	}
	var normalized *generation.ModelCapabilityConfig
	if err := decodeCatalogChannelJSON(normalizedRaw, &normalized); err != nil {
		return "", nil, nil, err
	}

	req := channeladmin.ChannelModelRequest{CapabilityConfig: normalized}
	for _, tier := range entry.PriceTiers {
		price := providercatalog.PriceFor(entry.Capability, tier, markup)
		enabled := true
		req.PriceTiers = append(req.PriceTiers, channeladmin.ChannelModelPriceTierRequest{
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
	tiersRaw, err := s.ChannelRuntime.NormalizeChannelModelPriceTiersRaw(requestRaw, entry.Capability, protocolType, entry.ProviderModelKey)
	if err != nil {
		return "", nil, nil, err
	}
	tierModels, err := decodeCatalogChannelModels(tiersRaw)
	if err != nil {
		return "", nil, nil, err
	}
	if len(tierModels) != 1 {
		return "", nil, nil, channeladmin.ErrRuntimeUnavailable
	}
	tiers := tierModels[0].PriceTiers
	capabilityJSON := ""
	if normalized != nil {
		capabilityJSON = string(normalizedRaw)
	}
	if err := s.ChannelRuntime.ValidateChannelModelTierCapabilitiesRaw(tiersRaw, capabilityJSON, entry.Capability, protocolID); err != nil {
		return "", nil, nil, err
	}

	return capabilityJSON, tiersRaw, tiers, nil
}

// catalogCapabilityConfig 优先使用目录下发的能力配置，否则按协议默认能力补齐。
func catalogCapabilityConfig(entry providercatalog.Model, protocolID string) (*generation.ModelCapabilityConfig, error) {
	if len(entry.CapabilityConfig) > 0 && string(entry.CapabilityConfig) != "null" {
		var config generation.ModelCapabilityConfig
		if err := decodeCatalogChannelJSON(entry.CapabilityConfig, &config); err != nil {
			return nil, WrapAppError(400, "目录中的能力配置无效", err)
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
	if appErr, ok := err.(*AppError); ok && appErr.Status < http.StatusInternalServerError {
		copy := *appErr
		copy.Message = fmt.Sprintf("%s：%s", prefix, appErr.Message)
		return &copy
	}
	return err
}

// Explicit wire retains fields intentionally hidden by public model JSON tags.
type catalogChannelModelWire struct {
	Record         model.ChannelModel
	CapabilityJSON string
	Deleted        bool
	DeletedAt      time.Time
	Tiers          []catalogChannelTierWire
}
type catalogChannelTierWire struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	Deleted      bool
	DeletedAt    time.Time
}

func catalogChannelSnapshot(r model.ChannelModel) catalogChannelModelWire {
	w := catalogChannelModelWire{Record: r, CapabilityJSON: r.CapabilityConfigJSON, Deleted: r.DeletedAt.Valid, DeletedAt: r.DeletedAt.Time}
	if r.PriceTiers != nil {
		w.Tiers = make([]catalogChannelTierWire, 0, len(r.PriceTiers))
	}
	for _, t := range r.PriceTiers {
		w.Tiers = append(w.Tiers, catalogChannelTierWire{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time})
	}
	return w
}
func (w catalogChannelModelWire) record() model.ChannelModel {
	r := w.Record
	r.CapabilityConfigJSON = w.CapabilityJSON
	r.DeletedAt.Valid = w.Deleted
	r.DeletedAt.Time = w.DeletedAt
	r.PriceTiers = nil
	if w.Tiers != nil {
		r.PriceTiers = make([]model.ChannelModelPriceTier, 0, len(w.Tiers))
	}
	for _, t := range w.Tiers {
		v := t.Record
		v.SelectorJSON = t.SelectorJSON
		v.CostPricing = t.Cost
		v.DeletedAt.Valid = t.Deleted
		v.DeletedAt.Time = t.DeletedAt
		r.PriceTiers = append(r.PriceTiers, v)
	}
	return r
}
func encodeCatalogChannelModels(rows []model.ChannelModel) (json.RawMessage, error) {
	var wire []catalogChannelModelWire
	if rows != nil {
		wire = make([]catalogChannelModelWire, 0, len(rows))
	}
	for _, r := range rows {
		wire = append(wire, catalogChannelSnapshot(r))
	}
	return json.Marshal(wire)
}
func decodeCatalogChannelModels(raw json.RawMessage) ([]model.ChannelModel, error) {
	var wire []catalogChannelModelWire
	if err := decodeCatalogChannelJSON(raw, &wire); err != nil {
		return nil, err
	}
	var rows []model.ChannelModel
	if wire != nil {
		rows = make([]model.ChannelModel, 0, len(wire))
	}
	for _, w := range wire {
		rows = append(rows, w.record())
	}
	return rows, nil
}
func decodeCatalogChannelJSON(raw json.RawMessage, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(target); err != nil {
		return err
	}
	var tail json.RawMessage
	if err := d.Decode(&tail); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("渠道目录包含多余 JSON")
	}
	return nil
}
