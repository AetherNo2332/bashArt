package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
)

// A detail plan is written as three page ranges at the same time. Output
// tokens dominate the planning time, so three parallel calls that each write a
// third of the pages finish in roughly a third of the time. Every batch gets
// the same whole-set outline, so pages do not repeat each other.
const ecommercePlanningBatchCount = 3

// ecommercePlanningBatchable selects ordinary detail plans: the model writes
// every page from the same direction, so the pages can be split by range.
// Long-image reference mode follows real screens and stays one call.
func ecommercePlanningBatchable(input canvasGenerationInput) (EcommerceDraft, bool) {
	var draft EcommerceDraft
	if input.Mode != "text" || input.AgentRequests != nil || metadataString(input.Metadata, "source") != "ecommerce-agent" || metadataString(input.Metadata, "stage") != "planning" || metadataString(input.Metadata, "ecommerceAgentAdapter") != "workbench-v1" {
		return draft, false
	}
	raw, _ := json.Marshal(input.Metadata["ecommerceDraft"])
	if json.Unmarshal(raw, &draft) != nil {
		return draft, false
	}
	return draft, draft.ImageType == "detail" && draft.ReferenceMode != "detail" && draft.Count >= 6 && draft.Count <= 30
}

func ecommercePlanningBatchRanges(count int) [][2]int {
	ranges := make([][2]int, 0, ecommercePlanningBatchCount)
	start := 1
	for batch := 0; batch < ecommercePlanningBatchCount; batch++ {
		size := count / ecommercePlanningBatchCount
		if batch < count%ecommercePlanningBatchCount {
			size++
		}
		ranges = append(ranges, [2]int{start, start + size - 1})
		start += size
	}
	return ranges
}

// ecommercePlanningBatchPrompt asks one batch for its page range of the shared
// whole-set outline (one entry per page).
func ecommercePlanningBatchPrompt(prompt string, outline []string, span [2]int) string {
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

// runEcommercePlanningBatches runs the page ranges in parallel and merges them
// into one plan with the same JSON contract as a single call. A failed batch
// is retried once; the task fails only if a batch still cannot be parsed.
func runEcommercePlanningBatches(ctx context.Context, input canvasGenerationInput, draft EcommerceDraft) (map[string]interface{}, error) {
	ranges := ecommercePlanningBatchRanges(draft.Count)
	// All batches share the run's drawn outline, so their pages fit together.
	outline := ecommerceagent.DetailOutline(input.Metadata, draft.Count)
	plans := make([]model.EcommercePlan, len(ranges))
	errs := make([]error, len(ranges))
	started := time.Now()
	var wg sync.WaitGroup
	for index, span := range ranges {
		wg.Add(1)
		go func() {
			defer wg.Done()
			batch := input
			batch.Prompt = ecommercePlanningBatchPrompt(input.Prompt, outline, span)
			// Parallel batches cannot share one live text draft.
			batch.StreamText, batch.OnTextDelta, batch.OnReasoningDelta = false, nil, nil
			want := span[1] - span[0] + 1
			for attempt := 0; attempt < 2; attempt++ {
				if ctx.Err() != nil {
					errs[index] = ctx.Err()
					return
				}
				result, err := runTextTask(ctx, batch)
				if err == nil {
					var plan model.EcommercePlan
					err = ecommerceagent.ParseJSON(stringValue(result["text"]), &plan)
					if err == nil && len(plan.Images) == draft.Count && want != draft.Count {
						// The model wrote the whole set; keep only this batch's pages.
						plan.Images = plan.Images[span[0]-1 : span[1]]
					}
					if err == nil && len(plan.Images) != want {
						err = fmt.Errorf("第 %d–%d 张只返回了 %d 张", span[0], span[1], len(plan.Images))
					}
					if err == nil {
						plans[index], errs[index] = plan, nil
						return
					}
				}
				errs[index] = err
				slog.Warn("ecommerce planning batch failed", "batch", index+1, "attempt", attempt+1, "error", err)
			}
		}()
	}
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			return nil, BadAuthRequest(fmt.Sprintf("第 %d–%d 张的策划未完成：%v，请重新策划", ranges[index][0], ranges[index][1], err))
		}
	}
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
	raw, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}
	slog.Info("ecommerce planning batches merged", "pages", len(merged.Images), "batches", len(ranges), "ms", time.Since(started).Milliseconds())
	return map[string]interface{}{"mode": "text", "text": string(raw)}, nil
}
