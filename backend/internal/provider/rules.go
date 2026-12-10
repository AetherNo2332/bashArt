package provider

import (
	"errors"
	"strings"

	"github.com/google/uuid"
	"yingce/backend/internal/model"
)

// SubmissionKey 生成一次持久化 attempt 的稳定提交键；同一 attempt 在 worker
// 或进程恢复后保持相同键，用户重试或重新路由会得到新的 attempt ID。
func SubmissionKey(taskID string, attemptID string) string {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(attemptID) == "" {
		return ""
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(taskID+":"+attemptID)).String()
}

// ResolvePriceTierProviderModel 解析价格档对应的上游模型键，并拒绝已失效的规格档。
func ResolvePriceTierProviderModel(providerModelKey string, priceTierID string, modelKey string, requestedModel string, tiers []model.ChannelModelPriceTier) (string, error) {
	providerModelKey = strings.TrimPrefix(strings.TrimSpace(providerModelKey), "models/")
	if priceTierID != "" {
		for _, tier := range tiers {
			if tier.ID == priceTierID && tier.Enabled && tier.PriceConfigured {
				return firstNonEmpty(providerModelKey, tier.ProviderModelKey), nil
			}
		}
		return "", errors.New("当前模型规格价格档已更新，请重新创建任务")
	}
	if modelKey != "" && requestedModel != "" && modelKey != requestedModel {
		return "", errors.New("系统渠道模型标识不一致")
	}
	return providerModelKey, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
