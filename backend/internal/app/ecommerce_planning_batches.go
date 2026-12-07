package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
)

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

// runEcommercePlanningBatches runs the page ranges in parallel and merges them
// into one plan with the same JSON contract as a single call. A failed batch
// is retried once; the task fails only if a batch still cannot be parsed.
func runEcommercePlanningBatches(ctx context.Context, input canvasGenerationInput, draft EcommerceDraft) (map[string]interface{}, error) {
	ranges := ecommerceagent.PlanningBatchRanges(draft.Count)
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
			batch.Prompt = ecommerceagent.PlanningBatchPrompt(input.Prompt, outline, span)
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
	merged := ecommerceagent.MergePlanningBatches(plans)
	raw, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}
	slog.Info("ecommerce planning batches merged", "pages", len(merged.Images), "batches", len(ranges), "ms", time.Since(started).Milliseconds())
	return map[string]interface{}{"mode": "text", "text": string(raw)}, nil
}
