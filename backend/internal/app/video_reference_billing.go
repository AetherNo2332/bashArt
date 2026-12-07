package app

import (
	"context"
	"fmt"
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
		info, probeErr := s.probeStoredResourceMedia(context.Background(), resource)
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
