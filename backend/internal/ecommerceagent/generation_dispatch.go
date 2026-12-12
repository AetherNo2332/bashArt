package ecommerceagent

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/generation"
)

// PlanningBatchForGeneration reports whether a text generation task is an
// ecommerce planning run that can be split into parallel batches.
func PlanningBatchForGeneration(input generation.Input) (ecommercecatalog.Draft, bool) {
	raw, _ := json.Marshal(input.Metadata)
	return PlanningBatchEligible(input.Mode, input.AgentRequests != nil, raw)
}

// RunPlanningGeneration executes the batches through the caller's text runner.
// It returns handled=false for every other text task so dispatch keeps the
// normal single-request path.
func RunPlanningGeneration(ctx context.Context, input generation.Input, runText func(context.Context, generation.Input) (map[string]interface{}, error)) (map[string]interface{}, bool, error) {
	draft, ok := PlanningBatchForGeneration(input)
	if !ok {
		return nil, false, nil
	}
	request := PlanningBatchInput{Prompt: input.Prompt, Outline: DetailOutline(input.Metadata, draft.Count), Count: draft.Count}
	text, err := RunPlanningBatches(ctx, request, func(ctx context.Context, prompt string) (string, error) {
		batch := input
		batch.Prompt = prompt
		batch.StreamText, batch.OnTextDelta, batch.OnReasoningDelta = false, nil, nil
		result, err := runText(ctx, batch)
		return generation.StringField(result, "text"), err
	})
	if err != nil {
		return nil, true, err
	}
	return map[string]interface{}{"mode": "text", "text": text}, true, nil
}
