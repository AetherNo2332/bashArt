// 渠道模型价格档：选择器规范化、档位能力与计价校验、摘要回填。

package channeladmin

import (
	"fmt"
	"sort"
	"strings"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/model"
	protocolcontract "yingce/backend/internal/protocol"
)

func (s *Runtime) validateChannelModelTierCapabilities(tiers []model.ChannelModelPriceTier, rawCapabilityConfig string, capability string, protocol string) error {
	if capability == "image" {
		return s.validateImageModelTierPricing(tiers, rawCapabilityConfig, protocol)
	}
	if capability != "video" {
		return nil
	}
	config, err := DecodeModelCapabilityConfig(rawCapabilityConfig)
	if err != nil || config == nil || config.Video == nil {
		return kernel.BadAuthRequest("视频模型能力配置无效，无法校验价格档规格")
	}
	resolutionSupported := make(map[string]bool, len(config.Video.Resolutions))
	for _, resolution := range config.Video.Resolutions {
		resolutionSupported[normalizeChannelModelTierResolution(resolution)] = true
	}
	// Keep preset prices when narrowing the selected list; tasks use only selected values.
	if config.Video.FixedScreenSpec != nil {
		for _, resolution := range config.Video.FixedScreenSpec.Resolutions {
			resolutionSupported[normalizeChannelModelTierResolution(resolution)] = true
		}
	}
	durationSupported := make(map[int]bool, len(config.Video.Duration.Values))
	for _, seconds := range config.Video.Duration.Values {
		durationSupported[seconds] = true
	}
	for _, tier := range tiers {
		if err := validateVideoTierCapability(tier, config.Video, resolutionSupported, durationSupported); err != nil {
			return err
		}
	}

	return nil
}

func (s *Runtime) validateImageModelTierPricing(tiers []model.ChannelModelPriceTier, rawCapabilityConfig, protocol string) error {
	config, err := DecodeModelCapabilityConfig(rawCapabilityConfig)
	if err != nil || config == nil || config.Image == nil {
		return kernel.BadAuthRequest("图片模型能力配置无效，无法校验价格档规格")
	}
	image := config.Image
	if image.Parameters != nil {
		for _, tier := range tiers {
			if err := s.validateImageParameterPriceSelector(image.Parameters, tier.Selector); err != nil {
				return err
			}
		}
		return nil
	}
	normalizeLegacyImageResolutionConfig(protocol, image)
	for _, tier := range tiers {
		if value := strings.TrimSpace(tier.Selector["imageResolution"]); value != "" && value != "*" {
			if !image.Resolution.Supported {
				return kernel.BadAuthRequest("价格档使用了未启用的图片分辨率条件")
			}
			if !containsCapabilityString(image.Resolution.Values, value) {
				return kernel.BadAuthRequest("价格档分辨率不在该图片模型支持范围内：" + value)
			}
		}
		if value := strings.TrimSpace(tier.Selector["quality"]); value != "" && value != "*" {
			if image.Quality.Supported {
				if !containsCapabilityString(image.Quality.Values, value) {
					return kernel.BadAuthRequest("价格档质量不在该图片模型支持范围内：" + value)
				}
			} else if !legacyImageResolutionProtocol(protocol) || !image.Resolution.Supported || !containsCapabilityString(image.Resolution.Values, value) {
				return kernel.BadAuthRequest("价格档使用了未启用的图片质量条件")
			}
		}
	}
	return nil
}

// syncLogicalModelsFromChannelModel 只失效路由目录。系统渠道 SKU 与前台模型目录
// 分别维护：保存渠道模型绝不能自动创建、覆盖或删除前台模型及其线路配置。
func (s *Runtime) syncLogicalModelsFromChannelModel(actor *model.User, channelModel *model.ChannelModel) error {
	_ = actor
	_ = channelModel
	s.invalidateRouteCatalog()
	return nil
}

func supportsTokenBilling(capability string, _ model.ChannelInterfaceType) bool {
	return capability == "text" || capability == "video"
}

func (s *Runtime) normalizeChannelModelPriceTiers(req ChannelModelRequest, capability string, protocol model.ChannelInterfaceType, fallbackProviderModelKey string) ([]model.ChannelModelPriceTier, error) {
	inputs := req.PriceTiers
	// 兼容旧管理 API：没有 priceTiers 的请求等价于一个默认价格档。
	if len(inputs) == 0 {
		enabled := true
		inputs = []ChannelModelPriceTierRequest{{
			Resolution: "*", VideoSeconds: 0, ProviderModelKey: fallbackProviderModelKey,
			BillingMode: req.BillingMode, UnitPriceMicrocredits: req.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits: req.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: req.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits: req.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: req.CacheWriteTokenPriceMicrocredits,
			PriceConfigured: req.PriceConfigured, Enabled: &enabled,
		}}
	}
	result := make([]model.ChannelModelPriceTier, 0, len(inputs))
	seen := make(map[string]bool, len(inputs))
	for _, input := range inputs {
		var parameters []protocolcontract.ImageParameter
		if req.CapabilityConfig != nil && req.CapabilityConfig.Image != nil {
			parameters = req.CapabilityConfig.Image.Parameters
		}
		selector, resolution, videoSeconds, selectorErr := s.normalizeChannelModelTierSelector(capability, input, parameters)
		if selectorErr != nil {
			return nil, selectorErr
		}
		_, key, keyErr := model.CanonicalSKUSelector(selector)
		if keyErr != nil {
			return nil, keyErr
		}
		if seen[key] {
			return nil, kernel.BadAuthRequest("同一个操作和规格组合只能配置一个价格档")
		}
		seen[key] = true
		billingMode := strings.TrimSpace(input.BillingMode)
		if billingMode == "" {
			billingMode = "fixed_request"
		}
		if err := s.validateChannelModelTierPricing(capability, protocol, billingMode, input); err != nil {
			return nil, err
		}
		rules, rulesErr := s.normalizeTokenPriceRules(capability, billingMode, input.TokenPriceRulesEnabled, input.TokenPriceRules)
		if rulesErr != nil {
			return nil, rulesErr
		}
		id, idErr := s.repo.NextPrefixedID("PTIER")
		if idErr != nil {
			return nil, idErr
		}
		enabled := input.Enabled == nil || *input.Enabled
		result = append(result, model.ChannelModelPriceTier{
			CostPricing:                         input.CostPricing,
			ID:                                  id,
			SelectorKey:                         key,
			SelectorJSON:                        key,
			Selector:                            selector,
			Resolution:                          resolution,
			VideoSeconds:                        videoSeconds,
			ProviderModelKey:                    strings.TrimPrefix(strings.TrimSpace(kernel.FirstNonEmpty(input.ProviderModelKey, fallbackProviderModelKey)), "models/"),
			BillingMode:                         billingMode,
			UnitPriceMicrocredits:               input.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits:         input.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:        input.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:        input.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits:    input.CacheWriteTokenPriceMicrocredits,
			TokenPriceRulesEnabled:              input.TokenPriceRulesEnabled && len(rules) > 0,
			TokenPriceRules:                     rules,
			ReferenceVideoUnitPriceMicrocredits: input.ReferenceVideoUnitPriceMicrocredits,
			ReferenceVideoOutputTokenPriceMicrocredits: input.ReferenceVideoOutputTokenPriceMicrocredits,
			PriceConfigured: input.PriceConfigured,
			Enabled:         enabled,
			PriceVersion:    1,
		})
	}
	return result, nil
}

// normalizeTokenPriceRules 校验并规范化分时与上下文规则。规则只对文本 Token 档有意义；
// 其他计费方式提交非空规则时直接拒绝，避免管理员误以为规则已生效。
func (s *Runtime) normalizeTokenPriceRules(capability string, billingMode string, enabled bool, inputs []model.TokenPriceRule) ([]model.TokenPriceRule, error) {
	if len(inputs) == 0 {
		if enabled {
			return nil, kernel.BadAuthRequest("启用分时与上下文价格时至少需要一条规则")
		}
		return []model.TokenPriceRule{}, nil
	}
	if capability != "text" || billingMode != "token" {
		return nil, kernel.BadAuthRequest("分时与上下文价格仅支持文本模型的 Token 计费")
	}
	if len(inputs) > model.MaxTokenPriceRules {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("每个价格档最多配置 %d 条分时与上下文规则", model.MaxTokenPriceRules))
	}
	result := make([]model.TokenPriceRule, 0, len(inputs))
	for index, input := range inputs {
		fail := func(text string) error {
			return kernel.BadAuthRequest(fmt.Sprintf("分时规则 %d：%s", index+1, text))
		}
		days := make([]int, 0, 7)
		seen := map[int]bool{}
		for _, day := range input.Weekdays {
			if day < 1 || day > 7 {
				return nil, fail("星期只能是周一到周日")
			}
			if !seen[day] {
				seen[day] = true
				days = append(days, day)
			}
		}
		if len(days) == 0 {
			return nil, fail("请至少选择一天")
		}
		sort.Ints(days)
		start, err := model.ParseTokenPriceClock(input.Start, false)
		if err != nil {
			return nil, fail("开始时间必须是 00:00 到 23:59")
		}
		end, err := model.ParseTokenPriceClock(input.End, true)
		if err != nil {
			return nil, fail("结束时间必须是 00:01 到 24:00")
		}
		if start >= end {
			return nil, fail("结束时间必须晚于开始时间；跨零点请拆成两条规则")
		}
		if input.MinInputTokens < 0 || input.MaxInputTokens < 0 {
			return nil, fail("输入上下文 Token 不能小于 0")
		}
		if input.MaxInputTokens > 0 && input.MaxInputTokens <= input.MinInputTokens {
			return nil, fail("输入上下文上限必须大于下限")
		}
		if err := s.validateTokenPrices(capability, input.InputTokenPriceMicrocredits, input.OutputTokenPriceMicrocredits, input.CachedTokenPriceMicrocredits, input.CacheWriteTokenPriceMicrocredits); err != nil {
			return nil, fail(err.Error())
		}
		result = append(result, model.TokenPriceRule{
			Enabled: input.Enabled, Weekdays: days,
			Start: fmt.Sprintf("%02d:%02d", start/60, start%60), End: fmt.Sprintf("%02d:%02d", end/60, end%60),
			MinInputTokens: input.MinInputTokens, MaxInputTokens: input.MaxInputTokens,
			InputTokenPriceMicrocredits: input.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: input.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits: input.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: input.CacheWriteTokenPriceMicrocredits,
		})
	}
	return result, nil
}

func (s *Runtime) validateChannelModelTierPricing(capability string, protocol model.ChannelInterfaceType, billingMode string, input ChannelModelPriceTierRequest) error {
	if err := s.validateCreditCostPricing(capability, billingMode, input.CostPricing); err != nil {
		return err
	}
	if billingMode != "fixed_request" && billingMode != "per_second" && billingMode != "token" {
		return kernel.BadAuthRequest("模型计费方式仅支持按次、按秒或 Token")
	}
	if billingMode == "per_second" && capability != "video" && capability != "audio" {
		return kernel.BadAuthRequest("只有视频或音频模型可以按秒计费")
	}
	if billingMode == "token" && !supportsTokenBilling(capability, protocol) {
		return kernel.BadAuthRequest("Token 计费仅支持文本和视频模型")
	}
	for _, price := range []int64{input.UnitPriceMicrocredits, input.InputTokenPriceMicrocredits, input.OutputTokenPriceMicrocredits, input.CachedTokenPriceMicrocredits, input.CacheWriteTokenPriceMicrocredits, input.ReferenceVideoUnitPriceMicrocredits, input.ReferenceVideoOutputTokenPriceMicrocredits} {
		if price < 0 {
			return kernel.BadAuthRequest("模型积分价格不能小于 0")
		}
	}
	if capability != "video" && (input.ReferenceVideoUnitPriceMicrocredits != 0 || input.ReferenceVideoOutputTokenPriceMicrocredits != 0 ||
		input.CostPricing.ReferenceVideoUnitPriceMicrocredits != 0 || input.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits != 0) {
		return kernel.BadAuthRequest("只有视频模型可以配置带参考视频的价格")
	}
	if billingMode == "token" {
		return s.validateTokenPrices(capability, input.InputTokenPriceMicrocredits, input.OutputTokenPriceMicrocredits, input.CachedTokenPriceMicrocredits, input.CacheWriteTokenPriceMicrocredits)
	}
	return s.validateTokenPrices("", input.InputTokenPriceMicrocredits, input.OutputTokenPriceMicrocredits, input.CachedTokenPriceMicrocredits, input.CacheWriteTokenPriceMicrocredits)
}

func normalizeChannelModelTierResolution(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || value == "*" || strings.EqualFold(value, "any") {
		return "*"
	}
	normalized := normalizeModelRequestOption("vquality", value)
	return strings.ToLower(strings.TrimSpace(fmt.Sprint(normalized)))
}

func (s *Runtime) applyChannelModelPriceTierSummary(item *model.ChannelModel, tiers []model.ChannelModelPriceTier) {
	item.PriceConfigured = false
	item.BillingMode = "fixed_request"
	item.UnitPriceMicrocredits = 0
	item.InputTokenPriceMicrocredits = 0
	item.OutputTokenPriceMicrocredits = 0
	item.CachedTokenPriceMicrocredits = 0
	item.CacheWriteTokenPriceMicrocredits = 0
	var summary *model.ChannelModelPriceTier
	for index := range tiers {
		tier := &tiers[index]
		if tier.Enabled && tier.PriceConfigured {
			item.PriceConfigured = true
		}
		if summary == nil || (tier.Resolution == "*" && tier.VideoSeconds == 0) {
			summary = tier
		}
	}
	if summary == nil {
		return
	}
	item.BillingMode = summary.BillingMode
	item.UnitPriceMicrocredits = summary.UnitPriceMicrocredits
	item.InputTokenPriceMicrocredits = summary.InputTokenPriceMicrocredits
	item.OutputTokenPriceMicrocredits = summary.OutputTokenPriceMicrocredits
	item.CachedTokenPriceMicrocredits = summary.CachedTokenPriceMicrocredits
	item.CacheWriteTokenPriceMicrocredits = summary.CacheWriteTokenPriceMicrocredits
}

// validateReferenceVideoTierPrices 要求开启参考视频计费的模型为每个已启用的收费按秒 / Token 档
// 配置带参考视频的价格，避免挂参考视频的请求按 0 价格结算。
func validateReferenceVideoTierPrices(enabled bool, tiers []model.ChannelModelPriceTier) error {
	if !enabled {
		return nil
	}
	for _, tier := range tiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		if tier.BillingMode == "per_second" && tier.UnitPriceMicrocredits > 0 && tier.ReferenceVideoUnitPriceMicrocredits == 0 {
			return kernel.BadAuthRequest("已开启参考视频计费，请为按秒价格档配置带参考视频的每秒价格")
		}
		if tier.BillingMode == "token" && tier.OutputTokenPriceMicrocredits > 0 && tier.ReferenceVideoOutputTokenPriceMicrocredits == 0 {
			return kernel.BadAuthRequest("已开启参考视频计费，请为 Token 价格档配置带参考视频的 Token 价格")
		}
		// 成本价同样分两套：配置了成本的档必须填写带参考视频成本价，否则挂参考视频的订单会记成 0 成本。
		cost := tier.CostPricing
		if !cost.Configured {
			continue
		}
		if tier.BillingMode == "per_second" && cost.UnitPriceMicrocredits > 0 && cost.ReferenceVideoUnitPriceMicrocredits == 0 {
			return kernel.BadAuthRequest("已开启参考视频计费，请为按秒价格档配置带参考视频的每秒成本价")
		}
		if tier.BillingMode == "token" && cost.OutputTokenPriceMicrocredits > 0 && cost.ReferenceVideoOutputTokenPriceMicrocredits == 0 {
			return kernel.BadAuthRequest("已开启参考视频计费，请为 Token 价格档配置带参考视频的 Token 成本价")
		}
	}
	return nil
}

func validateVideoTierCapability(tier model.ChannelModelPriceTier, profile *VideoCapabilityConfig, resolutionSupported map[string]bool, durationSupported map[int]bool) error {
	if tier.Resolution != "*" && !resolutionSupported[normalizeChannelModelTierResolution(tier.Resolution)] {
		return kernel.BadAuthRequest("价格档分辨率不在该视频模型支持范围内：" + tier.Resolution)
	}
	if tier.VideoSeconds == 0 {
		return nil
	}
	if !videoDurationSupported(profile) {
		return nil
	}
	if profile.Duration.Selection == "enum" && !durationSupported[tier.VideoSeconds] {
		return kernel.BadAuthRequest(fmt.Sprintf("价格档时长 %d 秒不在该视频模型支持范围内", tier.VideoSeconds))
	}
	if profile.Duration.Selection == "range" && (tier.VideoSeconds < profile.Duration.Min || tier.VideoSeconds > profile.Duration.Max || (profile.Duration.Step > 0 && (tier.VideoSeconds-profile.Duration.Min)%profile.Duration.Step != 0)) {
		return kernel.BadAuthRequest(fmt.Sprintf("价格档时长 %d 秒不在该视频模型支持范围内", tier.VideoSeconds))
	}
	return nil
}
