package logicalmodel

import (
	"errors"
	"strings"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Runtime) prepareChannelModelQuote(userID string, req ChannelModelQuoteRequest) (*preparedChannelModelQuote, error) {
	if strings.TrimSpace(req.ChannelID) == "" || strings.TrimSpace(req.ModelKey) == "" {
		return nil, kernel.InvalidModelSelection("报价必须指定系统渠道和模型")
	}
	if err := ValidateQuoteIntent(req.Intent); err != nil {
		return nil, err
	}
	access, err := s.deps.UserAccess(userID)
	if err != nil {
		return nil, err
	}
	input := QuoteInput(req.Intent, req.ModelKey)
	config := input["config"].(map[string]any)
	config["channelId"] = req.ChannelID
	input, err = s.resolveSystemChannelModelSelection(access, input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	if err != nil {
		return nil, err
	}
	config = input["config"].(map[string]any)
	if err := s.validateTaskCapability(input); err != nil {
		var argumentErr *generation.CapabilityArgumentError
		if errors.As(err, &argumentErr) && argumentErr != nil && argumentErr.Field != "" {
			return nil, kernel.NewModelError(kernel.ErrCodeModelCapabilityNotSupported, argumentErr.Error()).WithDetails(map[string]any{
				"field": argumentErr.Field, "issue": argumentErr.Issue, "message": argumentErr.Error(),
			})
		}
		return nil, err
	}
	SyncResolvedCapabilityOptions(input)
	estimate := billing.EstimateTaskBillingTokens(input, req.Intent.Capability)
	intent := IntentFromTaskInput(input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	order, err := s.newBillingOrderWithPriceTier(userID, "", "quote", req.ChannelID, req.ModelKey, req.Intent.Capability, "model_quote", billing.RequestedBillingQuantity(req.Intent.Capability, config), estimate, runtimeString(config["priceTierId"]), intent)
	if err != nil {
		return nil, err
	}
	return &preparedChannelModelQuote{Intent: intent, Quote: runtimeQuoteFromOrder("", order, estimate)}, nil
}

func (s *Runtime) quoteChannelModel(userID string, req ChannelModelQuoteRequest) (*LogicalModelQuote, error) {
	prepared, err := s.prepareChannelModelQuote(userID, req)
	if err != nil {
		return nil, err
	}
	return prepared.Quote, nil
}

func (s *Runtime) quoteLogicalModel(userID string, logicalModelID string, intent Intent) (*LogicalModelQuote, error) {
	if err := ValidateQuoteIntent(intent); err != nil {
		return nil, err
	}
	access, err := s.deps.UserAccess(userID)
	if err != nil {
		return nil, err
	}
	routed, err := s.resolveLogicalModel(access, logicalModelID, intent)
	if err != nil {
		return nil, err
	}
	capability := generation.NormalizeCapability(intent.Capability)
	if capability == "" {
		return nil, kernel.BadAuthRequest("报价请求缺少模型能力类型")
	}
	resolvedIntent := intent
	resolvedIntent.Options = MergeIntentDefaults(intent.Options, routed.Defaults)
	input := QuoteInput(resolvedIntent, routed.ChannelModel.ModelKey)
	providerModelKey := routed.ChannelModel.ProviderModelKey
	if routed.PriceTier != nil {
		providerModelKey = kernel.FirstNonEmpty(routed.PriceTier.ProviderModelKey, providerModelKey)
	}
	input["config"].(map[string]any)["providerModelKey"] = providerModelKey
	config, _ := input["config"].(map[string]any)
	quantity := billing.RequestedBillingQuantity(capability, config)
	if capability != "video" && capability != "audio" {
		quantity = 1
	}
	tokenEstimate := billing.EstimateTaskBillingTokens(input, capability)
	if routed.LogicalModel.PricePolicy == "channel" {
		priceTierID := ""
		if routed.PriceTier != nil {
			priceTierID = routed.PriceTier.ID
		}
		order, billingErr := s.newBillingOrderWithPriceTier(userID, "", "quote", routed.ChannelModel.ChannelID, routed.ChannelModel.ModelKey, capability, "model_quote", quantity, tokenEstimate, priceTierID, resolvedIntent)
		if billingErr != nil {
			return nil, billingErr
		}
		return runtimeQuoteFromOrder(routed.LogicalModel.ID, order, tokenEstimate), nil
	}
	if routed.LogicalModel.PricePolicy != "unified" {
		return nil, kernel.BadAuthRequest("当前模型价格策略无效")
	}
	pricing, err := access.pricing(model.PriceCurrencyCredits, routed.LogicalModel.Code)
	if err != nil {
		return nil, err
	}
	amount, quantity, err := runtimeBillingAmount(&routed.LogicalModel, &routed.ChannelModel, capability, quantity, tokenEstimate, pricing.MultiplierBPS)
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
