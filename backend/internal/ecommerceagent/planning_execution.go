package ecommerceagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type PlanningBatchInput struct {
	Prompt  string
	Outline []string
	Count   int
}

func PlanningBatchEligible(mode string, hasAgentRequests bool, metadata json.RawMessage) (ecommercecatalog.Draft, bool) {
	var fields map[string]any
	var draft ecommercecatalog.Draft
	if mode != "text" || hasAgentRequests || json.Unmarshal(metadata, &fields) != nil {
		return draft, false
	}
	if generation.MetadataString(fields, "source") != "ecommerce-agent" || generation.MetadataString(fields, "stage") != "planning" || generation.MetadataString(fields, "ecommerceAgentAdapter") != "workbench-v1" {
		return draft, false
	}
	raw, _ := json.Marshal(fields["ecommerceDraft"])
	if json.Unmarshal(raw, &draft) != nil {
		return draft, false
	}
	return draft, draft.ImageType == "detail" && draft.ReferenceMode != "detail" && draft.Count >= 6 && draft.Count <= 30
}
func RunPlanningBatches(ctx context.Context, input PlanningBatchInput, executeText func(context.Context, string) (string, error)) (string, error) {
	ranges := PlanningBatchRanges(input.Count)
	// All batches share the run's drawn outline, so their pages fit together.
	outline := input.Outline
	plans := make([]model.EcommercePlan, len(ranges))
	errs := make([]error, len(ranges))
	started := time.Now()
	var wg sync.WaitGroup
	for index, span := range ranges {
		wg.Add(1)
		go func() {
			defer wg.Done()
			prompt := PlanningBatchPrompt(input.Prompt, outline, span)
			want := span[1] - span[0] + 1
			for attempt := 0; attempt < 2; attempt++ {
				if ctx.Err() != nil {
					errs[index] = ctx.Err()
					return
				}
				result, err := executeText(ctx, prompt)
				if err == nil {
					var plan model.EcommercePlan
					err = ParseJSON(result, &plan)
					if err == nil && len(plan.Images) == input.Count && want != input.Count {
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
				return "", err
			}
			return "", kernel.BadAuthRequest(fmt.Sprintf("第 %d–%d 张的策划未完成：%v，请重新策划", ranges[index][0], ranges[index][1], err))
		}
	}
	merged := MergePlanningBatches(plans)
	raw, err := json.Marshal(merged)
	if err != nil {
		return "", err
	}
	slog.Info("ecommerce planning batches merged", "pages", len(merged.Images), "batches", len(ranges), "ms", time.Since(started).Milliseconds())
	return string(raw), nil
}
