package channeladmin

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

const maxAdminChannelModelBatchDeleteCount = 100

func normalizeChannelModelTags(input []model.ChannelModelTag) ([]model.ChannelModelTag, error) {
	if len(input) > 5 {
		return nil, kernel.BadAuthRequest("每个模型最多配置 5 个标签")
	}
	tags := make([]model.ChannelModelTag, 0, len(input))
	seen := make(map[string]bool)
	for _, tag := range input {
		tag.Text = strings.TrimSpace(tag.Text)
		if len([]rune(tag.Text)) == 0 || len([]rune(tag.Text)) > 12 {
			return nil, kernel.BadAuthRequest("标签文字须为 1–12 字")
		}
		if seen[tag.Text] {
			return nil, kernel.BadAuthRequest("标签文字不能重复")
		}
		switch tag.Color {
		case "purple", "blue", "green", "gold", "orange", "pink":
		default:
			return nil, kernel.BadAuthRequest("请选择有效的标签颜色")
		}
		seen[tag.Text] = true
		tags = append(tags, tag)
	}
	return tags, nil
}

func (s *Service) EnsureSystemChannelModels() error {
	channels, err := s.repo.SystemChannels(true)
	if err != nil {
		return err
	}
	for index := range channels {
		items, err := s.repo.ChannelModels(channels[index].ID, true)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			if err := s.syncInitialChannelModels(&channels[index], channelModelNames(channels[index])); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) AdminChannelModels(actor *model.User, channelID string) ([]model.ChannelModel, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	if _, err := s.adminSystemChannel(channelID); err != nil {
		return nil, err
	}
	items, err := s.ensureChannelModels(channelID, true)
	if err != nil {
		return nil, err
	}
	for index := range items {
		if strings.TrimSpace(items[index].CapabilityConfigJSON) == "" || s.deps.DecodeCapability == nil || s.deps.NormalizeCapabilityForModel == nil {
			continue
		}
		config, decodeErr := s.deps.DecodeCapability(items[index].CapabilityConfigJSON)
		if decodeErr != nil || config == nil {
			continue
		}
		normalized, normalizeErr := s.deps.NormalizeCapabilityForModel(items[index].Capability, string(items[index].Protocol), firstNonEmpty(items[index].ProviderModelKey, items[index].ModelKey), config, s.protocolRegistry())
		if normalizeErr != nil || normalized == nil {
			continue
		}
		encoded, encodeErr := json.Marshal(normalized)
		var value map[string]any
		if encodeErr == nil && json.Unmarshal(encoded, &value) == nil {
			items[index].CapabilityConfig = value
		}
	}
	return items, nil
}

func (s *Service) SystemChannelModel(channelID string, modelKey string) (*model.ChannelModel, error) {
	return s.repo.ChannelModelByKey(channelID, strings.TrimPrefix(strings.TrimSpace(modelKey), "models/"))
}

func (s *Service) SystemChannelHasProtocol(channelID string, protocol model.ChannelInterfaceType) (bool, error) {
	items, err := s.repo.ChannelModels(channelID, false)
	if err != nil {
		return false, err
	}
	for _, item := range items {
		if item.Protocol == protocol {
			return true, nil
		}
	}
	return false, nil
}

type channelModelDraft struct {
	request          ChannelModelRequest
	channel          *model.ModelChannel
	tiers            []model.ChannelModelPriceTier
	modelKey         string
	providerModelKey string
	channelLabel     string
	description      string
	priceCurrency    string
	capability       string
	tags             []model.ChannelModelTag
	protocolType     model.ChannelInterfaceType
}

func (s *Service) prepareChannelModelDraft(channelID string, id string, req ChannelModelRequest) (*channelModelDraft, error) {
	channelLabel := strings.TrimSpace(req.ChannelLabel)
	tags, err := normalizeChannelModelTags(req.Tags)
	if err != nil {
		return nil, err
	}
	description := strings.TrimSpace(req.Description)
	if len([]rune(description)) > 500 {
		return nil, kernel.BadAuthRequest("模型描述不能超过 500 字")
	}
	channel, err := s.repo.AdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	modelKey, providerModelKey, capability, protocolType, err := s.normalizeChannelModelContract(channel, req)
	if err != nil {
		return nil, err
	}
	if channelLabel == providerModelKey {
		channelLabel = ""
	}
	if len([]rune(channelLabel)) > 80 {
		return nil, kernel.BadAuthRequest("渠道展示名不能超过 80 字")
	}
	conflict, conflictErr := s.repo.ChannelModelByKeyIncludingDisabled(channelID, modelKey)
	if conflictErr != nil && !errors.Is(conflictErr, gorm.ErrRecordNotFound) {
		return nil, conflictErr
	}
	if conflict != nil && conflict.ID != strings.TrimSpace(id) {
		return nil, kernel.BadAuthRequest("该渠道已存在模型 " + modelKey + "，请直接编辑已有模型")
	}
	if capability == "text" || capability == "image" || capability == "video" {
		if s.deps.NormalizeCapabilityForModel == nil {
			return nil, kernel.NewAppError(500, "模型能力校验未配置")
		}
		validated, validateErr := s.deps.NormalizeCapabilityForModel(capability, string(protocolType), providerModelKey, req.CapabilityConfig, s.protocolRegistry())
		if validateErr != nil {
			return nil, validateErr
		}
		req.CapabilityConfig = validated
	}
	if s.deps.NormalizePriceTiers == nil {
		return nil, kernel.NewAppError(500, "渠道模型价格校验未配置")
	}
	tiers, err := s.deps.NormalizePriceTiers(req, capability, protocolType, providerModelKey)
	if err != nil {
		return nil, err
	}
	priceCurrency := ""
	if req.PriceCurrency != nil {
		if priceCurrency, err = normalizePriceCurrency(*req.PriceCurrency); err != nil {
			return nil, err
		}
	}
	return &channelModelDraft{
		request: req, channel: channel, tiers: tiers, modelKey: modelKey,
		providerModelKey: providerModelKey, channelLabel: channelLabel, description: description,
		priceCurrency: priceCurrency, capability: capability, tags: tags, protocolType: protocolType,
	}, nil
}

func (s *Service) applyChannelModelDraft(channelID string, id string, draft *channelModelDraft) (*model.ChannelModel, error) {
	req, capability, protocolType := draft.request, draft.capability, draft.protocolType
	providerModelKey, tiers := draft.providerModelKey, draft.tiers
	modelID, err := s.repo.NextPrefixedID("MODEL")
	if err != nil {
		return nil, err
	}
	item := &model.ChannelModel{ID: modelID, ChannelID: channelID, Enabled: true, PriceVersion: 1, PriceCurrency: model.PriceCurrencyCredits}
	previousProviderModelKey := ""
	if id != "" {
		item, err = s.repo.ChannelModelByID(channelID, id)
		if err != nil {
			return nil, err
		}
		previousProviderModelKey = strings.TrimPrefix(strings.TrimSpace(item.ProviderModelKey), "models/")
		item.PriceVersion++
	}
	followChannelModelPriceTierKeys(tiers, previousProviderModelKey, providerModelKey)
	item.ModelKey = draft.modelKey
	item.ProviderModelKey = providerModelKey
	item.DisplayName = strings.TrimSpace(req.DisplayName)
	if item.DisplayName == "" {
		item.DisplayName = "未分类"
	}
	item.ChannelLabel = draft.channelLabel
	item.Tags = draft.tags
	item.Description = draft.description
	item.Icon = strings.TrimSpace(req.Icon)
	item.Capability = capability
	item.Protocol = protocolType
	if draft.priceCurrency != "" {
		item.PriceCurrency = draft.priceCurrency
	} else if item.PriceCurrency == "" {
		item.PriceCurrency = model.PriceCurrencyCredits
	}
	if s.deps.ApplyPriceTierSummary == nil || s.deps.ValidateTierCapabilities == nil || s.deps.ApplyReferenceVideoBilling == nil {
		return nil, kernel.NewAppError(500, "渠道模型价格策略未配置")
	}
	s.deps.ApplyPriceTierSummary(item, tiers)
	if err := s.applyCapabilityConfig(item, capability, protocolType, providerModelKey, req.CapabilityConfig); err != nil {
		return nil, err
	}
	if req.Enabled != nil {
		item.Enabled = *req.Enabled
	}
	if err := s.deps.ApplyReferenceVideoBilling(item, req.ReferenceVideoBilling, capability, tiers); err != nil {
		return nil, err
	}
	if err := s.deps.ValidateTierCapabilities(tiers, item.CapabilityConfigJSON, capability, string(protocolType)); err != nil {
		return nil, err
	}
	if err := s.repo.SaveChannelModelWithPriceTiers(item, tiers); err != nil {
		return nil, err
	}
	item.PriceTiers = tiers
	s.invalidateRouteCatalog()
	if err := s.syncChannelModelNames(draft.channel); err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Service) applyCapabilityConfig(item *model.ChannelModel, capability string, protocolType model.ChannelInterfaceType, providerModelKey string, input *generation.ModelCapabilityConfig) error {
	if capability != "text" && capability != "image" && capability != "video" {
		item.CapabilityConfigJSON = ""
		item.CapabilityVersion = 0
		return nil
	}
	if s.deps.NormalizeCapabilityForModel == nil {
		return kernel.NewAppError(500, "模型能力校验未配置")
	}
	capabilityConfig, err := s.deps.NormalizeCapabilityForModel(capability, string(protocolType), providerModelKey, input, s.protocolRegistry())
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(capabilityConfig)
	if err != nil {
		return err
	}
	if item.CapabilityConfigJSON != string(encoded) {
		item.CapabilityVersion++
	}
	item.CapabilityConfigJSON = string(encoded)
	return nil
}

func (s *Service) SaveAdminChannelModel(actor *model.User, channelID string, id string, req ChannelModelRequest) (*model.ChannelModel, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	draft, err := s.prepareChannelModelDraft(channelID, id, req)
	if err != nil {
		return nil, err
	}
	return s.applyChannelModelDraft(channelID, id, draft)
}

func NormalizeChannelModelContractWithRegistry(registry *protocol.Registry, channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	modelKey := strings.TrimPrefix(strings.TrimSpace(req.ModelKey), "models/")
	if modelKey == "" {
		return "", "", "", "", kernel.BadAuthRequest("请填写模型标识")
	}
	providerModelKey := strings.TrimPrefix(strings.TrimSpace(req.ProviderModelKey), "models/")
	if providerModelKey == "" {
		providerModelKey = modelKey
	}
	capability := normalizeCapability(req.Capability)
	if capability == "" {
		return "", "", "", "", kernel.BadAuthRequest("请选择模型能力")
	}
	adapter, ok := registry.Resolve(strings.TrimSpace(req.Protocol))
	if !ok || !adapter.Metadata().Enabled || adapter.Metadata().UnavailableReason != "" {
		return "", "", "", "", kernel.BadAuthRequest("请选择有效的模型请求协议")
	}
	protocolType := model.ChannelInterfaceType(adapter.Metadata().ID)
	if expected := protocolCapabilityFromMetadata(adapter.Metadata()); expected != "" && expected != capability {
		return "", "", "", "", kernel.BadAuthRequest("模型能力与请求协议不匹配")
	}
	if generation.ProtocolAuthUsesSecretKey(adapter.Metadata().Auth) && (strings.TrimSpace(channel.APIKey) == "" || strings.TrimSpace(channel.SecretKey) == "") {
		return "", "", "", "", kernel.BadAuthRequest(adapter.Metadata().Name + " 协议需要先在渠道中配置 API Key 和 Secret Key")
	}
	return modelKey, providerModelKey, capability, protocolType, nil
}

func (s *Service) normalizeChannelModelContract(channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	return NormalizeChannelModelContractWithRegistry(s.protocolRegistry(), channel, req)
}

func protocolCapabilityFromMetadata(metadata protocol.Metadata) string {
	if len(metadata.Categories) == 0 {
		return ""
	}
	return string(metadata.Categories[0])
}

func (s *Service) DeleteAdminChannelModel(actor *model.User, channelID string, id string) error {
	_, err := s.DeleteAdminChannelModels(actor, channelID, []string{id})
	return err
}

func (s *Service) DeleteAdminChannelModels(actor *model.User, channelID string, ids []string) (int64, error) {
	if err := RequireAdmin(actor); err != nil {
		return 0, err
	}
	if _, err := s.repo.AdminSystemChannel(channelID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, kernel.BadAuthRequest("系统渠道不存在或已删除")
		}
		return 0, err
	}
	modelIDs, err := NormalizeAdminChannelModelDeleteIDs(ids)
	if err != nil {
		return 0, err
	}
	items, err := s.repo.ChannelModels(channelID, true)
	if err != nil {
		return 0, err
	}
	selected := make(map[string]bool, len(modelIDs))
	for _, id := range modelIDs {
		selected[id] = true
	}
	found := 0
	for _, item := range items {
		if selected[item.ID] {
			found++
		}
	}
	if found != len(modelIDs) {
		return 0, kernel.BadAuthRequest("所选渠道模型中存在已删除或不属于当前渠道的记录，请刷新后重试")
	}
	deleted, err := s.repo.DeleteChannelModels(channelID, modelIDs, time.Now())
	if errors.Is(err, repository.ErrChannelModelInUse) {
		return 0, kernel.BadAuthRequest("所选渠道模型中有模型仍被前台模型供应线路或进行中任务使用，本次未删除任何模型")
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, kernel.BadAuthRequest("所选渠道模型中存在已删除或不属于当前渠道的记录，请刷新后重试")
	}
	if err == nil {
		s.invalidateRouteCatalog()
	}
	return deleted, err
}

func NormalizeAdminChannelModelDeleteIDs(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		id := strings.TrimSpace(value)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	if len(result) == 0 {
		return nil, kernel.BadAuthRequest("请至少选择一个要删除的渠道模型")
	}
	if len(result) > maxAdminChannelModelBatchDeleteCount {
		return nil, kernel.BadAuthRequest("单次最多删除 100 个渠道模型")
	}
	return result, nil
}

func (s *Service) syncInitialChannelModels(channel *model.ModelChannel, names []string) error {
	return s.syncInitialChannelModelsWith(s.repo, channel, names)
}

func (s *Service) syncInitialChannelModelsWith(repo *repository.Repository, channel *model.ModelChannel, names []string) error {
	existing, err := repo.ChannelModels(channel.ID, true)
	if err != nil {
		return err
	}
	byKey := make(map[string]*model.ChannelModel, len(existing))
	for index := range existing {
		byKey[existing[index].ModelKey] = &existing[index]
	}
	desired := make(map[string]bool, len(names))
	retired := retiredChannelModelKeys(channel.RetiredModelsJSON)
	for _, name := range kernel.UniqueNonEmpty(names) {
		name = strings.TrimPrefix(name, "models/")
		if retired[channelModelCatalogKey(name)] {
			continue
		}
		desired[name] = true
		if item := byKey[name]; item != nil {
			continue
		}
		modelID, idErr := repo.NextPrefixedID("MODEL")
		if idErr != nil {
			return idErr
		}
		item := model.ChannelModel{ID: modelID, ChannelID: channel.ID, ModelKey: name, ProviderModelKey: name, DisplayName: "未分类", BillingMode: "fixed_request", Enabled: false, PriceConfigured: false, UnitPriceMicrocredits: 0, PriceVersion: 1}
		if err := repo.SaveChannelModel(&item); err != nil {
			return err
		}
	}
	for index := range existing {
		if !desired[existing[index].ModelKey] {
			changed := existing[index].Enabled
			existing[index].Enabled = false
			if changed {
				existing[index].PriceVersion++
				if err := repo.SaveChannelModel(&existing[index]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func followChannelModelPriceTierKeys(tiers []model.ChannelModelPriceTier, previousProviderModelKey, providerModelKey string) {
	if previousProviderModelKey != "" && providerModelKey != previousProviderModelKey {
		for index := range tiers {
			if strings.TrimPrefix(strings.TrimSpace(tiers[index].ProviderModelKey), "models/") == previousProviderModelKey {
				tiers[index].ProviderModelKey = providerModelKey
			}
		}
	}
}

func retiredChannelModelKeys(raw string) map[string]bool {
	var values []string
	_ = json.Unmarshal([]byte(raw), &values)
	result := make(map[string]bool, len(values))
	for _, value := range values {
		if key := channelModelCatalogKey(value); key != "" {
			result[key] = true
		}
	}
	return result
}

func channelModelCatalogKey(value string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "models/"))
}

func (s *Service) ensureChannelModels(channelID string, includeDisabled bool) ([]model.ChannelModel, error) {
	items, err := s.repo.ChannelModels(channelID, includeDisabled)
	if err != nil || len(items) > 0 {
		return items, err
	}
	channel, err := s.repo.AdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	if err := s.syncInitialChannelModels(channel, channelModelNames(*channel)); err != nil {
		return nil, err
	}
	return s.repo.ChannelModels(channelID, includeDisabled)
}

func (s *Service) syncChannelModelNames(channel *model.ModelChannel) error {
	return s.repo.SyncChannelModelNames(channel.ID, time.Now())
}
