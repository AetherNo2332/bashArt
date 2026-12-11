package ecommerceagent

import (
	"bytes"
	"context"
	"encoding/json"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/generation"
	taskmod "yingce/backend/internal/task"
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

// PostProcessWorkbenchResult validates and normalizes one generation result in
// place. Workbench rules stay on CreativeApplication; task normalization keeps
// every JSON number token, including integers above 2^53.
func (s *CreativeApplication) PostProcessWorkbenchResult(userID string, input generation.Input, result map[string]interface{}) error {
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	updated, err := s.ValidateWorkbenchResult(userID, WorkbenchInput{Metadata: metadata, Model: input.Config.Model}, raw)
	if err != nil {
		return err
	}
	var values map[string]interface{}
	decoder := json.NewDecoder(bytes.NewReader(updated))
	decoder.UseNumber()
	if err := decoder.Decode(&values); err != nil {
		return err
	}
	values, err = taskmod.NormalizeInput(values)
	if err != nil {
		return err
	}
	clear(result)
	for key, value := range values {
		result[key] = value
	}
	return nil
}
