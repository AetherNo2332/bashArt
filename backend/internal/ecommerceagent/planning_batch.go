package ecommerceagent

import (
	"fmt"
	"strings"

	"yingce/backend/internal/model"
)

// PlanningBatchCount is the number of parallel detail-planning calls. Output
// tokens dominate planning time, so three parallel calls that each write a
// third of the pages finish in roughly a third of the time.
const PlanningBatchCount = 3

// PlanningBatchRanges splits count pages into consecutive inclusive ranges.
func PlanningBatchRanges(count int) [][2]int {
	ranges := make([][2]int, 0, PlanningBatchCount)
	start := 1
	for batch := 0; batch < PlanningBatchCount; batch++ {
		size := count / PlanningBatchCount
		if batch < count%PlanningBatchCount {
			size++
		}
		ranges = append(ranges, [2]int{start, start + size - 1})
		start += size
	}
	return ranges
}

// PlanningBatchPrompt asks one batch for its page range of the shared
// whole-set outline (one entry per page).
func PlanningBatchPrompt(prompt string, outline []string, span [2]int) string {
	count := len(outline)
	var b strings.Builder
	b.WriteString(prompt)
	fmt.Fprintf(&b, "\n\n【分批策划，优先于以上张数与 id 要求】整套共 %d 张，由三个并行任务按同一大纲分别撰写。本次只输出第 %d–%d 张：images 必须恰好 %d 项，id 依次为 image-%d 至 image-%d。productSummary、visualStrategy、confirmedFacts、uncertainFacts、qualityChecks 仍按整套撰写。只写本次负责的页面，不要重复大纲中其他页面的主题、标题和卖点。\n【整套页面大纲】\n", count, span[0], span[1], span[1]-span[0]+1, span[0], span[1])
	for i, page := range outline {
		marker := ""
		if i+1 >= span[0] && i+1 <= span[1] {
			marker = "（本次撰写）"
		}
		fmt.Fprintf(&b, "%d. %s%s\n", i+1, page, marker)
	}
	b.WriteString("本次每一页的 informationComponent 以大纲中对应的分类开头。")
	return b.String()
}

// MergePlanningBatches combines per-range plans into one plan with the same
// JSON contract as a single call: ordered pages, unique quality checks and no
// nil fact lists.
func MergePlanningBatches(plans []model.EcommercePlan) model.EcommercePlan {
	merged := plans[0]
	merged.Images = nil
	checks := map[string]bool{}
	merged.QualityChecks = nil
	for _, plan := range plans {
		merged.Images = append(merged.Images, plan.Images...)
		for _, check := range plan.QualityChecks {
			if check = strings.TrimSpace(check); check != "" && !checks[check] {
				checks[check] = true
				merged.QualityChecks = append(merged.QualityChecks, check)
			}
		}
	}
	for i := range merged.Images {
		merged.Images[i].ID = fmt.Sprintf("image-%d", i+1)
	}
	if merged.ConfirmedFacts == nil {
		merged.ConfirmedFacts = []string{}
	}
	if merged.UncertainFacts == nil {
		merged.UncertainFacts = []string{}
	}
	return merged
}
