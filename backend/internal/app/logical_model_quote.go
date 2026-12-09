package app

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"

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
		providerModelKey = kernel.FirstNonEmpty(routed.PriceTier.ProviderModelKey, providerModelKey)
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

func (s *Service) taskBillingOrder(userID string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
	enabled, err := s.Platform().FeatureEnabled(FeatureCredits)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	if task.LogicalModelID != "" {
		return s.newLogicalModelBillingOrder(userID, task, input)
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return nil, nil
	}
	channelID := strings.TrimSpace(fmt.Sprint(config["channelId"]))
	if channelID == "" {
		channelID = systemChannelIDFromBaseURL(fmt.Sprint(config["baseUrl"]))
	}
	if channelID == "" {
		return nil, nil
	}
	modelKey := strings.TrimPrefix(strings.TrimSpace(fmt.Sprint(config["model"])), "models/")
	capability := normalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = capabilityFromTaskType(task.Type)
	}
	scene := kernel.FirstNonEmpty(strings.TrimSpace(task.Operation), task.Type)
	intent := ModelRequestIntentFromTaskInput(input, task.Type, task.Operation)
	priceTierID, _ := config["priceTierId"].(string)
	return s.newBillingOrderWithPriceTier(userID, task.ID, "task:"+task.ID+":"+newID(), channelID, modelKey, capability, scene, requestedBillingQuantity(capability, config), s.estimateTaskBilling(userID, input, capability), strings.TrimSpace(priceTierID), intent)
}

func (s *Service) newLogicalModelBillingOrder(userID string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
	logicalModel, channelModel, err := s.logicalModelBillingSelection(task)
	if err != nil {
		return nil, err
	}
	config, _ := input["config"].(map[string]any)
	capability := billingCapability(input, task.Type)
	switch logicalModel.PricePolicy {
	case "channel":
		return s.newChannelPricedLogicalModelOrder(userID, task, input, config, capability, logicalModel, channelModel)
	case "unified":
		return s.newUnifiedLogicalModelOrder(userID, task, input, config, capability, logicalModel, channelModel)
	default:
		return nil, BadAuthRequest("当前模型价格策略无效")
	}
}

func (s *Service) logicalModelBillingSelection(task *model.Task) (*model.LogicalModel, *model.ChannelModel, error) {
	logicalModel, err := s.repo.LogicalModel(task.LogicalModelID)
	if err != nil || (!logicalModel.Enabled && logicalModel.ArchivedAt == nil) || logicalModel.ActiveRevisionID != task.LogicalModelRevisionID {
		return nil, nil, BadAuthRequest("所选模型计费配置已失效，请重新选择")
	}
	route, err := s.repo.LogicalModelRoute(task.RouteID)
	if err != nil || route.LogicalModelRevisionID != task.LogicalModelRevisionID || route.ChannelModelID != task.ChannelModelID {
		return nil, nil, BadAuthRequest("所选模型供应线路已更新，请重新选择")
	}
	channelModel, err := s.repo.ChannelModel(task.ChannelModelID)
	if err != nil {
		return nil, nil, BadAuthRequest("所选模型供应线路已更新，请重新选择")
	}
	return logicalModel, channelModel, nil
}

func billingCapability(input map[string]any, taskType string) string {
	capability := normalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = capabilityFromTaskType(taskType)
	}
	return capability
}

func (s *Service) newChannelPricedLogicalModelOrder(userID string, task *model.Task, input map[string]any, config map[string]any, capability string, logicalModel *model.LogicalModel, channelModel *model.ChannelModel) (*model.BillingOrder, error) {
	intent := ModelRequestIntentFromTaskInput(input, task.Type, task.Operation)
	priceTierID, _ := config["priceTierId"].(string)
	order, err := s.newBillingOrderWithPriceTier(userID, task.ID, "task:"+task.ID+":"+newID(), channelModel.ChannelID, channelModel.ModelKey, capability, kernel.FirstNonEmpty(strings.TrimSpace(task.Operation), task.Type), requestedBillingQuantity(capability, config), s.estimateTaskBilling(userID, input, capability), strings.TrimSpace(priceTierID), intent)
	if err != nil {
		return nil, err
	}
	// 用户账单只显示前台模型，供应线路仍保留在内部归属字段中。
	order.Model = logicalModel.Code
	return order, nil
}

func (s *Service) newUnifiedLogicalModelOrder(userID string, task *model.Task, input map[string]any, config map[string]any, capability string, logicalModel *model.LogicalModel, channelModel *model.ChannelModel) (*model.BillingOrder, error) {
	// 统一价以积分配置，只叠加分组倍率（不叠加全局积分策略倍率，保持统一价语义）。
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	if err := access.requireChannel(channelModel.ChannelID); err != nil {
		return nil, err
	}
	pricing, err := access.pricing(model.PriceCurrencyCredits, logicalModel.Code)
	if err != nil {
		return nil, err
	}

	estimate := estimateTaskBillingTokens(input, capability)
	requested := requestedBillingQuantity(capability, config)
	amount, quantity, err := logicalModelBillingAmount(logicalModel, channelModel, capability, requested, estimate, pricing.MultiplierBPS)
	if err != nil {
		return nil, err
	}
	revision, err := s.repo.LogicalModelRevision(task.LogicalModelRevisionID)
	if err != nil {
		return nil, err
	}
	intent := ModelRequestIntentFromTaskInput(input, task.Type, task.Operation)
	priceTierID, _ := config["priceTierId"].(string)
	costTier, err := s.channelModelPriceTierForBilling(*channelModel, priceTierID, capability, intent)
	if err != nil {
		return nil, err
	}
	return billing.QuoteUnified(billing.UnifiedQuoteInput{
		ID: newID(), UserID: userID, TaskID: task.ID, IdempotencyKey: "task:" + task.ID + ":" + newID(),
		LogicalModel: logicalModel, ChannelModel: channelModel, Pricing: pricing,
		Capability: capability, Scene: kernel.FirstNonEmpty(strings.TrimSpace(task.Operation), task.Type),
		Estimate: tokenEstimateToBilling(estimate), AmountMicrocredits: amount, BilledQuantity: quantity,
		Quantity: requested, RevisionVersion: int64(revision.Version), CostTier: costTier,
	})
}
func (s *Service) newBillingOrder(userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate tokenBillingEstimate) (*model.BillingOrder, error) {
	return s.newBillingOrderWithPriceTier(userID, taskID, idempotencyKey, channelID, modelKey, capability, scene, requestedQuantity, tokenEstimate, "")
}

func (s *Service) newBillingOrderWithPriceTier(userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate tokenBillingEstimate, priceTierID string, intents ...ModelRequestIntent) (*model.BillingOrder, error) {
	return s.newBillingOrderWithPriceTierAt(time.Now(), userID, taskID, idempotencyKey, channelID, modelKey, capability, scene, requestedQuantity, tokenEstimate, priceTierID, intents...)
}

func (s *Service) newBillingOrderWithPriceTierAt(pricedAt time.Time, userID, taskID, idempotencyKey, channelID, modelKey, capability, scene string, quantity int64, estimate tokenBillingEstimate, tierID string, intents ...ModelRequestIntent) (*model.BillingOrder, error) {
	item, err := s.repo.ChannelModelByKey(channelID, modelKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadAuthRequest("当前模型暂时不可用，请重新选择")
	}
	if err != nil {
		return nil, err
	}
	tier, err := s.channelModelPriceTierForBilling(*item, tierID, capability, intents...)
	if err != nil {
		return nil, err
	}
	if tier == nil {
		return nil, BadAuthRequest("当前模型尚未配置所选规格的用户积分价格")
	}
	return billing.QuoteChannel(billing.ChannelQuoteInput{
		ID: newID(), UserID: userID, TaskID: taskID, IdempotencyKey: idempotencyKey,
		ChannelID: channelID, ModelKey: modelKey, Capability: capability, Scene: scene,
		PricedAt: pricedAt, Item: item, Tier: tier, RequestedQuantity: quantity, Estimate: tokenEstimateToBilling(estimate),
		Prices: func(pricedTier *model.ChannelModelPriceTier) (billing.Pricing, billing.TierCreditPrices, error) {
			access, err := s.userGroupAccess(userID)
			if err != nil {
				return billing.Pricing{}, billing.TierCreditPrices{}, err
			}
			if err := access.requireChannel(channelID); err != nil {
				return billing.Pricing{}, billing.TierCreditPrices{}, err
			}
			return s.groupTierPrices(access, item, pricedTier, modelKey)
		},
	})
}
func (s *Service) channelModelPriceTierForBilling(channelModel model.ChannelModel, priceTierID string, capability string, intents ...ModelRequestIntent) (*model.ChannelModelPriceTier, error) {
	intent := ModelRequestIntent{Capability: capability, Options: map[string]any{}}
	if len(intents) > 0 {
		intent = intents[0]
		if normalizeCapability(intent.Capability) == "" {
			intent.Capability = capability
		}
	}
	var specs []CapabilitySpec
	if normalizeCapability(capability) == "image" && strings.TrimSpace(channelModel.CapabilityConfigJSON) != "" {
		spec, err := channelModelCapabilitySpec(channelModel, s.protocolRegistry())
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
		intent = normalizeImageSizeIntent(spec, intent)
	}
	if priceTierID != "" {
		for index := range channelModel.PriceTiers {
			tier := &channelModel.PriceTiers[index]
			if tier.ID == priceTierID && tier.Enabled && tier.PriceConfigured {
				if len(specs) > 0 && specs[0].ImageParameters != nil {
					selector := model.DecodeSKUSelector(tier.SelectorJSON)
					if err := validateImageParameterPriceSelector(specs[0].ImageParameters, selector); err != nil {
						return nil, err
					}
					if matched, _ := matchSKUSelector(selector, imagePriceSelectorForParameters(specs[0].ImageParameters, intent)); !matched {
						return nil, BadAuthRequest("价格档与实际图片参数不一致")
					}
				}
				return tier, nil
			}
		}
		return nil, nil
	}
	return channelModelPriceTierForIntent(channelModel, intent, specs...), nil
}

func (s *Service) ReserveProxyBilling(userID string, channelID string, modelKey string, capability string, scene string, idempotencyKey string, quantity int64) (*model.BillingOrder, error) {
	return s.ReserveProxyBillingWithBody(userID, channelID, modelKey, capability, scene, idempotencyKey, quantity, nil)
}

func (s *Service) ReserveProxyBillingWithBody(userID string, channelID string, modelKey string, capability string, scene string, idempotencyKey string, quantity int64, requestBody []byte) (*model.BillingOrder, error) {
	enabled, err := s.Platform().FeatureEnabled(FeatureCredits)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		idempotencyKey = newID()
	}
	order, err := s.newBillingOrder(userID, "", "proxy:"+idempotencyKey, channelID, modelKey, capability, kernel.FirstNonEmpty(strings.TrimSpace(scene), "system_proxy"), quantity, estimateProxyTokens(requestBody))
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReserveBillingOrder(order); err != nil {
		if errors.Is(err, repository.ErrInsufficientCredits) {
			return nil, BadAuthRequest("积分不足，请先使用兑换码充值")
		}
		return nil, err
	}
	return order, nil
}

type tierCreditPrices = billing.TierCreditPrices

func groupTierPricesWithPolicy(policy CreditPolicy, access *userGroupAccess, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (groupPricing, tierCreditPrices, error) {
	pricing, err := access.pricing(item.PriceCurrency, modelKey)
	if err != nil {
		return groupPricing{}, tierCreditPrices{}, err
	}
	return billing.TierPricesWithPolicy(policy, pricing, tier, modelKey)
}
func (s *Service) groupTierPrices(access *userGroupAccess, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (groupPricing, tierCreditPrices, error) {
	policy, err := s.CreditPolicy()
	if err != nil {
		return groupPricing{}, tierCreditPrices{}, err
	}
	return groupTierPricesWithPolicy(policy, access, item, tier, modelKey)
}

// NewEcommerceBillingDraft assembles an order using the shared quote authority.
func (s *Service) NewEcommerceBillingDraft(userID, runID, key, channelID, modelKey string) (*model.BillingOrder, error) {
	intent := ModelRequestIntent{Capability: "image", Operation: "image_to_image", Inputs: map[string]int{"image": 1}, Options: map[string]any{}}
	return s.newBillingOrderWithPriceTier(userID, runID, key, channelID, modelKey, "image", "ecommerce_agent", 1, tokenBillingEstimate{}, "", intent)
}
