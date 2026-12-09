package app

import (
	"errors"
	"strings"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

type (
	LogicalModelQuote   = logicalmodel.LogicalModelQuote
	QuoteReferenceVideo = logicalmodel.QuoteReferenceVideo
)

type ChannelModelQuoteRequest struct {
	ChannelID string             `json:"channelId"`
	ModelKey  string             `json:"modelKey"`
	Intent    ModelRequestIntent `json:"intent"`
}

type preparedChannelModelQuote struct {
	Intent ModelRequestIntent
	Quote  *LogicalModelQuote
}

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

func (s *Service) QuoteChannelModel(userID string, req ChannelModelQuoteRequest) (*LogicalModelQuote, error) {
	prepared, err := s.prepareChannelModelQuote(userID, req)
	if err != nil {
		return nil, err
	}
	return prepared.Quote, nil
}

func validateQuoteIntent(intent ModelRequestIntent) error {
	return logicalmodel.ValidateQuoteIntent(logicalIntent(intent))
}

func quoteReferenceVideo(order *model.BillingOrder, estimate tokenBillingEstimate) *QuoteReferenceVideo {
	return logicalmodel.BuildQuoteReferenceVideo(order, quoteEstimateFromTokenBilling(estimate))
}

func quoteFromOrder(logicalModelID string, order *model.BillingOrder, estimate tokenBillingEstimate) *LogicalModelQuote {
	return logicalmodel.QuoteFromOrder(logicalModelID, order, quoteEstimateFromTokenBilling(estimate))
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
	return logicalmodel.QuoteInput(logicalIntent(intent), modelKey)
}

func inputConfigValue(input map[string]any, key string) any {
	return logicalmodel.InputConfigValue(input, key)
}

func cloudAgentSyncResolvedCapabilityOptions(input map[string]any) {
	logicalmodel.SyncResolvedCapabilityOptions(input)
}

func logicalIntent(intent ModelRequestIntent) logicalmodel.Intent {
	return logicalmodel.Intent{
		Capability: intent.Capability, Operation: intent.Operation,
		Inputs: cloneIntentInputs(intent.Inputs), Options: cloneIntentOptions(intent.Options),
		ReferenceVideoDurationsMs: append([]int64(nil), intent.ReferenceVideoDurationsMs...),
	}
}

func cloneIntentInputs(inputs map[string]int) map[string]int {
	if inputs == nil {
		return nil
	}
	result := make(map[string]int, len(inputs))
	for key, value := range inputs {
		result[key] = value
	}
	return result
}

func cloneIntentOptions(options map[string]any) map[string]any {
	if options == nil {
		return nil
	}
	result := make(map[string]any, len(options))
	for key, value := range options {
		result[key] = value
	}
	return result
}

func quoteEstimateFromTokenBilling(estimate tokenBillingEstimate) logicalmodel.QuoteEstimate {
	return logicalmodel.QuoteEstimate{
		InputTokens: estimate.InputTokens, OutputTokens: estimate.OutputTokens,
		Video: estimate.Video, ReferenceVideos: billing.ReferenceVideoUsage(estimate.ReferenceVideos), Err: estimate.Err,
	}
}

func logicalModelBillingAmount(logicalModel *model.LogicalModel, channelModel *model.ChannelModel, capability string, quantity int64, estimate tokenBillingEstimate, groupBPS int64) (int64, int64, error) {
	return logicalmodel.BillingAmount(logicalModel, channelModel, capability, quantity, quoteEstimateFromTokenBilling(estimate), groupBPS)
}
