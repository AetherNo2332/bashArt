package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"math"
	"strings"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

const CreditScale int64 = billing.CreditScale

type WalletSummary = billing.WalletSummary
type RedeemBatchPage = billing.RedeemBatchPage
type AdminRedeemCodeDetail = billing.AdminRedeemCodeDetail
type AdminRedeemCodePage = billing.AdminRedeemCodePage
type BillingOrderPage = billing.BillingOrderPage
type CreateRedeemBatchRequest = billing.CreateRedeemBatchRequest
type CreateRedeemBatchResult = billing.CreateRedeemBatchResult
type AdminCreditAdjustmentRequest = billing.AdminCreditAdjustmentRequest
type ResolveBillingRequest = billing.ResolveBillingRequest
type ResolveBillingBatchRequest = billing.ResolveBillingBatchRequest
type ResolveBillingBatchFailure = billing.ResolveBillingBatchFailure
type ResolveBillingBatchResult = billing.ResolveBillingBatchResult

type tokenBillingEstimate struct {
	InputTokens  int64
	OutputTokens int64
	Video        *billing.VideoTokenEstimate
	// ReferenceVideos 与计费方式无关地描述参考视频，按秒和 Token 都据此决定是否计入参考视频。
	ReferenceVideos referenceVideoUsage
	Err             error
}

func (s *Service) Wallet(user *model.User, entryType string, page int, limit int) (*WalletSummary, error) {
	if user == nil {
		return nil, Unauthorized("请先登录")
	}
	if err := s.Platform().RequireFeature(FeatureCredits); err != nil {
		return nil, err
	}
	policy, err := s.publicCreditPolicy(user.ID)
	if err != nil {
		return nil, err
	}
	return billing.LoadWallet(s.repo, user.ID, entryType, page, limit, policy, taskmod.UserFacingError)
}

func (s *Service) RedeemCredits(user *model.User, code string, redeemedIP string) (*model.CreditAccount, error) {
	if user == nil {
		return nil, Unauthorized("请先登录")
	}
	if err := s.Platform().RequireFeature(FeatureCredits); err != nil {
		return nil, err
	}
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) != 32 {
		return nil, BadAuthRequest("兑换码无效或已使用")
	}
	account, err := s.repo.RedeemCode(user.ID, hashRedeemCode(code), truncateRunes(strings.TrimSpace(redeemedIP), 64))
	if errors.Is(err, repository.ErrRedeemCodeInvalid) {
		return nil, BadAuthRequest("兑换码无效或已使用")
	}
	return account, err
}

func (s *Service) AdminCreateRedeemBatch(actor *model.User, req CreateRedeemBatchRequest) (*CreateRedeemBatchResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	batch, items, codes, err := billing.BuildRedeemBatch(req, actor.ID, time.Now(), newID, s.encryptSettingSecret)
	if err != nil {
		return nil, err
	}
	// SQLite 只有一个写入器；批次生成串行进入短事务，避免并发生成占满连接池拖住全站读取。
	s.redeemBatchMu.Lock()
	defer s.redeemBatchMu.Unlock()
	if err := s.repo.CreateRedeemBatch(&batch, items); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "redeem_batch.create", "redeem_batch", batch.ID, "创建兑换码批次", map[string]any{"count": batch.Count, "amountMicrocredits": batch.AmountMicrocredits}); err != nil {
		return nil, err
	}
	return &CreateRedeemBatchResult{Batch: batch, Codes: codes}, nil
}

func (s *Service) AdminRedeemCodePage(actor *model.User, batchID string, status string, page int, limit int) (*AdminRedeemCodePage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	batch, err := s.repo.RedeemBatch(strings.TrimSpace(batchID))
	if err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	rows, total, err := s.repo.AdminRedeemCodes(batch.ID, strings.TrimSpace(status), limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	plainCodes, err := s.redeemBatchPlainCodes(batch.CodesCipher)
	if err != nil {
		return nil, err
	}
	creditRows := make([]billing.RedeemCodeRow, 0, len(rows))
	for _, row := range rows {
		creditRows = append(creditRows, billing.RedeemCodeRow{
			ID: row.ID, CodeHash: row.CodeHash, CodeSuffix: row.CodeSuffix, Status: row.Status,
			RedeemedBy: row.RedeemedBy, RedeemedUsername: row.RedeemedUsername, RedeemedDisplayName: row.RedeemedDisplayName,
			RedeemedAt: row.RedeemedAt, RedeemedIP: row.RedeemedIP, ExpiresAt: row.ExpiresAt, AmountMicrocredits: row.AmountMicrocredits,
		})
	}
	projected := billing.BuildAdminRedeemCodePage(*batch, creditRows, plainCodes, page, limit, total, time.Now())
	return &projected, nil
}

func (s *Service) redeemBatchPlainCodes(ciphertext string) ([]string, error) {
	if strings.TrimSpace(ciphertext) == "" {
		return nil, nil
	}
	encoded, err := s.decryptSettingSecret(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("兑换码批次密文无法解密：%w", err)
	}
	var codes []string
	if err := json.Unmarshal([]byte(encoded), &codes); err != nil {
		return nil, errors.New("兑换码批次密文内容无效")
	}
	return codes, nil
}

func (s *Service) AdminRedeemBatchPage(actor *model.User, query AdminListQuery) (*RedeemBatchPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit := normalizeAdminPage(query.Page, query.Limit)
	items, total, err := s.repo.AdminRedeemBatches(query.Keyword, query.Status, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	return &RedeemBatchPage{Batches: items, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) AdminAdjustCredits(actor *model.User, userID string, req AdminCreditAdjustmentRequest) (*model.CreditAccount, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if req.AmountMicrocredits == 0 {
		return nil, BadAuthRequest("调账积分不能为 0")
	}
	note := strings.TrimSpace(req.Note)
	if note == "" {
		return nil, BadAuthRequest("请填写调账原因")
	}
	if _, err := s.repo.User(userID); err != nil {
		return nil, err
	}
	account, err := s.repo.AdjustCredits(userID, actor.ID, req.AmountMicrocredits, truncateRunes(note, 500))
	if errors.Is(err, repository.ErrInsufficientCredits) {
		return nil, BadAuthRequest("用户可用积分不足，不能执行本次扣减")
	}
	if err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "credits.adjust", "user", userID, "管理员调整用户积分", map[string]any{"amountMicrocredits": req.AmountMicrocredits, "note": truncateRunes(note, 500)}); err != nil {
		return nil, err
	}
	return account, nil
}

func (s *Service) AdminBillingOrderPage(actor *model.User, query AdminListQuery) (*BillingOrderPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	page, limit := normalizeAdminPage(query.Page, query.Limit)
	items, total, err := s.repo.AdminBillingOrders(query.Status, query.Keyword, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	// 用户名随当前页按 ID 批量读取；不能依赖只含最近注册用户的 /admin/references。
	userIDs := make([]string, 0, len(items))
	for _, item := range items {
		userIDs = append(userIDs, item.UserID)
	}
	users, err := s.repo.UsersByIDs(uniqueNonEmpty(userIDs))
	if err != nil {
		return nil, err
	}
	for index := range items {
		if user, exists := users[items[index].UserID]; exists {
			items[index].UserDisplayName = user.DisplayName
			items[index].UserAccount = user.Username
		}
	}
	return &BillingOrderPage{Orders: items, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) ResolveBillingOrder(actor *model.User, id string, req ResolveBillingRequest) (*model.BillingOrder, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	action, note, err := billing.NormalizeResolveRequest(req)
	if err != nil {
		return nil, err
	}
	return s.resolveBillingOrder(actor, strings.TrimSpace(id), action, note)
}

func (s *Service) ResolveBillingOrders(actor *model.User, req ResolveBillingBatchRequest) (*ResolveBillingBatchResult, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	ids, action, note, err := billing.NormalizeResolveBatchRequest(req)
	if err != nil {
		return nil, err
	}
	// 批量资金操作逐单提交并明确返回失败项，避免部分成功时给出整体成功的错误反馈。
	result := &ResolveBillingBatchResult{Failed: make([]ResolveBillingBatchFailure, 0)}
	for _, id := range ids {
		if _, err := s.resolveBillingOrder(actor, id, action, note); err != nil {
			result.Failed = append(result.Failed, ResolveBillingBatchFailure{ID: id, Message: err.Error()})
			continue
		}
		result.ResolvedCount++
	}
	return result, nil
}

func (s *Service) resolveBillingOrder(actor *model.User, id string, action string, note string) (*model.BillingOrder, error) {
	order, err := s.repo.BillingOrder(id)
	if err != nil {
		return nil, err
	}
	resolved, err := billing.NewLifecycle(s.repo).Resolve(s.repo, id, actor.ID, action, note)
	if err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "billing.resolve", "user", order.UserID, "人工核对用户计费订单", map[string]any{"billingOrderId": id, "action": action, "note": truncateRunes(note, 500)}); err != nil {
		return nil, err
	}
	return resolved, nil
}

func (s *Service) AdminDisableRedeemBatch(actor *model.User, batchID string) (int64, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return 0, err
	}
	if _, err := s.repo.RedeemBatch(strings.TrimSpace(batchID)); err != nil {
		return 0, err
	}
	count, err := s.repo.DisableRedeemBatch(batchID, time.Now())
	if err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, BadAuthRequest("该批次没有可禁用的兑换码")
	}
	if err := s.appendAdminAudit(actor, "redeem_batch.disable", "redeem_batch", batchID, "禁用批次内全部未使用兑换码", map[string]any{"disabledCount": count}); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Service) AdminDisableRedeemCode(actor *model.User, batchID string, codeID string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	disabled, err := s.repo.DisableRedeemCode(batchID, codeID, time.Now())
	if err != nil {
		return err
	}
	if !disabled {
		return BadAuthRequest("兑换码不存在、已使用、已禁用或已过期")
	}
	return s.appendAdminAudit(actor, "redeem_code.disable", "redeem_code", codeID, "禁用单个兑换码", map[string]any{"batchId": batchID})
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
	scene := firstNonEmpty(strings.TrimSpace(task.Operation), task.Type)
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
	order, err := s.newBillingOrderWithPriceTier(userID, task.ID, "task:"+task.ID+":"+newID(), channelModel.ChannelID, channelModel.ModelKey, capability, firstNonEmpty(strings.TrimSpace(task.Operation), task.Type), requestedBillingQuantity(capability, config), s.estimateTaskBilling(userID, input, capability), strings.TrimSpace(priceTierID), intent)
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
	groupBPS := pricing.MultiplierBPS
	tokenEstimate := estimateTaskBillingTokens(input, capability)
	amount, quantity, err := logicalModelBillingAmount(logicalModel, channelModel, capability, requestedBillingQuantity(capability, config), tokenEstimate, groupBPS)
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
	var videoFormulaTokens int64
	if tokenEstimate.Video != nil {
		videoFormulaTokens = tokenEstimate.Video.FormulaTokens
	}
	order, err := billing.NewBillingOrderDraft(billing.BillingOrderDraftInput{
		ID: newID(), UserID: userID, IdempotencyKey: "task:" + task.ID + ":" + newID(),
		ChannelID: channelModel.ChannelID, ChannelModelID: channelModel.ID,
		Model: logicalModel.Code, Capability: capability, Scene: firstNonEmpty(strings.TrimSpace(task.Operation), task.Type),
		Quote: billing.OrderQuote{
			BillingMode:                      logicalModel.BillingMode,
			PriceVersion:                     int64(revision.Version),
			UnitPriceMicrocredits:            logicalModel.UnitPriceMicrocredits,
			MultiplierBasisPoints:            groupBPS,
			Quantity:                         quantity,
			AmountMicrocredits:               amount,
			InputTokenPriceMicrocredits:      logicalModel.InputPriceMicrocredits,
			OutputTokenPriceMicrocredits:     logicalModel.OutputPriceMicrocredits,
			CachedTokenPriceMicrocredits:     logicalModel.CachedPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: logicalModel.CacheWritePriceMicrocredits,
			UserGroup:                        pricing.GroupCode,
			PriceCurrency:                    pricing.Currency,
			CurrencyRateMicrocredits:         pricing.RateMicrocredits,
			VideoFormulaTokens:               videoFormulaTokens,
		},
		TokenEstimate: tokenEstimateToBilling(tokenEstimate),
		CostTier:      costTier,
		CostQuantity:  requestedBillingQuantity(capability, config),
	})
	if err != nil {
		return nil, err
	}
	order.TaskID = task.ID
	return order, nil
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
	order, err := s.newBillingOrder(userID, "", "proxy:"+idempotencyKey, channelID, modelKey, capability, firstNonEmpty(strings.TrimSpace(scene), "system_proxy"), quantity, estimateProxyTokens(requestBody))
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

func (s *Service) newBillingOrder(userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate tokenBillingEstimate) (*model.BillingOrder, error) {
	return s.newBillingOrderWithPriceTier(userID, taskID, idempotencyKey, channelID, modelKey, capability, scene, requestedQuantity, tokenEstimate, "")
}

func (s *Service) newBillingOrderWithPriceTier(userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate tokenBillingEstimate, priceTierID string, intents ...ModelRequestIntent) (*model.BillingOrder, error) {
	return s.newBillingOrderWithPriceTierAt(time.Now(), userID, taskID, idempotencyKey, channelID, modelKey, capability, scene, requestedQuantity, tokenEstimate, priceTierID, intents...)
}

// newBillingOrderWithPriceTierAt 用 pricedAt 判定分时 Token 规则的时段；新订单传当前时间，
// 同一任务换供应线路时传原订单的创建时间，保证时段在任务创建时锁定。
func (s *Service) newBillingOrderWithPriceTierAt(pricedAt time.Time, userID string, taskID string, idempotencyKey string, channelID string, modelKey string, capability string, scene string, requestedQuantity int64, tokenEstimate tokenBillingEstimate, priceTierID string, intents ...ModelRequestIntent) (*model.BillingOrder, error) {
	item, err := s.repo.ChannelModelByKey(channelID, modelKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadAuthRequest("当前模型暂时不可用，请重新选择")
	}
	if err != nil {
		return nil, err
	}
	tier, err := s.channelModelPriceTierForBilling(*item, priceTierID, capability, intents...)
	if err != nil {
		return nil, err
	}
	if tier == nil {
		return nil, BadAuthRequest("当前模型尚未配置所选规格的用户积分价格")
	}
	// 视频 Token 的成本用量按上游公式（含参考视频）计算，不受用户侧参考视频计费开关影响；
	// 按秒成本数量与售价数量一致（见 snapshotCreditCost）。
	costEstimate := tokenEstimate
	references := referenceVideoUsage{}
	if capability == "video" && item.Capability == "video" {
		references = tokenEstimate.ReferenceVideos
		tokenEstimate = referenceVideoBillingEstimate(item, capability, tokenEstimate)
	}
	referenceBilled := billsReferenceVideo(item, tier, references)
	quantity, referenceMillis, err := billingOrderQuantity(item, tier, capability, requestedQuantity, tokenEstimate, referenceBilled, references)
	if err != nil {
		return nil, err
	}
	// 分组是账单的强校验边界：目录隐藏的渠道即使被客户端直接提交，也不能预留积分。
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	if err := access.requireChannel(channelID); err != nil {
		return nil, err
	}
	pricedTier := tier
	if referenceBilled {
		if pricedTier, err = referenceVideoPricedTier(tier); err != nil {
			return nil, err
		}
		// 时长未知时公式按 15 秒上限预估；预估值不写进账单快照，流水只记参考视频个数。
		if tier.BillingMode == "token" && tokenEstimate.Video != nil && !tokenEstimate.Video.ReferenceDurationEstimated {
			referenceMillis = int64(math.Round(tokenEstimate.Video.ReferenceSeconds * 1000))
		}
	}
	pricing, prices, err := s.groupTierPrices(access, item, pricedTier, modelKey)
	if err != nil {
		return nil, err
	}
	multiplierBPS := pricing.MultiplierBPS
	amount, tokenRules, err := quoteBillingUsage(pricedAt, pricing, prices, item, tier, tokenEstimate, quantity)
	if err != nil {
		return nil, err
	}
	var videoFormulaTokens int64
	if tier.BillingMode == "token" && tokenEstimate.Video != nil {
		videoFormulaTokens = tokenEstimate.Video.FormulaTokens
	}
	order, err := billing.NewBillingOrderDraft(billing.BillingOrderDraftInput{
		ID: newID(), UserID: userID, IdempotencyKey: idempotencyKey,
		ChannelID: channelID, ChannelModelID: item.ID, Model: modelKey, Capability: capability, Scene: scene,
		Quote: billing.OrderQuote{
			BillingMode:                      tier.BillingMode,
			PriceVersion:                     item.PriceVersion,
			UnitPriceMicrocredits:            prices.Unit,
			MultiplierBasisPoints:            multiplierBPS,
			Quantity:                         quantity,
			AmountMicrocredits:               amount,
			InputTokenPriceMicrocredits:      prices.Input,
			OutputTokenPriceMicrocredits:     prices.Output,
			CachedTokenPriceMicrocredits:     prices.Cached,
			CacheWriteTokenPriceMicrocredits: prices.CacheWrite,
			PriceTierID:                      tier.ID,
			PriceTierVersion:                 tier.PriceVersion,
			PriceSelectorJSON:                tier.SelectorJSON,
			UserGroup:                        pricing.GroupCode,
			PriceCurrency:                    pricing.Currency,
			CurrencyRateMicrocredits:         pricing.RateMicrocredits,
			VideoFormulaTokens:               videoFormulaTokens,
			ReferenceVideoCount:              references.Count,
			ReferenceVideoMillis:             referenceMillis,
			ReferenceVideoBilled:             referenceBilled,
			TokenPriceRules:                  tokenRules,
		},
		CostTier:      tier,
		CostQuantity:  requestedQuantity,
		TokenEstimate: tokenEstimateToBilling(costEstimate),
	})
	if err != nil {
		return nil, err
	}
	order.TaskID = taskID
	return order, nil
}

func billsReferenceVideo(item *model.ChannelModel, tier *model.ChannelModelPriceTier, references referenceVideoUsage) bool {
	return billing.BillsReferenceVideo(item, tier, billing.ReferenceVideoUsage(references))
}

// tokenPriceRuleSnapshot 选出 at 所在东八区时段内启用的分时与上下文规则，并按与基础价相同的
// 分组货币换算转成微积分，作为订单结算候选。只有文本 Token 档会产生候选。
func tokenPriceRuleSnapshot(pricing groupPricing, capability string, tier *model.ChannelModelPriceTier, at time.Time) ([]model.BillingTokenPriceRule, error) {
	if tier == nil || capability != "text" || tier.BillingMode != "token" || !tier.TokenPriceRulesEnabled {
		return nil, nil
	}
	var result []model.BillingTokenPriceRule
	for index, rule := range tier.TokenPriceRules {
		if !rule.Enabled || !rule.MatchesTime(at) {
			continue
		}
		candidate := model.BillingTokenPriceRule{Rule: index + 1, MinInputTokens: rule.MinInputTokens, MaxInputTokens: rule.MaxInputTokens}
		for _, pair := range []struct {
			source int64
			target *int64
		}{
			{rule.InputTokenPriceMicrocredits, &candidate.Input},
			{rule.OutputTokenPriceMicrocredits, &candidate.Output},
			{rule.CachedTokenPriceMicrocredits, &candidate.Cached},
			{rule.CacheWriteTokenPriceMicrocredits, &candidate.CacheWrite},
		} {
			converted, err := pricing.convertPrice(pair.source)
			if err != nil {
				return nil, err
			}
			*pair.target = converted
		}
		result = append(result, candidate)
	}
	return result, nil
}

// tierCreditPrices 是换算为微积分后的价格档单价。
type tierCreditPrices struct {
	Unit, Input, Output, Cached, CacheWrite int64
}

// groupTierPrices 把价格档按模型计价货币和用户分组换算成微积分，并合成全局积分策略倍率与分组倍率。
// 目录展示和账单共用这一函数，保证用户看到的单价与实际预留一致。
func (s *Service) groupTierPrices(access *userGroupAccess, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (groupPricing, tierCreditPrices, error) {
	policy, err := s.creditPolicy()
	if err != nil {
		return groupPricing{}, tierCreditPrices{}, err
	}
	return groupTierPricesWithPolicy(policy, access, item, tier, modelKey)
}

func groupTierPricesWithPolicy(policy CreditPolicy, access *userGroupAccess, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (groupPricing, tierCreditPrices, error) {
	pricing, err := access.pricing(item.PriceCurrency, modelKey)
	if err != nil {
		return groupPricing{}, tierCreditPrices{}, err
	}
	policyBPS := policy.DefaultMultiplierBPS
	if configured := policy.ModelMultiplierBPS[modelKey]; configured > 0 {
		policyBPS = configured
	}
	pricing.MultiplierBPS = combineMultiplierBPS(policyBPS, pricing.MultiplierBPS)
	var prices tierCreditPrices
	for _, pair := range []struct {
		source int64
		target *int64
	}{
		{tier.UnitPriceMicrocredits, &prices.Unit},
		{tier.InputTokenPriceMicrocredits, &prices.Input},
		{tier.OutputTokenPriceMicrocredits, &prices.Output},
		{tier.CachedTokenPriceMicrocredits, &prices.Cached},
		{tier.CacheWriteTokenPriceMicrocredits, &prices.CacheWrite},
	} {
		converted, convertErr := pricing.convertPrice(pair.source)
		if convertErr != nil {
			return groupPricing{}, tierCreditPrices{}, convertErr
		}
		*pair.target = converted
	}
	return pricing, prices, nil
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

func validateTokenBillingUsage(item *model.ChannelModel, tier *model.ChannelModelPriceTier, capability string, tokenEstimate tokenBillingEstimate) error {
	return billing.ValidateTokenBillingUsage(item, tier, capability, tokenEstimateToBilling(tokenEstimate))
}

func billingOrderQuantity(item *model.ChannelModel, tier *model.ChannelModelPriceTier, capability string, requestedQuantity int64, tokenEstimate tokenBillingEstimate, referenceBilled bool, references referenceVideoUsage) (int64, int64, error) {
	return billing.BillingOrderQuantity(item, tier, capability, requestedQuantity, tokenEstimateToBilling(tokenEstimate), referenceBilled, billing.ReferenceVideoUsage(references))
}

func quoteBillingUsage(pricedAt time.Time, pricing groupPricing, prices tierCreditPrices, item *model.ChannelModel, tier *model.ChannelModelPriceTier, tokenEstimate tokenBillingEstimate, quantity int64) (int64, []model.BillingTokenPriceRule, error) {
	var amount int64
	var err error
	multiplierBPS := pricing.MultiplierBPS
	var tokenRules []model.BillingTokenPriceRule
	if tier.BillingMode == "token" {
		// 时段在此锁定：pricedAt 的东八区时间决定哪些规则可用，结算只再按真实输入 Token 选档。
		tokenRules, err = tokenPriceRuleSnapshot(pricing, item.Capability, tier, pricedAt)
		if err != nil {
			return 0, nil, err
		}
		holdPrices := prices
		if rule, ok := model.MatchBillingTokenPriceRule(tokenRules, tokenEstimate.InputTokens); ok {
			holdPrices = tierCreditPrices{Input: rule.Input, Output: rule.Output, Cached: rule.Cached, CacheWrite: rule.CacheWrite}
		}
		amount, err = tokenEstimateAmount(&model.ChannelModel{InputTokenPriceMicrocredits: holdPrices.Input, OutputTokenPriceMicrocredits: holdPrices.Output, CachedTokenPriceMicrocredits: holdPrices.Cached, CacheWriteTokenPriceMicrocredits: holdPrices.CacheWrite}, tokenEstimate, multiplierBPS)
	} else {
		amount, err = creditAmount(prices.Unit, quantity, multiplierBPS)
	}
	if err != nil {
		return 0, nil, err
	}
	return amount, tokenRules, nil
}
