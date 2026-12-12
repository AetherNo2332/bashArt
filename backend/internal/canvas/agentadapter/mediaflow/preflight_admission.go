package mediaflow

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
)

func (r *Runtime) preflightReferences(userID, projectID string, nodes map[string]map[string]any, a Args, mode string, fail, warn func(string)) {
	counts := map[string]int{}
	for _, refID := range a.ReferenceNodeIDs {
		ref := nodes[refID]
		label := kernel.TruncateRunes(stringValue(ref["title"]), 30)
		if _, field, refErr := r.reference(userID, projectID, ref); refErr != nil {
			fail(fmt.Sprintf("参考《%s》还不能用：%s", label, cloudAgentSafeToolError(refErr)))
		} else {
			counts[field]++
		}
	}
	for _, mention := range agenttool.MediaMentions(a.Prompt) {
		field := map[string]string{"图片": "referenceImages", "视频": "referenceVideos", "音频": "referenceAudios"}
		for label, key := range field {
			if strings.HasPrefix(mention, "@"+label) {
				number, _ := strconv.Atoi(strings.TrimPrefix(mention, "@"+label))
				if number > counts[key] {
					fail(fmt.Sprintf("提示词里的 %s 没有对应的参考连线", mention))
				}
			}
		}
	}
	if utf8.RuneCountInString(a.Prompt) > 16000 {
		fail("提示词超过 16000 字符")
	}
	if mode == "video" && len(a.ReferenceNodeIDs) == 0 {
		warn("没有参考图，将按文生视频提交，人物和场景一致性靠提示词")
	}
	if mode == "image" && len(a.ReferenceNodeIDs) == 0 {
		warn("没有资产参考，跨镜头一致性可能不稳定")
	}

}
func (r *Runtime) preflightModel(run Run, probe *mediaState, call Call, index int, a Args, entry map[string]any, fail, warn func(string)) (int64, int, bool, error) {
	var total int64
	videoSeconds := 0
	activeLimitHit := false
	userID := run.UserID
	itemCall, callErr := cloudAgentMediaBatchItemCall(call.ID, index, a)
	if callErr != nil {
		return 0, 0, false, callErr
	}
	req, plan, prepareErr := r.prepareInternal(run, probe, itemCall, a)
	if prepareErr != nil {
		fail("准入未通过：" + cloudAgentSafeToolError(prepareErr))
	} else {
		preparation, createErr := r.deps.Admission.Prepare(userID, req)
		task := preparation.Task
		if createErr == nil && task == nil {
			return 0, 0, false, ErrUnavailable
		}
		switch {
		case createErr != nil && strings.Contains(createErr.Error(), "同时排队或运行的任务"):
			activeLimitHit = true
			warn("当前同时任务已满，暂时无法核对报价")
		case createErr != nil:
			fail("准入未通过：" + cloudAgentSafeToolError(createErr))
		default:
			if defaultsErr := resolvedDefaults(&req, &plan, task); defaultsErr != nil {
				fail("规格解析未通过：" + cloudAgentSafeToolError(defaultsErr))
			} else {
				amount := int64(0)
				if preparation.Order != nil {
					amount = preparation.Order.AmountMicrocredits
				}
				total = amount
				videoSeconds = plan.Args.Duration
				entry["quote"] = cloudAgentCreditsLabel(amount)
				spec := []string{}
				for _, value := range []string{plan.Args.Size, plan.Args.Quality, plan.Args.ImageResolution} {
					if strings.TrimSpace(value) != "" {
						spec = append(spec, value)
					}
				}
				if plan.Args.Duration > 0 {
					spec = append(spec, fmt.Sprintf("%d秒", plan.Args.Duration))
				}
				entry["spec"] = strings.Join(spec, " · ")
			}
		}
	}
	return total, videoSeconds, activeLimitHit, nil
}
func (r *Runtime) preflightBudget(userID string, state *mediaState, result map[string]any, withModel bool, mode string, itemCount int, total int64, videoSeconds int) ([]string, error) {
	budgetIssues := []string{}
	if withModel {
		budget := state.Request.Budget
		orders, err := r.deps.Billing.Orders(userID, state.TaskIDs)
		if err != nil {
			return nil, err
		}
		remaining := int64(math.Floor(budget.MaxCredits * float64(billing.CreditScale)))
		for _, order := range orders {
			remaining -= order.Amount
		}
		result["estimatedCredits"] = cloudAgentCreditsLabel(total)
		result["remainingCredits"] = cloudAgentCreditsLabel(remaining)
		if total > remaining {
			budgetIssues = append(budgetIssues, fmt.Sprintf("预计 %s，超过本轮剩余积分 %s", cloudAgentCreditsLabel(total), cloudAgentCreditsLabel(remaining)))
		}
		if budget.MaxGenerationTasks > 0 && state.Generations+itemCount > budget.MaxGenerationTasks {
			budgetIssues = append(budgetIssues, fmt.Sprintf("本轮最多还能生成 %d 条", budget.MaxGenerationTasks-state.Generations))
		}
		if mode == "video" && budget.MaxVideoSeconds > 0 && state.VideoSeconds+videoSeconds > budget.MaxVideoSeconds {
			budgetIssues = append(budgetIssues, fmt.Sprintf("视频共 %d 秒，超过本轮剩余时长 %d 秒", videoSeconds, budget.MaxVideoSeconds-state.VideoSeconds))
		}
	}

	return budgetIssues, nil
}
