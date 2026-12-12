package runops

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

type GeneratePreviewFacts struct {
	Count, Duration, Concurrency, MaxRetries  int
	ModelName, Size, Quality, ImageResolution string
	Amount                                    int64
	Canary                                    bool
}

func GeneratePreviewDetails(value GeneratePreviewFacts) []string {
	details := []string{fmt.Sprintf("条目：%d", value.Count)}
	if value.ModelName != "" {
		details = append(details, "模型："+kernel.TruncateRunes(value.ModelName, 80))
	}
	spec := []string{}
	for _, item := range []string{value.Size, value.Quality, value.ImageResolution} {
		if strings.TrimSpace(item) != "" {
			spec = append(spec, strings.TrimSpace(item))
		}
	}
	if value.Duration > 0 {
		spec = append(spec, fmt.Sprintf("%d 秒", value.Duration))
	}
	if len(spec) > 0 {
		details = append(details, "规格："+strings.Join(spec, " · "))
	}
	if value.Amount > 0 {
		details = append(details, "预估："+generateCredits(value.Amount))
	}
	if value.Concurrency > 0 {
		details = append(details, fmt.Sprintf("并发：%d", value.Concurrency))
	}
	if value.MaxRetries > 0 {
		details = append(details, fmt.Sprintf("每条最多重试 %d 次", value.MaxRetries))
	}
	if value.Canary {
		details = append(details, "先试跑第 1 条，其余等待放行")
	}
	return details
}
func GenerateReceipt(mode, id string, count int, canary bool) string {
	label := map[string]string{"image": "图片", "video": "视频", "audio": "音频"}[mode]
	summary := fmt.Sprintf("已提交 %d 个%s生成任务（批次 %s）", count, label, id)
	if canary {
		summary += fmt.Sprintf("；先试跑第 1 条，其余 %d 条等待 media_batch_control(action=continue) 放行", count-1)
	}
	return summary
}
func generateCredits(amount int64) string {
	value := float64(amount) / float64(billing.CreditScale)
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64) + " 积分"
}

type GenerateBudget struct {
	Mode                                                                      string
	Generations, MaxTasks, Items, VideoSeconds, MaxVideoSeconds, AddedSeconds int
	Remaining, Amount                                                         int64
}

func ValidateGenerateBudget(value GenerateBudget) error {
	if value.MaxTasks > 0 && value.Generations+value.Items > value.MaxTasks {
		return canvasruntime.CloudAgentFieldError("items", "item_count", fmt.Sprintf("本轮最多还能生成 %d 条，本批有 %d 条；请拆批，或请用户调高本轮生成次数预算", value.MaxTasks-value.Generations, value.Items))
	}
	if value.Mode == "video" && value.MaxVideoSeconds > 0 && value.VideoSeconds+value.AddedSeconds > value.MaxVideoSeconds {
		return canvasruntime.CloudAgentFieldError("items", "item_count", fmt.Sprintf("本批视频共 %d 秒，超过本轮剩余视频时长预算 %d 秒；请拆批，或请用户调高预算", value.AddedSeconds, value.MaxVideoSeconds-value.VideoSeconds))
	}
	if value.Amount > value.Remaining {
		return canvasruntime.CloudAgentFieldError("items", "item_count", fmt.Sprintf("本批预计 %s，超过本轮剩余积分预算 %s；请拆批，或请用户调高本轮积分预算", generateCredits(value.Amount), generateCredits(value.Remaining)))
	}
	return nil
}
