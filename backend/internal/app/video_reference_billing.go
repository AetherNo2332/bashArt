package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
)

// referenceVideoUsage 描述一次视频请求挂载的参考视频。RecordedMillis 来自任务输入中资源库
// 记录的 durationMs（客户端上传时提供），只用于报价预估和账单展示；按秒计费必须调用 Measure。
// 类型本体与规则在 internal/billing/video；这里保留本地定义只为 finance.go 的方法调用。
type referenceVideoUsage billing.ReferenceVideoUsage

// perSecondMillis 返回按秒计费计入的参考视频总毫秒数。
func (u referenceVideoUsage) perSecondMillis() (int64, bool, error) {
	return billing.ReferenceVideoUsage(u).PerSecondMillis()
}

func referenceVideoUsageFromInput(input map[string]any) referenceVideoUsage {
	return referenceVideoUsage(billing.ReferenceVideoUsageFromInput(input, videoProcessingMetadataKey))
}

// estimateTaskBilling 在任务计费路径上补充参考视频实测能力；报价路径直接使用 estimateTaskBillingTokens。
func (s *Service) estimateTaskBilling(userID string, input map[string]any, capability string) tokenBillingEstimate {
	estimate := estimateTaskBillingTokens(input, capability)
	if capability == "video" && estimate.ReferenceVideos.Count > 0 {
		references := input["referenceVideos"]
		estimate.ReferenceVideos.Measure = func() (int64, error) {
			return s.measureReferenceVideoMillis(userID, references)
		}
	}
	return estimate
}

// EstimateTaskBillingRaw retains integer precision and the host's media measurement callback.
func (s *Service) EstimateTaskBillingRaw(userID string, raw json.RawMessage, capability string) billing.TokenEstimate {
	var input map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&input); err != nil {
		return billing.TokenEstimate{Err: err}
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return billing.TokenEstimate{Err: err}
		}
		return billing.TokenEstimate{Err: errors.New("task billing input JSON has trailing data")}
	}
	return tokenEstimateToBilling(s.estimateTaskBilling(userID, input, capability))
}

// measureReferenceVideoMillis 用 ffprobe 测量参考视频总时长。任何一个参考视频测不出来都拒绝提交，
// 不按默认值或客户端声明的时长扣费。
func (s *Service) measureReferenceVideoMillis(userID string, raw any) (int64, error) {
	references, _ := raw.([]any)
	var total int64
	for index, rawReference := range references {
		media, _ := rawReference.(map[string]any)
		resourceID := referenceVideoResourceID(media)
		if resourceID == "" {
			return 0, BadAuthRequest(fmt.Sprintf("第 %d 个参考视频未保存到资源库，无法测量时长，暂不能按秒计费提交", index+1))
		}
		resource, err := s.repo.ResourceForUser(userID, resourceID)
		if err != nil || resource == nil || resource.Status != model.ResourceStatusReady {
			return 0, BadAuthRequest(fmt.Sprintf("第 %d 个参考视频不存在或尚未就绪，无法测量时长", index+1))
		}
		// probeStoredResourceMedia 自带 ffprobe 超时和远程读取看门狗。
		info, probeErr := s.ProbeStoredResourceMedia(context.Background(), resource)
		if probeErr != nil || info.DurationMs <= 0 {
			return 0, BadAuthRequest(fmt.Sprintf("第 %d 个参考视频时长无法测量，暂不能按秒计费提交，请重新上传后再试", index+1))
		}
		if info.DurationMs > math.MaxInt64-total {
			return 0, BadAuthRequest("参考视频总时长超出计费范围")
		}
		total += info.DurationMs
	}
	return total, nil
}

func referenceVideoResourceID(media map[string]any) string {
	return billing.ReferenceVideoResourceID(media)
}

// videoTokenEstimateWithoutReferences 按“只计生成时长”的口径重算视频 Token 公式，
// 用于关闭参考视频计费的模型。尺寸、帧率和余量与原估算一致。
func videoTokenEstimateWithoutReferences(estimate *VideoTokenEstimate) *VideoTokenEstimate {
	return billing.TokenEstimateWithoutReferences(estimate)
}

// referenceVideoBillingEstimate 把模型的参考视频计费开关应用到视频 Token 估算上，
// 账单和报价共用，保证两边口径一致。
func referenceVideoBillingEstimate(item *model.ChannelModel, capability string, estimate tokenBillingEstimate) tokenBillingEstimate {
	video, replaceOutput := billing.ReferenceVideoBillingEstimate(item, capability, estimate.Video)
	if !replaceOutput {
		return estimate
	}
	estimate.Video = video
	estimate.OutputTokens = video.ReservedTokens
	return estimate
}

// referenceVideoPricedTier 返回带参考视频请求实际使用的价格档副本。带参考视频价格为 0 而基础价格不为 0
// 时视为未配置，拒绝下单，避免开关开启后挂参考视频反而免费。
func referenceVideoPricedTier(tier *model.ChannelModelPriceTier) (*model.ChannelModelPriceTier, error) {
	return billing.ReferenceVideoPricedTier(tier)
}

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

func estimateTaskTokens(input map[string]any) tokenBillingEstimate {
	return tokenEstimateFromBilling(billing.EstimateTaskTokens(input))
}

func estimateTaskBillingTokens(input map[string]any, capability string) tokenBillingEstimate {
	return tokenEstimateFromBilling(billing.EstimateTaskBillingTokens(input, capability))
}

func estimateProxyTokens(body []byte) tokenBillingEstimate {
	return tokenEstimateFromBilling(billing.EstimateProxyTokens(body))
}

func estimatedTokens(value []byte) int64 {
	return billing.EstimatedTokens(value)
}

func maxOutputTokens(payload map[string]any) int64 {
	return billing.MaxOutputTokens(payload)
}

func tokenEstimateAmount(item *model.ChannelModel, estimate tokenBillingEstimate, multiplierBPS int64) (int64, error) {
	return billing.TokenEstimateAmount(item, tokenEstimateToBilling(estimate), multiplierBPS)
}

func billingQuantity(capability string, value any) int64 {
	return billing.BillingQuantity(capability, value)
}

func requestedBillingQuantity(capability string, config map[string]any) int64 {
	return billing.RequestedBillingQuantity(capability, config)
}

func tokenEstimateToBilling(estimate tokenBillingEstimate) billing.TokenEstimate {
	return billing.TokenEstimate{
		InputTokens:     estimate.InputTokens,
		OutputTokens:    estimate.OutputTokens,
		Video:           estimate.Video,
		ReferenceVideos: billing.ReferenceVideoUsage(estimate.ReferenceVideos),
		Err:             estimate.Err,
	}
}

func tokenEstimateFromBilling(estimate billing.TokenEstimate) tokenBillingEstimate {
	return tokenBillingEstimate{
		InputTokens:     estimate.InputTokens,
		OutputTokens:    estimate.OutputTokens,
		Video:           estimate.Video,
		ReferenceVideos: referenceVideoUsage(estimate.ReferenceVideos),
		Err:             estimate.Err,
	}
}
func creditAmount(unitPrice int64, quantity int64, multiplierBPS int64) (int64, error) {
	return billing.CreditAmount(unitPrice, quantity, multiplierBPS)
}

const maxChannelModelTokenPriceMicrocredits = int64(1_000_000) * CreditScale

var (
	validateTokenPrices        = billing.ValidateTokenPrices
	ValidateChannelModelPrice  = billing.ValidateChannelModelPrice
	ValidatePriceTierPrice     = billing.ValidatePriceTierPrice
	ComputePriceConfigured     = billing.ComputePriceConfigured
	ComputeTierPriceConfigured = billing.ComputeTierPriceConfigured
	HasValidPrice              = billing.HasValidPrice
	ValidateLogicalModelPrice  = billing.ValidateLogicalModelPrice
)

func validateCreditCostPricing(capability, billingMode string, cost model.CreditCostPricing) error {
	return billing.ValidateCreditCostPricing(capability, billingMode, cost)
}

func snapshotCreditCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, estimate tokenBillingEstimate) {
	videoFormulaTokens := int64(0)
	if estimate.Video != nil {
		videoFormulaTokens = estimate.Video.FormulaTokens
	}
	billing.SnapshotCreditCost(order, tier, quantity, videoFormulaTokens)
}

func billingCreditCost(order model.BillingOrder) (*int64, error) {
	return billing.BillingCreditCost(order)
}

type CreditPolicy = billing.CreditPolicy
type PublicCreditPolicy = billing.PublicCreditPolicy
type BillingAutoRefundSetting = billing.BillingAutoRefundSetting
type NotificationSettings = billing.NotificationSettings

func (s *Service) BillingFailureRequiresReview(orderID, taskID string, err error) bool {
	return s.taskBilling().BillingFailureRequiresReview(orderID, taskID, err)
}
