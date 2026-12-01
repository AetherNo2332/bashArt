package app

import (
	"errors"
	"strings"

	"yingce/backend/internal/model"
)

// LogicalModelQuote 是创作端当前参数命中的实际供应线路报价。
// Token 视频在上游返回真实 usage 前只能预估，创建任务仍以账务预留逻辑为准。
type LogicalModelQuote struct {
	LogicalModelID     string              `json:"logicalModelId"`
	BillingMode        string              `json:"billingMode"`
	Quantity           int64               `json:"quantity"`
	AmountMicrocredits int64               `json:"amountMicrocredits"`
	Estimated          bool                `json:"estimated"`
	VideoTokenEstimate *VideoTokenEstimate `json:"videoTokenEstimate,omitempty"`
	// ReferenceVideo 仅在视频请求挂了参考视频时返回。
	ReferenceVideo *QuoteReferenceVideo `json:"referenceVideo,omitempty"`
}

type ChannelModelQuoteRequest struct {
	ChannelID string             `json:"channelId"`
	ModelKey  string             `json:"modelKey"`
	Intent    ModelRequestIntent `json:"intent"`
}

// preparedChannelModelQuote 是一次无副作用准入+报价的结果：Intent 是经渠道能力
// 默认值、规格归一和价格档选择后的有效意图；Quote 是同一批规则算出的报价。
// 公开报价与 Agent 候选共用它，不复制计价或规格归一公式。
type preparedChannelModelQuote struct {
	Intent ModelRequestIntent
	Quote  *LogicalModelQuote
}

// prepareChannelModelQuote uses the same admission/defaults/SKU selection as task
// creation, without reserving credits or submitting a provider request.
func (s *Service) prepareChannelModelQuote(userID string, req ChannelModelQuoteRequest) (*preparedChannelModelQuote, error) {
	if strings.TrimSpace(req.ChannelID) == "" || strings.TrimSpace(req.ModelKey) == "" {
		return nil, InvalidModelSelection("报价必须指定系统渠道和模型")
	}
	if err := validateQuoteIntent(req.Intent); err != nil {
		return nil, err
	}
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	input := quoteInput(req.Intent, req.ModelKey)
	config := input["config"].(map[string]any)
	config["channelId"] = req.ChannelID
	input, err = s.resolveSystemChannelModelSelection(access, input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	if err != nil {
		return nil, err
	}
	config = input["config"].(map[string]any)
	// 报价与提交共用同一份无副作用能力验证：查询不得为实际提交必然拒绝的组合报价。
	// 已知参数能力错误保留既有 field/issue，只有未知错误才按真实故障上抛。
	if err := s.ValidateTaskCapability(input); err != nil {
		var argumentErr *modelCapabilityArgumentError
		if errors.As(err, &argumentErr) && argumentErr != nil && argumentErr.Field != "" {
			return nil, NewModelError(ErrCodeModelCapabilityNotSupported, argumentErr.Error()).WithDetails(map[string]any{
				"field": argumentErr.Field, "issue": argumentErr.Issue, "message": argumentErr.Error(),
			})
		}
		return nil, err
	}
	cloudAgentSyncResolvedCapabilityOptions(input)
	estimate := estimateTaskBillingTokens(input, req.Intent.Capability)
	intent := ModelRequestIntentFromTaskInput(input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	order, err := s.newBillingOrderWithPriceTier(userID, "", "quote", req.ChannelID, req.ModelKey, req.Intent.Capability, "model_quote", requestedBillingQuantity(req.Intent.Capability, config), estimate, stringValue(config["priceTierId"]), intent)
	if err != nil {
		return nil, err
	}
	return &preparedChannelModelQuote{Intent: intent, Quote: quoteFromOrder("", order, estimate)}, nil
}

// QuoteChannelModel 保留既有创作端报价入口，行为与 prepareChannelModelQuote 一致。
func (s *Service) QuoteChannelModel(userID string, req ChannelModelQuoteRequest) (*LogicalModelQuote, error) {
	prepared, err := s.prepareChannelModelQuote(userID, req)
	if err != nil {
		return nil, err
	}
	return prepared.Quote, nil
}

func validateQuoteIntent(intent ModelRequestIntent) error {
	if intent.Capability != "text" && intent.Capability != "image" && intent.Capability != "video" && intent.Capability != "audio" {
		return BadAuthRequest("报价请求缺少有效的模型能力类型")
	}
	for _, count := range intent.Inputs {
		if count < 0 || count > 128 {
			return BadAuthRequest("报价参考素材数量必须为 0 到 128 的整数")
		}
	}
	if durations := intent.ReferenceVideoDurationsMs; len(durations) > 0 {
		if len(durations) != intent.Inputs["video"] {
			return BadAuthRequest("参考视频时长数量必须与参考视频数量一致")
		}
		for _, duration := range durations {
			if duration <= 0 || duration > maxQuoteReferenceVideoMillis {
				return BadAuthRequest("参考视频时长必须为 1 毫秒到 1 小时之间的整数")
			}
		}
	}
	return nil
}

// maxQuoteReferenceVideoMillis 限制报价声明的单个参考视频时长，避免溢出；真实任务另行实测。
const maxQuoteReferenceVideoMillis int64 = 3_600_000

// QuoteReferenceVideo 是挂参考视频时的报价构成，供创作端写出“生成 5 秒 + 参考视频 8 秒”。
type QuoteReferenceVideo struct {
	Count int `json:"count"`
	// Billed 为 true 表示参考视频按带参考视频价格计入本次费用。
	Billed           bool    `json:"billed"`
	GeneratedSeconds int64   `json:"generatedSeconds"`
	ReferenceSeconds float64 `json:"referenceSeconds"`
	// BilledSeconds 是按秒计费时计入数量的参考视频秒数（向上取整）；Token 计费为 0。
	BilledSeconds int64 `json:"billedSeconds"`
	// Estimated 表示参考视频时长未知，按 15 秒上限预估；提交后以后端实测或公式快照为准。
	Estimated bool `json:"estimated"`
}

func quoteReferenceVideo(order *model.BillingOrder, estimate tokenBillingEstimate) *QuoteReferenceVideo {
	references := estimate.ReferenceVideos
	// 按次计费与时长无关，没有“生成 N 秒 + 参考视频 M 秒”的构成可写。
	if order.Capability != "video" || references.Count == 0 || (order.BillingMode != "per_second" && order.BillingMode != "token") {
		return nil
	}
	detail := &QuoteReferenceVideo{Count: references.Count, Billed: order.ReferenceVideoBilled, ReferenceSeconds: float64(order.ReferenceVideoMillis) / 1000}
	switch order.BillingMode {
	case "per_second":
		if order.ReferenceVideoBilled {
			detail.BilledSeconds = (order.ReferenceVideoMillis + 999) / 1000
			detail.Estimated = references.Measure == nil && !references.RecordedKnown
		}
		detail.GeneratedSeconds = order.Quantity - detail.BilledSeconds
	case "token":
		if estimate.Video != nil {
			detail.GeneratedSeconds = estimate.Video.OutputSeconds
			if order.ReferenceVideoBilled {
				detail.ReferenceSeconds = estimate.Video.ReferenceSeconds
				detail.Estimated = estimate.Video.ReferenceDurationEstimated
			}
		}
	}
	return detail
}

func quoteFromOrder(logicalModelID string, order *model.BillingOrder, estimate tokenBillingEstimate) *LogicalModelQuote {
	quote := &LogicalModelQuote{LogicalModelID: logicalModelID, BillingMode: order.BillingMode, Quantity: order.Quantity, AmountMicrocredits: order.AmountMicrocredits, Estimated: order.BillingMode == "token"}
	if order.BillingMode == "token" && order.Capability == "video" {
		quote.VideoTokenEstimate = estimate.Video
		if !order.ReferenceVideoBilled {
			// 与账单一致：参考视频不计费的模型只按生成时长估算。
			quote.VideoTokenEstimate = videoTokenEstimateWithoutReferences(estimate.Video)
		}
	}
	quote.ReferenceVideo = quoteReferenceVideo(order, estimate)
	if quote.ReferenceVideo != nil && quote.ReferenceVideo.Estimated {
		quote.Estimated = true
	}
	return quote
}

func (s *Service) QuoteLogicalModel(userID string, logicalModelID string, intent ModelRequestIntent) (*LogicalModelQuote, error) {
	if err := validateQuoteIntent(intent); err != nil {
		return nil, err
	}
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	routed, err := s.ResolveLogicalModel(access, logicalModelID, intent)
	if err != nil {
		return nil, err
	}
	capability := normalizeCapability(intent.Capability)
	if capability == "" {
		return nil, BadAuthRequest("报价请求缺少模型能力类型")
	}
	resolvedIntent := intent
	resolvedIntent.Options = mergeIntentDefaults(intent.Options, routed.Defaults)
	input := quoteInput(resolvedIntent, routed.ChannelModel.ModelKey)
	providerModelKey := routed.ChannelModel.ProviderModelKey
	if routed.PriceTier != nil {
		providerModelKey = firstNonEmpty(routed.PriceTier.ProviderModelKey, providerModelKey)
	}
	input["config"].(map[string]any)["providerModelKey"] = providerModelKey
	config, _ := input["config"].(map[string]any)
	quantity := requestedBillingQuantity(capability, config)
	if capability != "video" && capability != "audio" {
		quantity = 1
	}
	tokenEstimate := estimateTaskBillingTokens(input, capability)

	if routed.LogicalModel.PricePolicy == "channel" {
		priceTierID := ""
		if routed.PriceTier != nil {
			priceTierID = routed.PriceTier.ID
		}
		order, billingErr := s.newBillingOrderWithPriceTier(userID, "", "quote", routed.ChannelModel.ChannelID, routed.ChannelModel.ModelKey, capability, "model_quote", quantity, tokenEstimate, priceTierID, resolvedIntent)
		if billingErr != nil {
			return nil, billingErr
		}
		return quoteFromOrder(routed.LogicalModel.ID, order, tokenEstimate), nil
	}

	if routed.LogicalModel.PricePolicy != "unified" {
		return nil, BadAuthRequest("当前模型价格策略无效")
	}
	pricing, err := access.pricing(model.PriceCurrencyCredits, routed.LogicalModel.Code)
	if err != nil {
		return nil, err
	}
	amount, quantity, err := logicalModelBillingAmount(&routed.LogicalModel, &routed.ChannelModel, capability, quantity, tokenEstimate, pricing.MultiplierBPS)
	if err != nil {
		return nil, err
	}
	quote := &LogicalModelQuote{
		LogicalModelID:     routed.LogicalModel.ID,
		BillingMode:        routed.LogicalModel.BillingMode,
		Quantity:           quantity,
		AmountMicrocredits: amount,
		Estimated:          routed.LogicalModel.BillingMode == "token",
	}
	if quote.Estimated && capability == "video" {
		quote.VideoTokenEstimate = tokenEstimate.Video
	}
	return quote, nil
}

func quoteInput(intent ModelRequestIntent, modelKey string) map[string]any {
	config := make(map[string]any, len(intent.Options)+1)
	for key, value := range intent.Options {
		config[key] = value
	}
	config["model"] = modelKey
	input := map[string]any{"mode": intent.Capability, "config": config}
	for kind, key := range map[string]string{"image": "referenceImages", "video": "referenceVideos", "audio": "referenceAudios"} {
		if count := intent.Inputs[kind]; count > 0 {
			references := make([]any, count)
			if kind == "video" && len(intent.ReferenceVideoDurationsMs) == count {
				for index, duration := range intent.ReferenceVideoDurationsMs {
					references[index] = map[string]any{"durationMs": duration}
				}
			}
			input[key] = references
		}
	}
	return input
}

func inputConfigValue(input map[string]any, key string) any {
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return nil
	}
	return config[key]
}

// cloudAgentSyncResolvedCapabilityOptions 让能力校验归一后的 config 覆盖此前生成的
// capabilityOptions：intent 优先读 capabilityOptions，不同步会拿旧规格核对与计价。
func cloudAgentSyncResolvedCapabilityOptions(input map[string]any) {
	config, _ := input["config"].(map[string]any)
	options, _ := input["capabilityOptions"].(map[string]any)
	if config == nil || options == nil {
		return
	}
	for _, key := range []string{"size", "quality", "imageResolution", "vquality", "videoSeconds", "videoGenerateAudio"} {
		if value, exists := config[key]; exists {
			options[key] = value
		}
	}
}
