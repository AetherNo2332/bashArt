package app

import (
	"context"
	"time"
	taskmod "yingce/backend/internal/task"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
)

type platformHost struct {
	svc *Service
}

func (h platformHost) RequireAdmin(user *model.User) error {
	return h.svc.RequireAdmin(user)
}

func (h platformHost) AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	return h.svc.appendAdminAudit(actor, action, targetType, targetID, summary, metadata)
}

func (h platformHost) ChannelConcurrencyLimit(channelID string) (int, error) {
	channel, err := h.svc.repo.SystemChannel(channelID)
	if err != nil {
		return 0, err
	}
	return channel.ConcurrencyLimit, nil
}

// Platform shares policy caches and coordination with HTTP and background consumers.
func (s *Service) Platform() *platform.Service {
	if s == nil {
		return platform.New(nil, nil, nil)
	}
	s.workerRuntimeMu.Lock()
	defer s.workerRuntimeMu.Unlock()
	if s.platform == nil {
		s.platform = platform.New(s.repo, s.coordinator, platformHost{svc: s})
	}
	return s.platform
}

func (s *Service) channelAdmin() *channeladmin.Service {
	return channeladmin.New(s.repo, channeladmin.Deps{
		EncryptSecret:          s.encryptSettingSecret,
		DecryptSecret:          s.decryptSettingSecret,
		InvalidateRouteCatalog: s.invalidateRouteCatalog,
		DecodeCapability:       DecodeModelCapabilityConfig,
		NormalizeCapabilityForModel: func(capability string, protocol string, modelName string, input *ModelCapabilityConfig, registries ...*protocol.Registry) (*ModelCapabilityConfig, error) {
			return NormalizeModelCapabilityConfigForModel(capability, protocol, modelName, input, registries...)
		},
		ProtocolRegistry:           s.protocolRegistry,
		NormalizePriceTiers:        s.normalizeChannelModelPriceTiers,
		ApplyPriceTierSummary:      s.applyChannelModelPriceTierSummary,
		ValidateTierCapabilities:   validateChannelModelTierCapabilities,
		ApplyReferenceVideoBilling: applyChannelModelReferenceVideoBilling,
		RuntimePolicy:              s.Platform().RuntimePolicy,
		StorageUsage: func(userID string, now time.Time, observe bool) (*channeladmin.StorageUsage, error) {
			usage, err := s.ComputeAccountStorageStatus(userID, now, observe)
			if err != nil {
				return nil, err
			}
			return &channeladmin.StorageUsage{
				UsedBytes: usage.UsedBytes, TotalBytes: usage.TotalBytes, BaseBytes: usage.BaseBytes,
				PurchasedBytes: usage.PurchasedBytes, NextExpiresAt: usage.NextExpiresAt,
				OverLimit: usage.OverLimit, OverLimitSince: usage.OverLimitSince,
				ReadOnlyAt: usage.ReadOnlyAt, ReadOnly: usage.ReadOnly,
			}, nil
		},
		SanitizeTaskNote: taskmod.UserFacingError,
	})
}

func (s *Service) PublicSystemChannels() ([]PublicModelChannel, error) {
	channels, err := s.channelAdmin().PublicSystemChannels()
	if err != nil {
		return nil, err
	}
	result := make([]PublicModelChannel, 0, len(channels))
	for _, channel := range channels {
		result = append(result, publicChannelFromDomain(channel))
	}
	return result, nil
}

func (s *Service) SystemChannel(id string) (*model.ModelChannel, error) {
	return s.channelAdmin().SystemChannel(id)
}

func (s *Service) adminSystemChannel(id string) (*model.ModelChannel, error) {
	return s.channelAdmin().AdminSystemChannel(id)
}

func (s *Service) encryptSystemChannelSecrets(channel *model.ModelChannel) error {
	return s.channelAdmin().EncryptSystemChannelSecrets(channel)
}

func (s *Service) decryptSystemChannelSecrets(channel *model.ModelChannel) error {
	return s.channelAdmin().DecryptSystemChannelSecrets(channel)
}

func (s *Service) AdminSystemChannelPage(actor *model.User, query AdminListQuery) (*AdminChannelPage, error) {
	page, err := s.channelAdmin().AdminSystemChannelPage(actor, query.Keyword, query.Status, query.Page, query.Limit)
	if err != nil {
		return nil, err
	}
	result := &AdminChannelPage{Total: page.Total, Page: page.Page, Limit: page.Limit, Channels: make([]PublicModelChannel, 0, len(page.Channels))}
	for _, channel := range page.Channels {
		result.Channels = append(result.Channels, publicChannelFromDomain(channel))
	}
	return result, nil
}

func (s *Service) CreateSystemChannel(ctx context.Context, actor *model.User, req ChannelRequest) (*PublicModelChannel, error) {
	channel, err := s.channelAdmin().CreateSystemChannel(ctx, actor, channelInputFromApp(req))
	if err != nil {
		return nil, err
	}
	public := publicChannelFromDomain(*channel)
	return &public, nil
}

func (s *Service) DuplicateSystemChannel(ctx context.Context, actor *model.User, id string) (*PublicModelChannel, error) {
	channel, err := s.channelAdmin().DuplicateSystemChannel(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	public := publicChannelFromDomain(*channel)
	return &public, nil
}

func (s *Service) UpdateSystemChannel(ctx context.Context, actor *model.User, id string, req ChannelRequest) (*PublicModelChannel, error) {
	channel, err := s.channelAdmin().UpdateSystemChannel(ctx, actor, id, channelInputFromApp(req))
	if err != nil {
		return nil, err
	}
	public := publicChannelFromDomain(*channel)
	return &public, nil
}

func (s *Service) DeleteSystemChannel(ctx context.Context, actor *model.User, id string) error {
	return s.channelAdmin().DeleteSystemChannel(ctx, actor, id)
}

func channelInputFromApp(req ChannelRequest) channeladmin.ChannelInput {
	return channeladmin.ChannelInput{
		MediaTransport: req.MediaTransport, Name: req.Name, SortOrder: req.SortOrder,
		BaseURL: req.BaseURL, APIKey: req.APIKey, SecretKey: req.SecretKey,
		ConcurrencyLimit: req.ConcurrencyLimit, UseGlobalConcurrency: req.UseGlobalConcurrency,
		Models: req.Models, Headers: req.Headers, Enabled: req.Enabled, ProxyURL: req.ProxyURL,
	}
}

func publicChannelFromDomain(channel channeladmin.PublicChannel) PublicModelChannel {
	result := PublicModelChannel{
		MediaTransport: channel.MediaTransport, ID: channel.ID, UserID: channel.UserID, Scope: channel.Scope,
		Enabled: channel.Enabled, Name: channel.Name, SortOrder: channel.SortOrder, BaseURL: channel.BaseURL,
		APIKey: channel.APIKey, APIFormat: channel.APIFormat, ConcurrencyLimit: channel.ConcurrencyLimit,
		ProxyURL: channel.ProxyURL, Models: channel.Models, Headers: channel.Headers,
		HasAPIKey: channel.HasAPIKey, HasSecretKey: channel.HasSecretKey, CatalogProvider: channel.CatalogProvider,
		CreatedAt: channel.CreatedAt, UpdatedAt: channel.UpdatedAt,
		ModelCosts: make([]PublicChannelModelPrice, 0, len(channel.ModelCosts)),
	}
	for _, cost := range channel.ModelCosts {
		result.ModelCosts = append(result.ModelCosts, PublicChannelModelPrice{
			Model: cost.Model, DisplayName: cost.DisplayName, ChannelLabel: cost.ChannelLabel,
			Tags: cost.Tags, Description: cost.Description, Icon: cost.Icon, Capability: cost.Capability,
			Protocol: cost.Protocol, BillingMode: cost.BillingMode, UnitPriceMicrocredits: cost.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits: cost.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: cost.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits: cost.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: cost.CacheWriteTokenPriceMicrocredits,
			CapabilityConfig: cost.CapabilityConfig,
		})
	}
	return result
}

func normalizeAdminPage(page int, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}

func validateChannelSortOrder(value int) error {
	if value < 0 || value > 999999 {
		return BadAuthRequest("排序值必须是 0-999999 的整数，数值越小越靠前")
	}
	return nil
}
