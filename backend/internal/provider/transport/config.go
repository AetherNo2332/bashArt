package transport

import (
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/providercatalog"
	workflowtools "yingce/backend/internal/tools/workflow"
)

type ConfigStore interface {
	SystemChannel(string) (*model.ModelChannel, error)
	ChannelModelByKey(string, string) (*model.ChannelModel, error)
	ChannelModels(string, bool) ([]model.ChannelModel, error)
	ChannelMediaTransport(string) (*generation.ReferenceMediaTransport, error)
}
type ConfigResolver struct {
	Store     ConfigStore
	Registry  func() *protocol.Registry
	Normalize providercatalog.NormalizeCapabilityConfig
}

func (s *ConfigResolver) registry() *protocol.Registry {
	if s.Registry == nil {
		return nil
	}
	return s.Registry()
}
func (s *ConfigResolver) normalized(item *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
	return providercatalog.NormalizedChannelModelCapability(&providercatalog.CapabilityRecord{Capability: item.Capability, ConfigJSON: item.CapabilityConfigJSON, Protocol: string(item.Protocol), ProviderModelKey: item.ProviderModelKey, ModelKey: item.ModelKey}, s.Normalize, s.registry())
}

// ResolveConfig adapts the resolver to the generation config port.
func (s *ConfigResolver) ResolveConfig(config generation.Config) (generation.Config, error) {
	return s.Resolve(config)
}

func (s *ConfigResolver) Resolve(config generation.Config) (generation.Config, error) {
	if s.Ready() != nil {
		return generation.Config{}, generation.ErrExecutionUnavailable
	}
	headers, err := outbound.NormalizeOutboundHeadersForAPI(config.Headers)
	if err != nil {
		return generation.Config{}, err
	}
	config.Headers = headers
	if workflowtools.IsRunningHubInterface(config.InterfaceType) && strings.TrimSpace(config.BaseURL) == "" {
		config.BaseURL = "https://www.runninghub.cn"
	}
	channelID := strings.TrimSpace(config.ChannelID)
	if channelID == "" {
		channelID = SystemChannelIDFromBaseURL(config.BaseURL)
	}
	if channelID == "" {
		if _, err := outbound.ValidateOutboundURLForAPI(config.BaseURL); err != nil {
			return generation.Config{}, err
		}
		return config, nil
	}
	channel, err := s.Store.SystemChannel(channelID)
	if err != nil {
		return generation.Config{}, errors.New("系统渠道不存在或已停用")
	}
	modelKey := strings.TrimPrefix(strings.TrimSpace(config.ChannelModelKey), "models/")
	requestedModel := strings.TrimPrefix(strings.TrimSpace(config.Model), "models/")
	if modelKey == "" {
		modelKey = requestedModel
	}
	if modelKey == "" {
		modelKey, err = s.defaultProviderChannelModelKey(channel)
		if err != nil {
			return generation.Config{}, err
		}
	}
	if _, err := outbound.ValidateOutboundURLForAPI(channel.BaseURL); err != nil {
		return generation.Config{}, err
	}
	config.ChannelID = channel.ID
	config.APIFormat = channel.APIFormat
	channelModel, modelErr := s.Store.ChannelModelByKey(channel.ID, modelKey)
	if modelErr != nil {
		// ModelsJSON 只是旧渠道表上的目录缓存。SKU 合并后它不能代表可执行模型，
		// 唯一授权来源必须是已启用的 channel_models 记录。
		return generation.Config{}, errors.New("当前系统渠道未授权该模型")
	}
	if channelModel.Protocol == "" {
		return generation.Config{}, errors.New("当前模型尚未配置请求协议")
	}
	if generation.NormalizeCapability(channelModel.Capability) == "text" {
		// Admission strips client capabilities; restore the authoritative text
		// contract for both queued tasks and Agent steps before resolving thinking.
		config.CapabilityConfig, err = s.normalized(channelModel)
		if err != nil {
			return generation.Config{}, kernel.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
		}
	}
	providerModelKey, err := provider.ResolvePriceTierProviderModel(config.ProviderModelKey, config.PriceTierID, modelKey, requestedModel, channelModel.PriceTiers)
	if err != nil {
		return generation.Config{}, err
	}
	config.InterfaceType = string(channelModel.Protocol)
	config.APIFormat = generation.ChannelAPIFormatForProtocol(channel.APIFormat, channelModel.Protocol)
	config.BaseURL = channel.BaseURL
	config.APIKey = channel.APIKey
	config.SecretKey = channel.SecretKey
	config.Headers, err = outbound.ParseOutboundHeadersJSONForAPI(channel.HeadersJSON)
	if err != nil {
		return generation.Config{}, err
	}
	if err := s.applyProviderMediaTransport(&config, channel, channelModel); err != nil {
		return generation.Config{}, err
	}
	config.ChannelModelKey = modelKey
	config.ProviderModelKey = providerModelKey
	config.Model = kernel.FirstNonEmpty(providerModelKey, channelModel.ProviderModelKey, modelKey)
	return config, nil
}

func (s *ConfigResolver) defaultProviderChannelModelKey(channel *model.ModelChannel) (string, error) {
	modelKey := ""
	channelModels, listErr := s.Store.ChannelModels(channel.ID, false)
	if listErr != nil {
		return "", listErr
	}
	if len(channelModels) > 0 {
		modelKey = channelModels[0].ModelKey
	} else {
		models := []string{}
		_ = json.Unmarshal([]byte(channel.ModelsJSON), &models)
		models = kernel.UniqueNonEmpty(models)
		if len(models) == 0 {
			return "", errors.New("系统渠道未配置可用模型")
		}
		modelKey = models[0]
	}
	return modelKey, nil
}

func (s *ConfigResolver) applyProviderMediaTransport(config *generation.Config, channel *model.ModelChannel, channelModel *model.ChannelModel) error {
	channelTransport, err := s.Store.ChannelMediaTransport(channel.ID)
	if err != nil {
		return err
	}
	modelCapability, err := generation.DecodeModelCapabilityConfig(channelModel.CapabilityConfigJSON)
	if err != nil {
		return err
	}
	var modelTransport *generation.ReferenceMediaTransport
	if modelCapability != nil {
		modelTransport = modelCapability.MediaTransport
	}
	modelTransport, err = generation.NormalizeReferenceMediaTransport(modelTransport)
	if err != nil {
		return err
	}
	config.SetMediaTransport(generation.ResolveReferenceMediaTransport(channelTransport, modelTransport))
	return nil
}

func SystemChannelIDFromBaseURL(baseURL string) string {
	value := strings.TrimSpace(baseURL)
	lowerValue := strings.ToLower(value)
	for _, marker := range []string{"/api/ai/system/", "/api/"} {
		index := strings.LastIndex(lowerValue, marker)
		if index < 0 {
			continue
		}
		id := strings.Trim(value[index+len(marker):], "/")
		if queryIndex := strings.IndexAny(id, "?#"); queryIndex >= 0 {
			id = id[:queryIndex]
		}
		if slash := strings.Index(id, "/"); slash >= 0 {
			continue
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		switch strings.ToLower(id) {
		case "v1", "v1beta", "v2", "v3", "plan", "ai":
			continue
		default:
			return id
		}
	}
	return ""
}
