package app

import (
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

type ChannelModelRequest = channeladmin.ChannelModelRequest
type ChannelModelPriceTierRequest = channeladmin.ChannelModelPriceTierRequest
type AdminChannelModelFetchResult = channeladmin.AdminChannelModelFetchResult
type AdminChannelModelImportRequest = channeladmin.AdminChannelModelImportRequest
type AdminChannelModelTestResult = channeladmin.AdminChannelModelTestResult

func (s *Service) EnsureSystemChannelModels() error {
	return s.channelAdmin().EnsureSystemChannelModels()
}

func (s *Service) AdminChannelModels(actor *model.User, channelID string) ([]model.ChannelModel, error) {
	return s.channelAdmin().AdminChannelModels(actor, channelID)
}

func (s *Service) SystemChannelModel(channelID string, modelKey string) (*model.ChannelModel, error) {
	return s.channelAdmin().SystemChannelModel(channelID, modelKey)
}

func (s *Service) SystemChannelHasProtocol(channelID string, protocolType model.ChannelInterfaceType) (bool, error) {
	return s.channelAdmin().SystemChannelHasProtocol(channelID, protocolType)
}

func (s *Service) SaveAdminChannelModel(actor *model.User, channelID string, id string, req ChannelModelRequest) (*model.ChannelModel, error) {
	return s.channelAdmin().SaveAdminChannelModel(actor, channelID, id, req)
}

func (s *Service) DeleteAdminChannelModel(actor *model.User, channelID string, id string) error {
	return s.channelAdmin().DeleteAdminChannelModel(actor, channelID, id)
}

func (s *Service) DeleteAdminChannelModels(actor *model.User, channelID string, ids []string) (int64, error) {
	return s.channelAdmin().DeleteAdminChannelModels(actor, channelID, ids)
}

func normalizeChannelModelContract(channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	return channeladmin.NormalizeChannelModelContractWithRegistry(protocol.Builtins(), channel, req)
}

func (s *Service) normalizeChannelModelContract(channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	return channeladmin.NormalizeChannelModelContractWithRegistry(s.protocolRegistry(), channel, req)
}

func normalizeChannelModelContractWithRegistry(registry *protocol.Registry, channel *model.ModelChannel, req ChannelModelRequest) (string, string, string, model.ChannelInterfaceType, error) {
	return channeladmin.NormalizeChannelModelContractWithRegistry(registry, channel, req)
}

func normalizeAdminChannelModelDeleteIDs(values []string) ([]string, error) {
	return channeladmin.NormalizeAdminChannelModelDeleteIDs(values)
}

func applyChannelModelReferenceVideoBilling(item *model.ChannelModel, enabled *bool, capability string, tiers []model.ChannelModelPriceTier) error {
	if enabled != nil {
		item.ReferenceVideoBilling = *enabled
	}
	if capability != "video" {
		item.ReferenceVideoBilling = false
	}
	return validateReferenceVideoTierPrices(item.ReferenceVideoBilling, tiers)
}

func (s *Service) syncChannelModelNames(channel *model.ModelChannel) error {
	return s.repo.SyncChannelModelNames(channel.ID, time.Now())
}

func protocolCapabilityFromMetadata(metadata protocol.Metadata) string {
	if len(metadata.Categories) == 0 {
		return ""
	}
	return string(metadata.Categories[0])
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
