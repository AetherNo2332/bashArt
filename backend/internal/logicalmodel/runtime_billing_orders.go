package logicalmodel

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (s *Runtime) taskBillingOrder(userID string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
	enabled, err := s.deps.FeatureEnabled("credits")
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
		channelID = generation.SystemChannelIDFromBaseURL(fmt.Sprint(config["baseUrl"]))
	}
	if channelID == "" {
		return nil, nil
	}
	modelKey := strings.TrimPrefix(strings.TrimSpace(fmt.Sprint(config["model"])), "models/")
	capability := generation.NormalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = taskmod.CapabilityFromTaskType(task.Type)
	}
	scene := kernel.FirstNonEmpty(strings.TrimSpace(task.Operation), task.Type)
	intent := IntentFromTaskInput(input, task.Type, task.Operation)
	priceTierID, _ := config["priceTierId"].(string)
	return s.newBillingOrderWithPriceTier(userID, task.ID, "task:"+task.ID+":"+kernel.NewID(), channelID, modelKey, capability, scene, billing.RequestedBillingQuantity(capability, config), s.estimateTaskBilling(userID, input, capability), strings.TrimSpace(priceTierID), intent)
}

func (s *Runtime) newLogicalModelBillingOrder(userID string, task *model.Task, input map[string]any) (*model.BillingOrder, error) {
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
		return nil, kernel.BadAuthRequest("当前模型价格策略无效")
	}
}

func (s *Runtime) logicalModelBillingSelection(task *model.Task) (*model.LogicalModel, *model.ChannelModel, error) {
	logicalModel, err := s.repo.LogicalModel(task.LogicalModelID)
	if err != nil || (!logicalModel.Enabled && logicalModel.ArchivedAt == nil) || logicalModel.ActiveRevisionID != task.LogicalModelRevisionID {
		return nil, nil, kernel.BadAuthRequest("所选模型计费配置已失效，请重新选择")
	}
	route, err := s.repo.LogicalModelRoute(task.RouteID)
	if err != nil || route.LogicalModelRevisionID != task.LogicalModelRevisionID || route.ChannelModelID != task.ChannelModelID {
		return nil, nil, kernel.BadAuthRequest("所选模型供应线路已更新，请重新选择")
	}
	channelModel, err := s.repo.ChannelModel(task.ChannelModelID)
	if err != nil {
		return nil, nil, kernel.BadAuthRequest("所选模型供应线路已更新，请重新选择")
	}
	return logicalModel, channelModel, nil
}

func billingCapability(input map[string]any, taskType string) string {
	capability := generation.NormalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = taskmod.CapabilityFromTaskType(taskType)
	}
	return capability
}

func (s *Runtime) newChannelPricedLogicalModelOrder(userID string, task *model.Task, input map[string]any, config map[string]any, capability string, logicalModel *model.LogicalModel, channelModel *model.ChannelModel) (*model.BillingOrder, error) {
	intent := IntentFromTaskInput(input, task.Type, task.Operation)
	priceTierID, _ := config["priceTierId"].(string)
	order, err := s.newBillingOrderWithPriceTier(userID, task.ID, "task:"+task.ID+":"+kernel.NewID(), channelModel.ChannelID, channelModel.ModelKey, capability, kernel.FirstNonEmpty(strings.TrimSpace(task.Operation), task.Type), billing.RequestedBillingQuantity(capability, config), s.estimateTaskBilling(userID, input, capability), strings.TrimSpace(priceTierID), intent)
	if err != nil {
		return nil, err
	}
	// 用户账单只显示前台模型，供应线路仍保留在内部归属字段中。
	order.Model = logicalModel.Code
	return order, nil
}

func (s *Runtime) newUnifiedLogicalModelOrder(userID string, task *model.Task, input map[string]any, config map[string]any, capability string, logicalModel *model.LogicalModel, channelModel *model.ChannelModel) (*model.BillingOrder, error) {
	// 统一价以积分配置，只叠加分组倍率（不叠加全局积分策略倍率，保持统一价语义）。
	access, err := s.deps.UserAccess(userID)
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
	estimate := billing.EstimateTaskBillingTokens(input, capability)
	requested := billing.RequestedBillingQuantity(capability, config)
	amount, quantity, err := runtimeBillingAmount(logicalModel, channelModel, capability, requested, estimate, pricing.MultiplierBPS)
	if err != nil {
		return nil, err
	}
	revision, err := s.repo.LogicalModelRevision(task.LogicalModelRevisionID)
	if err != nil {
		return nil, err
	}
	intent := IntentFromTaskInput(input, task.Type, task.Operation)
	priceTierID, _ := config["priceTierId"].(string)
	costTier, err := s.channelModelPriceTierForBilling(*channelModel, priceTierID, capability, intent)
	if err != nil {
		return nil, err
	}
	return billing.QuoteUnified(billing.UnifiedQuoteInput{
		ID: kernel.NewID(), UserID: userID, TaskID: task.ID, IdempotencyKey: "task:" + task.ID + ":" + kernel.NewID(),
		LogicalModel: logicalModel, ChannelModel: channelModel, Pricing: pricing,
		Capability: capability, Scene: kernel.FirstNonEmpty(strings.TrimSpace(task.Operation), task.Type),
		Estimate: tokenEstimateIdentity(estimate), AmountMicrocredits: amount, BilledQuantity: quantity,
		Quantity: requested, RevisionVersion: int64(revision.Version), CostTier: costTier,
	})
}

func (s *Runtime) newBillingOrder(userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate billing.TokenEstimate) (*model.BillingOrder, error) {
	return s.newBillingOrderWithPriceTier(userID, taskID, idempotencyKey, channelID, modelKey, capability, scene, requestedQuantity, tokenEstimate, "")
}

func (s *Runtime) newBillingOrderWithPriceTier(userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate billing.TokenEstimate, priceTierID string, intents ...Intent) (*model.BillingOrder, error) {
	return s.newBillingOrderWithPriceTierAt(time.Now(), userID, taskID, idempotencyKey, channelID, modelKey, capability, scene, requestedQuantity, tokenEstimate, priceTierID, intents...)
}

func (s *Runtime) newBillingOrderWithPriceTierAt(pricedAt time.Time, userID, taskID, idempotencyKey, channelID, modelKey, capability, scene string, quantity int64, estimate billing.TokenEstimate, tierID string, intents ...Intent) (*model.BillingOrder, error) {
	item, err := s.repo.ChannelModelByKey(channelID, modelKey)
	if errors.Is(err, ErrNotFound) {
		return nil, kernel.BadAuthRequest("当前模型暂时不可用，请重新选择")
	}
	if err != nil {
		return nil, err
	}
	tier, err := s.channelModelPriceTierForBilling(*item, tierID, capability, intents...)
	if err != nil {
		return nil, err
	}
	if tier == nil {
		return nil, kernel.BadAuthRequest("当前模型尚未配置所选规格的用户积分价格")
	}
	return billing.QuoteChannel(billing.ChannelQuoteInput{
		ID: kernel.NewID(), UserID: userID, TaskID: taskID, IdempotencyKey: idempotencyKey,
		ChannelID: channelID, ModelKey: modelKey, Capability: capability, Scene: scene,
		PricedAt: pricedAt, Item: item, Tier: tier, RequestedQuantity: quantity, Estimate: tokenEstimateIdentity(estimate),
		Prices: func(pricedTier *model.ChannelModelPriceTier) (billing.Pricing, billing.TierCreditPrices, error) {
			access, err := s.deps.UserAccess(userID)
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

func (s *Runtime) channelModelPriceTierForBilling(channelModel model.ChannelModel, priceTierID string, capability string, intents ...Intent) (*model.ChannelModelPriceTier, error) {
	intent := Intent{Capability: capability, Options: map[string]any{}}
	if len(intents) > 0 {
		intent = intents[0]
		if generation.NormalizeCapability(intent.Capability) == "" {
			intent.Capability = capability
		}
	}
	var specs []generation.CapabilitySpec
	if generation.NormalizeCapability(capability) == "image" && strings.TrimSpace(channelModel.CapabilityConfigJSON) != "" {
		spec, err := channelModelCapabilitySpec(channelModel, s)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
		intent = NormalizeImageSizeIntent(spec, intent)
	}
	if priceTierID != "" {
		for index := range channelModel.PriceTiers {
			tier := &channelModel.PriceTiers[index]
			if tier.ID == priceTierID && tier.Enabled && tier.PriceConfigured {
				if len(specs) > 0 && specs[0].ImageParameters != nil {
					selector := model.DecodeSKUSelector(tier.SelectorJSON)
					if err := ValidateImageParameterPriceSelector(specs[0].ImageParameters, selector); err != nil {
						return nil, err
					}
					if matched, _ := MatchSKUSelector(selector, ImagePriceSelectorForParameters(specs[0].ImageParameters, intent)); !matched {
						return nil, kernel.BadAuthRequest("价格档与实际图片参数不一致")
					}
				}
				return tier, nil
			}
		}
		return nil, nil
	}
	return PriceTierForIntent(channelModel, intent, specs...), nil
}

func (s *Runtime) reserveProxyBilling(userID string, channelID string, modelKey string, capability string, scene string, idempotencyKey string, quantity int64) (*model.BillingOrder, error) {
	return s.reserveProxyBillingWithBody(userID, channelID, modelKey, capability, scene, idempotencyKey, quantity, nil)
}

func (s *Runtime) reserveProxyBillingWithBody(userID string, channelID string, modelKey string, capability string, scene string, idempotencyKey string, quantity int64, requestBody []byte) (*model.BillingOrder, error) {
	enabled, err := s.deps.FeatureEnabled("credits")
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		idempotencyKey = kernel.NewID()
	}
	order, err := s.newBillingOrder(userID, "", "proxy:"+idempotencyKey, channelID, modelKey, capability, kernel.FirstNonEmpty(strings.TrimSpace(scene), "system_proxy"), quantity, billing.EstimateProxyTokens(requestBody))
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReserveBillingOrder(order); err != nil {
		if errors.Is(err, ErrInsufficientCredits) {
			return nil, kernel.BadAuthRequest("积分不足，请先使用兑换码充值")
		}
		return nil, err
	}
	return order, nil
}

func groupTierPricesWithPolicy(policy billing.CreditPolicy, access *Access, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (billing.Pricing, billing.TierCreditPrices, error) {
	pricing, err := access.pricing(item.PriceCurrency, modelKey)
	if err != nil {
		return billing.Pricing{}, billing.TierCreditPrices{}, err
	}
	return billing.TierPricesWithPolicy(policy, pricing, tier, modelKey)
}

func (s *Runtime) groupTierPrices(access *Access, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (billing.Pricing, billing.TierCreditPrices, error) {
	policy, err := s.deps.CreditPolicy()
	if err != nil {
		return billing.Pricing{}, billing.TierCreditPrices{}, err
	}
	return groupTierPricesWithPolicy(policy, access, item, tier, modelKey)
}

func (s *Runtime) newEcommerceBillingDraft(userID, runID, key, channelID, modelKey string) (*model.BillingOrder, error) {
	intent := Intent{Capability: "image", Operation: "image_to_image", Inputs: map[string]int{"image": 1}, Options: map[string]any{}}
	return s.newBillingOrderWithPriceTier(userID, runID, key, channelID, modelKey, "image", "ecommerce_agent", 1, billing.TokenEstimate{}, "", intent)
}
