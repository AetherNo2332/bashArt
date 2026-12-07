package channeladmin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/audit"
	"yingce/backend/internal/correlation"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func (s *Service) PublicSystemChannels() ([]PublicChannel, error) {
	channels, err := s.repo.SystemChannels(false)
	if err != nil {
		return nil, err
	}
	result := make([]PublicChannel, 0, len(channels))
	for _, channel := range channels {
		items, itemErr := s.repo.ChannelModels(channel.ID, false)
		if itemErr != nil {
			return nil, itemErr
		}
		result = append(result, s.publicChannel(channel, false, items))
	}
	return result, nil
}

func (s *Service) SystemChannel(id string) (*model.ModelChannel, error) {
	channel, err := s.repo.SystemChannel(id)
	if err != nil {
		return nil, err
	}
	if err := s.decryptSystemChannelSecrets(channel); err != nil {
		return nil, err
	}
	return channel, nil
}

func (s *Service) adminSystemChannel(id string) (*model.ModelChannel, error) {
	channel, err := s.repo.AdminSystemChannel(id)
	if err != nil {
		return nil, err
	}
	if err := s.decryptSystemChannelSecrets(channel); err != nil {
		return nil, err
	}
	return channel, nil
}

func (s *Service) AdminSystemChannel(id string) (*model.ModelChannel, error) {
	return s.adminSystemChannel(id)
}

func (s *Service) AdminSystemChannelPage(actor *model.User, keyword string, status string, page int, limit int) (*ChannelPage, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	channels, total, err := s.repo.AdminSystemChannels(keyword, status, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	result := make([]PublicChannel, 0, len(channels))
	for _, channel := range channels {
		items, itemErr := s.repo.ChannelModels(channel.ID, true)
		if itemErr != nil {
			return nil, itemErr
		}
		public := s.publicChannel(channel, true, items)
		if err := s.decorateChannelMediaTransport(&public); err != nil {
			return nil, err
		}
		result = append(result, public)
	}
	return &ChannelPage{Channels: result, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) CreateSystemChannel(ctx context.Context, actor *model.User, req ChannelInput) (*PublicChannel, error) {
	return s.createSystemChannel(ctx, actor, req, false)
}

func (s *Service) CreateImportedSystemChannel(ctx context.Context, actor *model.User, req ChannelInput) (*PublicChannel, error) {
	return s.createSystemChannel(ctx, actor, req, true)
}

func (s *Service) createSystemChannel(ctx context.Context, actor *model.User, req ChannelInput, imported bool) (*PublicChannel, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	channelID, err := s.repo.NextPrefixedID("CHANNEL")
	if err != nil {
		return nil, err
	}
	channel, err := s.channelFromRequest(req, model.ModelChannel{ID: channelID, UserID: actor.ID, Scope: model.ChannelScopeSystem, Enabled: true})
	if err != nil {
		return nil, err
	}
	if err := s.encryptSystemChannelSecrets(&channel); err != nil {
		return nil, err
	}
	action := audit.ActionChannelCreate
	if imported {
		action = audit.ActionChannelImport
	}
	event := audit.NewEvent(actor.ID, action, audit.TargetModelChannel, channel.ID).
		WithSummary("创建系统渠道").
		WithReason(audit.ReasonSucceeded).
		WithCorrelation(correlation.IDsFrom(ctx).RequestID, correlation.IDsFrom(ctx).TraceID).
		WithMetadata(audit.Metadata{"name": channel.Name, "provider": channel.CatalogProviderID, "enabled": channel.Enabled, "modelCount": len(req.Models)})
	if err := s.repo.Transaction(func(repo *repository.Repository) error {
		if err := saveChannelWithMediaTransportInTransaction(repo, &channel, actor.ID, req.MediaTransport, true); err != nil {
			return err
		}
		if err := s.syncInitialChannelModelsWith(repo, &channel, req.Models); err != nil {
			return err
		}
		return audit.WithAudit(ctx, repo, event)
	}); err != nil {
		return nil, err
	}
	s.invalidateRouteCatalog()
	items, err := s.repo.ChannelModels(channel.ID, true)
	if err != nil {
		return nil, err
	}
	public := s.publicChannel(channel, true, items)
	if err := s.decorateChannelMediaTransport(&public); err != nil {
		return nil, err
	}
	return &public, nil
}

func (s *Service) DuplicateSystemChannel(ctx context.Context, actor *model.User, id string) (*PublicChannel, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	source, err := s.adminSystemChannel(id)
	if err != nil {
		return nil, err
	}
	sourceModels, err := s.repo.ChannelModels(source.ID, true)
	if err != nil {
		return nil, err
	}
	if len(sourceModels) == 0 {
		for _, name := range channelModelNames(*source) {
			sourceModels = append(sourceModels, model.ChannelModel{ModelKey: name, ProviderModelKey: name, DisplayName: name, BillingMode: "fixed_request", Enabled: false, PriceVersion: 1})
		}
	}
	channelID, err := s.repo.NextPrefixedID("CHANNEL")
	if err != nil {
		return nil, err
	}
	channel := *source
	channel.ID = channelID
	channel.UserID = actor.ID
	channel.Scope = model.ChannelScopeSystem
	channel.Name = duplicateChannelName(source.Name)
	channel.CreatedAt = time.Time{}
	channel.UpdatedAt = time.Time{}
	channel.DeletedAt = gorm.DeletedAt{}
	if err := s.encryptSystemChannelSecrets(&channel); err != nil {
		return nil, err
	}

	channelModels := make([]model.ChannelModel, 0, len(sourceModels))
	priceTiers := make([]model.ChannelModelPriceTier, 0)
	for _, sourceModel := range sourceModels {
		modelID, idErr := s.repo.NextPrefixedID("MODEL")
		if idErr != nil {
			return nil, idErr
		}
		channelModel := sourceModel
		channelModel.ID = modelID
		channelModel.ChannelID = channel.ID
		channelModel.CreatedAt = time.Time{}
		channelModel.UpdatedAt = time.Time{}
		channelModel.DeletedAt = gorm.DeletedAt{}
		channelModel.PriceTiers = nil
		channelModels = append(channelModels, channelModel)
		for _, sourceTier := range sourceModel.PriceTiers {
			tierID, tierErr := s.repo.NextPrefixedID("PTIER")
			if tierErr != nil {
				return nil, tierErr
			}
			priceTier := sourceTier
			priceTier.ID = tierID
			priceTier.ChannelModelID = channelModel.ID
			priceTier.Selector = nil
			priceTier.CreatedAt = time.Time{}
			priceTier.UpdatedAt = time.Time{}
			priceTier.DeletedAt = gorm.DeletedAt{}
			priceTiers = append(priceTiers, priceTier)
		}
	}
	transport, err := s.channelMediaTransport(source.ID)
	if err != nil {
		return nil, err
	}
	event := audit.NewEvent(actor.ID, audit.ActionChannelDuplicate, audit.TargetModelChannel, channel.ID).
		WithSummary("复制系统渠道").
		WithReason(audit.ReasonSucceeded).
		WithCorrelation(correlation.IDsFrom(ctx).RequestID, correlation.IDsFrom(ctx).TraceID).
		WithMetadata(audit.Metadata{"sourceChannelId": source.ID, "name": channel.Name, "modelCount": len(channelModels)})
	if err := s.repo.Transaction(func(repo *repository.Repository) error {
		if err := repo.CreateDuplicatedSystemChannelInTransaction(&channel, channelModels, priceTiers); err != nil {
			return err
		}
		if err := saveChannelMediaTransport(repo, channel.ID, actor.ID, transport); err != nil {
			return err
		}
		return audit.WithAudit(ctx, repo, event)
	}); err != nil {
		return nil, err
	}
	s.invalidateRouteCatalog()
	items, err := s.repo.ChannelModels(channel.ID, true)
	if err != nil {
		return nil, err
	}
	public := s.publicChannel(channel, true, items)
	if err := s.decorateChannelMediaTransport(&public); err != nil {
		return nil, err
	}
	return &public, nil
}

func (s *Service) UpdateSystemChannel(ctx context.Context, actor *model.User, id string, req ChannelInput) (*PublicChannel, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	if req.presentationOnly() {
		return s.updateChannelPresentation(ctx, actor, id, req)
	}
	updateModels := req.Models != nil
	channel, err := s.repo.AdminSystemChannel(id)
	if err != nil {
		return nil, err
	}
	if err := s.decryptSystemChannelSecrets(channel); err != nil {
		return nil, err
	}
	req = mergeChannelRequest(req, *channel)
	next, err := s.channelFromRequest(req, *channel)
	if err != nil {
		return nil, err
	}
	next.ID = channel.ID
	next.UserID = channel.UserID
	next.Scope = model.ChannelScopeSystem
	next.CreatedAt = channel.CreatedAt
	if req.APIKey == "" {
		next.APIKey = channel.APIKey
	}
	if req.SecretKey == "" {
		next.SecretKey = channel.SecretKey
	}
	if err := s.encryptSystemChannelSecrets(&next); err != nil {
		return nil, err
	}
	event := audit.NewEvent(actor.ID, audit.ActionChannelUpdate, audit.TargetModelChannel, next.ID).
		WithSummary("更新系统渠道").
		WithReason(audit.ReasonSucceeded).
		WithCorrelation(correlation.IDsFrom(ctx).RequestID, correlation.IDsFrom(ctx).TraceID).
		WithMetadata(audit.Metadata{"name": next.Name, "provider": next.CatalogProviderID, "enabled": next.Enabled, "modelsUpdated": updateModels})
	if err := s.repo.Transaction(func(repo *repository.Repository) error {
		if err := saveChannelWithMediaTransportInTransaction(repo, &next, actor.ID, req.MediaTransport, false); err != nil {
			return err
		}
		if updateModels {
			if err := s.syncInitialChannelModelsWith(repo, &next, req.Models); err != nil {
				return err
			}
		}
		return audit.WithAudit(ctx, repo, event)
	}); err != nil {
		return nil, err
	}
	s.invalidateRouteCatalog()
	items, err := s.repo.ChannelModels(next.ID, true)
	if err != nil {
		return nil, err
	}
	public := s.publicChannel(next, true, items)
	if err := s.decorateChannelMediaTransport(&public); err != nil {
		return nil, err
	}
	return &public, nil
}

func (s *Service) DeleteSystemChannel(ctx context.Context, actor *model.User, id string) error {
	if err := RequireAdmin(actor); err != nil {
		return err
	}
	channel, err := s.repo.AdminSystemChannel(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.BadAuthRequest("系统渠道不存在或已删除")
		}
		return err
	}
	event := audit.NewEvent(actor.ID, audit.ActionChannelDelete, audit.TargetModelChannel, channel.ID).
		WithSummary("删除系统渠道").
		WithReason(audit.ReasonSucceeded).
		WithCorrelation(correlation.IDsFrom(ctx).RequestID, correlation.IDsFrom(ctx).TraceID).
		WithMetadata(audit.Metadata{"name": channel.Name, "provider": channel.CatalogProviderID})
	err = s.repo.Transaction(func(repo *repository.Repository) error {
		if err := repo.DeleteSystemChannelInTransaction(channel.ID); err != nil {
			return err
		}
		return audit.WithAudit(ctx, repo, event)
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kernel.BadAuthRequest("系统渠道不存在或已删除")
	}
	if err == nil {
		s.invalidateRouteCatalog()
	}
	return err
}

func (s *Service) encryptSystemChannelSecrets(channel *model.ModelChannel) error {
	apiKey, err := s.deps.EncryptSecret(channel.APIKey)
	if err != nil {
		return err
	}
	secretKey, err := s.deps.EncryptSecret(channel.SecretKey)
	if err != nil {
		return err
	}
	channel.APIKey = apiKey
	channel.SecretKey = secretKey
	return nil
}

func (s *Service) EncryptSystemChannelSecrets(channel *model.ModelChannel) error {
	return s.encryptSystemChannelSecrets(channel)
}

func (s *Service) decryptSystemChannelSecrets(channel *model.ModelChannel) error {
	apiKey, err := s.deps.DecryptSecret(channel.APIKey)
	if err != nil {
		return err
	}
	secretKey, err := s.deps.DecryptSecret(channel.SecretKey)
	if err != nil {
		return err
	}
	channel.APIKey = apiKey
	channel.SecretKey = secretKey
	return nil
}

func (s *Service) DecryptSystemChannelSecrets(channel *model.ModelChannel) error {
	return s.decryptSystemChannelSecrets(channel)
}

func (s *Service) channelFromRequest(req ChannelInput, channel model.ModelChannel) (model.ModelChannel, error) {
	if _, err := generation.NormalizeReferenceMediaTransport(req.MediaTransport); err != nil {
		return channel, err
	}
	name := strings.TrimSpace(req.Name)
	baseURL := strings.TrimSpace(req.BaseURL)
	if name == "" {
		return channel, kernel.BadAuthRequest("请填写渠道名称")
	}
	if baseURL == "" {
		return channel, kernel.BadAuthRequest("请填写 Base URL")
	}
	connectionChanged := strings.TrimRight(baseURL, "/") != strings.TrimRight(channel.BaseURL, "/")
	if connectionChanged {
		if _, err := outbound.ValidateOutboundURL(baseURL); err != nil {
			return channel, err
		}
	}
	models := kernel.UniqueNonEmpty(req.Models)
	modelsJSON, _ := json.Marshal(models)
	headersJSON, err := outbound.EncodeOutboundHeadersJSON(req.Headers)
	if err != nil {
		return channel, err
	}
	channel.Name = name
	if req.SortOrder != nil {
		if err := validateChannelSortOrder(*req.SortOrder); err != nil {
			return channel, err
		}
		channel.SortOrder = *req.SortOrder
	}
	channel.BaseURL = strings.TrimRight(baseURL, "/")
	if req.APIKey != "" {
		channel.APIKey = req.APIKey
	}
	if req.SecretKey != "" {
		channel.SecretKey = req.SecretKey
	}
	channel.APIFormat = "openai"
	if req.UseGlobalConcurrency != nil && *req.UseGlobalConcurrency {
		channel.ConcurrencyLimit = 0
	} else if req.ConcurrencyLimit != nil {
		if *req.ConcurrencyLimit < platform.MinChannelConcurrencyLimit || *req.ConcurrencyLimit > platform.MaxChannelConcurrencyLimit {
			return channel, kernel.BadAuthRequest("最大并发数必须是 1-999 的整数")
		}
		channel.ConcurrencyLimit = *req.ConcurrencyLimit
	} else if req.UseGlobalConcurrency != nil {
		return channel, kernel.BadAuthRequest("请填写渠道最大并发数")
	}
	channel.ModelsJSON = string(modelsJSON)
	channel.HeadersJSON = headersJSON
	proxyURL := ""
	if req.ProxyURL != nil {
		proxyURL = strings.TrimSpace(*req.ProxyURL)
	}
	if _, err := outbound.ValidateProxyURL(proxyURL); err != nil {
		return channel, err
	}
	channel.ProxyURL = proxyURL
	if req.Enabled != nil {
		channel.Enabled = *req.Enabled
	}
	return channel, nil
}

func mergeChannelRequest(req ChannelInput, channel model.ModelChannel) ChannelInput {
	if strings.TrimSpace(req.Name) == "" {
		req.Name = channel.Name
	}
	if strings.TrimSpace(req.BaseURL) == "" {
		req.BaseURL = channel.BaseURL
	}
	if req.Models == nil {
		req.Models = channelModelNames(channel)
	}
	if req.Headers == nil {
		req.Headers, _ = outbound.ParseOutboundHeadersJSON(channel.HeadersJSON)
	}
	if req.ProxyURL == nil {
		req.ProxyURL = &channel.ProxyURL
	}
	return req
}

func (s *Service) publicChannel(channel model.ModelChannel, admin bool, channelModels []model.ChannelModel) PublicChannel {
	models := make([]string, 0, len(channelModels))
	modelCosts := make([]PublicChannelPrice, 0, len(channelModels))
	for _, item := range channelModels {
		if !item.Enabled {
			continue
		}
		models = append(models, item.ModelKey)
		if item.PriceConfigured {
			var capabilityConfig *generation.ModelCapabilityConfig
			if s.deps.DecodeCapability != nil {
				capabilityConfig, _ = s.deps.DecodeCapability(item.CapabilityConfigJSON)
			}
			if capabilityConfig != nil && s.deps.NormalizeCapabilityForModel != nil {
				if normalized, err := s.deps.NormalizeCapabilityForModel(item.Capability, string(item.Protocol), firstNonEmpty(item.ProviderModelKey, item.ModelKey), capabilityConfig); err == nil {
					capabilityConfig = normalized
				}
			}
			modelCosts = append(modelCosts, PublicChannelPrice{
				Model: item.ModelKey, DisplayName: item.DisplayName, ChannelLabel: item.ChannelLabel,
				Tags: item.Tags, Description: item.Description, Icon: item.Icon, Capability: item.Capability,
				Protocol: item.Protocol, BillingMode: item.BillingMode, UnitPriceMicrocredits: item.UnitPriceMicrocredits,
				InputTokenPriceMicrocredits: item.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: item.OutputTokenPriceMicrocredits,
				CachedTokenPriceMicrocredits: item.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: item.CacheWriteTokenPriceMicrocredits,
				CapabilityConfig: capabilityConfig,
			})
		}
	}
	if len(models) == 0 {
		_ = json.Unmarshal([]byte(channel.ModelsJSON), &models)
	}
	apiKey := ""
	baseURL := channel.BaseURL
	proxyURL := ""
	var headers []outbound.OutboundHeader
	if channel.Scope == model.ChannelScopeSystem {
		if !admin {
			apiKey = "system"
			baseURL = "/api/ai/system/" + channel.ID
		}
		if admin {
			headers, _ = outbound.ParseOutboundHeadersJSON(channel.HeadersJSON)
		}
	} else if admin {
		apiKey = channel.APIKey
	}
	if admin {
		proxyURL = channel.ProxyURL
	}
	catalogProvider := ""
	if admin {
		catalogProvider = channel.CatalogProviderID
	}
	return PublicChannel{
		ID: channel.ID, UserID: channel.UserID, Scope: channel.Scope, Enabled: channel.Enabled,
		Name: channel.Name, SortOrder: channel.SortOrder, BaseURL: baseURL, APIKey: apiKey,
		APIFormat: channel.APIFormat, ConcurrencyLimit: channel.ConcurrencyLimit, ProxyURL: proxyURL,
		Models: models, ModelCosts: modelCosts, Headers: headers,
		HasAPIKey: strings.TrimSpace(channel.APIKey) != "", HasSecretKey: strings.TrimSpace(channel.SecretKey) != "",
		CatalogProvider: catalogProvider, CreatedAt: channel.CreatedAt, UpdatedAt: channel.UpdatedAt,
	}
}

func (s *Service) channelMediaTransport(id string) (*generation.ReferenceMediaTransport, error) {
	record, err := s.repo.SystemSetting("channel_media_transport:" + id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var value generation.ReferenceMediaTransport
	if err = json.Unmarshal([]byte(record.ValueJSON), &value); err != nil {
		return nil, errors.New("渠道参考素材发送方式配置无效")
	}
	return generation.NormalizeReferenceMediaTransport(&value)
}

func saveChannelMediaTransport(repo *repository.Repository, id, actor string, value *generation.ReferenceMediaTransport) error {
	normalized, err := generation.NormalizeReferenceMediaTransport(value)
	if err != nil {
		return err
	}
	if normalized == nil {
		return nil
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	return repo.SaveSystemSetting(&model.SystemSetting{Key: "channel_media_transport:" + id, ValueJSON: string(data), UpdatedBy: actor})
}

func saveChannelWithMediaTransportInTransaction(repo *repository.Repository, channel *model.ModelChannel, actor string, value *generation.ReferenceMediaTransport, create bool) error {
	var err error
	if create {
		err = repo.Create(channel)
	} else {
		err = repo.Save(channel)
	}
	if err != nil {
		return err
	}
	return saveChannelMediaTransport(repo, channel.ID, actor, value)
}

func (s *Service) decorateChannelMediaTransport(public *PublicChannel) error {
	value, err := s.channelMediaTransport(public.ID)
	if err != nil {
		return err
	}
	public.MediaTransport = value
	return nil
}

func duplicateChannelName(name string) string {
	const suffix = " - 副本"
	base := []rune(strings.TrimSpace(name))
	if len(base) == 0 {
		base = []rune("系统渠道")
	}
	if len(base)+len([]rune(suffix)) > 80 {
		base = base[:80-len([]rune(suffix))]
	}
	return string(base) + suffix
}
