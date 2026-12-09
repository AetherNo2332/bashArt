package logicalmodel

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logging"
	"yingce/backend/internal/model"
)

func (s *Runtime) modelCatalog(access *Access, intent *Intent) (*ModelCatalogResponse, error) {
	// 两个集合都初始化成非 nil 空切片：空目录要发 []，不能因为“没有模型”而丢掉字段。
	response := &ModelCatalogResponse{Models: []json.RawMessage{}, Channels: []PublicChannelCatalog{}}
	channels, err := s.publicSystemChannelCatalog(access, intent)
	if err != nil {
		return nil, err
	}
	response.Source = ModelCatalogSourceSystem
	response.Channels = append(response.Channels, channels...)
	if availability, availabilityErr := s.publicModelAvailability(response.Channels, time.Now().UTC()); availabilityErr != nil {
		// Historical analytics are additive. A delayed or unavailable log store
		// must not hide the existing catalog or change route selection behavior.
		slog.Warn("public model availability metrics unavailable", "error", availabilityErr)
	} else {
		attachPublicModelAvailability(response.Channels, availability)
	}
	return response, nil
}

func (s *Runtime) publicSystemChannelCatalog(access *Access, intent *Intent) ([]PublicChannelCatalog, error) {
	if access == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	policy, err := s.deps.CreditPolicy()
	if err != nil {
		return nil, err
	}
	channels, err := s.repo.SystemChannels(true)
	if err != nil {
		return nil, err
	}
	result := make([]PublicChannelCatalog, 0, len(channels))
	for _, channel := range channels {
		if !channel.Enabled || !access.allowsChannel(channel.ID) {
			continue
		}
		channelModels, err := s.repo.ChannelModels(channel.ID, false)
		if err != nil {
			return nil, err
		}
		publicModels := s.publicModelsForChannel(channelModels, access, intent, policy)
		if len(publicModels) > 0 {
			// 系统渠道的真实名称属于内部部署信息（供应商、中转站、内部命名等），
			// 不得通过普通用户可访问的创作目录泄漏。前端只依赖 ID 做分组，名称留空后由客户端统一展示为“系统模型”。
			result = append(result, PublicChannelCatalog{
				ID:          channel.ID,
				Name:        "",
				DisplayName: "",
				SortOrder:   channel.SortOrder,
				Models:      publicModels,
			})
		}
	}
	return result, nil
}

func (s *Runtime) sanitizeChannelModel(cm *model.ChannelModel) (PublicChannelModel, error) {
	if cm == nil {
		return PublicChannelModel{}, fmt.Errorf("渠道模型为空")
	}
	normalized, err := s.normalizedChannelModelCapability(cm)
	if err != nil {
		return PublicChannelModel{}, err
	}
	// 仓储层已预加载价格档；这里只发布当前启用且价格字段自洽的活动档位。
	priceTiers := cm.PriceTiers
	referenceVideoBilling := cm.Capability == "video" && cm.ReferenceVideoBilling
	publicTiers := make([]PublicChannelModelPriceTier, 0, len(priceTiers))
	for _, tier := range priceTiers {
		if !tier.Enabled || !tier.PriceConfigured || !billing.ValidatePriceTierPrice(&tier, cm.Capability, cm.Protocol) {
			continue
		}
		if normalized != nil && normalized.Image != nil && normalized.Image.Parameters != nil {
			if ValidateImageParameterPriceSelector(normalized.Image.Parameters, model.DecodeSKUSelector(tier.SelectorJSON)) != nil {
				continue
			}
		}
		publicTiers = append(publicTiers, PublicChannelModelPriceTier{
			ID:                               tier.ID,
			Selector:                         model.DecodeSKUSelector(tier.SelectorJSON),
			Resolution:                       tier.Resolution,
			VideoSeconds:                     tier.VideoSeconds,
			BillingMode:                      tier.BillingMode,
			UnitPriceMicrocredits:            tier.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits:      tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:     tier.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:     tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
			TokenPriceRules:                  publicTokenPriceRules(cm.Capability, tier),
		})
		if referenceVideoBilling {
			publicTiers[len(publicTiers)-1].ReferenceVideoUnitPriceMicrocredits = tier.ReferenceVideoUnitPriceMicrocredits
			publicTiers[len(publicTiers)-1].ReferenceVideoOutputTokenPriceMicrocredits = tier.ReferenceVideoOutputTokenPriceMicrocredits
		}
	}
	// 展示价格和 Available 必须从同一批有效档位派生，不能回退旧标量价格制造“可用”假象。
	pricingMode, displayPrice, priceLabel := computeChannelModelPriceDisplay(cm, publicTiers)
	var capabilityConfig map[string]any
	if normalized != nil {
		capabilityConfig, err = modelCapabilityConfigToMap(normalized)
		if err != nil {
			return PublicChannelModel{}, fmt.Errorf("投影渠道模型能力配置失败：%w", err)
		}
	}
	var defaultOptions map[string]any
	var capabilitySpec *generation.CapabilitySpec
	if normalized != nil {
		spec, specErr := generation.CapabilitySpecFromModelCapabilityConfig(normalized, cm.Capability)
		if specErr != nil {
			return PublicChannelModel{}, fmt.Errorf("投影渠道模型默认参数失败：%w", specErr)
		}
		capabilitySpec = &spec
		defaultOptions, err = channelModelDefaultOptions(*cm, spec, s)
		if err != nil {
			return PublicChannelModel{}, err
		}
	}
	return PublicChannelModel{
		ID:                    cm.ID,
		ModelKey:              cm.ModelKey,
		ChannelLabel:          kernel.FirstNonEmpty(cm.ChannelLabel, cm.ProviderModelKey, cm.ModelKey),
		ExplicitChannelLabel:  cm.ChannelLabel,
		Tags:                  cm.Tags,
		Description:           cm.Description,
		DisplayName:           cm.DisplayName,
		SortOrder:             cm.SortOrder,
		Icon:                  cm.Icon,
		Capability:            cm.Capability,
		Protocol:              cm.Protocol,
		TextWire:              s.deps.TextWire(cm.Capability, cm.Protocol),
		CapabilityConfig:      capabilityConfig,
		CapabilitySpec:        capabilitySpec,
		DefaultOptions:        defaultOptions,
		PriceTiers:            publicTiers,
		PricingMode:           pricingMode,
		DisplayPrice:          displayPrice,
		PriceLabel:            priceLabel,
		Available:             len(publicTiers) > 0,
		ReferenceVideoBilling: referenceVideoBilling,
	}, nil
}

func (s *Runtime) ecommerceChannelModelMatchesIntent(id string, vision bool) (bool, error) {
	item, err := s.repo.ChannelModel(id)
	if err != nil {
		return false, err
	}
	intent := Intent{Capability: "text"}
	if vision {
		intent.Inputs = map[string]int{"image": 1}
	}
	return s.channelModelMatchesIntent(item, &intent)
}

func (s *Runtime) channelModelMatchesIntent(cm *model.ChannelModel, intent *Intent) (bool, error) {
	if cm == nil || intent == nil {
		return true, nil
	}
	if generation.NormalizeCapability(intent.Capability) != "" && generation.NormalizeCapability(cm.Capability) != generation.NormalizeCapability(intent.Capability) {
		return false, nil
	}
	if generation.NormalizeCapability(cm.Capability) == "audio" {
		return true, nil
	}
	config, err := s.normalizedChannelModelCapability(cm)
	if err != nil {
		return false, err
	}
	spec, err := generation.CapabilitySpecFromModelCapabilityConfig(config, cm.Capability)
	if err != nil {
		return false, err
	}
	match := MatchCapability(spec, *intent)
	return match.Matched, nil
}

func modelCapabilityConfigToMap(config *generation.ModelCapabilityConfig) (map[string]any, error) {
	if config == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	if err := decodeRuntimeJSON(encoded, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// Corrupt individual models are isolated only in catalog reads. Admission still
// validates their persisted contracts and fails closed.
func (s *Runtime) publicModelsForChannel(channelModels []model.ChannelModel, access *Access, intent *Intent, policy billing.CreditPolicy) []PublicChannelModel {
	publicModels := make([]PublicChannelModel, 0, len(channelModels))
	for _, cm := range channelModels {
		if !cm.Enabled {
			continue
		}
		// 目录是读路径：单个损坏模型应被隔离并记录诊断，不能拖垮其余可用模型；
		// 同一记录进入任务创建写路径时会失败关闭，不会绕过能力合同。
		if intent != nil {
			matched, matchErr := s.channelModelMatchesIntent(&cm, intent)
			if matchErr != nil {
				if logging.Every("catalog-omit:"+cm.ID, 10*time.Minute) {
					slog.Warn("system channel model omitted from catalog", "id", cm.ID, "reason", "invalid capability", "error", matchErr)
				}
				continue
			}
			if !matched {
				continue
			}
		}
		publicModel, sanitizeErr := s.sanitizeChannelModel(&cm)
		if sanitizeErr == nil {
			sanitizeErr = s.applyGroupCatalogPricing(policy, access, &cm, &publicModel)
		}
		if sanitizeErr != nil {
			if logging.Every("catalog-omit:"+cm.ID, 10*time.Minute) {
				slog.Warn("system channel model omitted from catalog", "id", cm.ID, "error", sanitizeErr)
			}
			continue
		}
		publicModels = append(publicModels, publicModel)
	}
	return publicModels
}
