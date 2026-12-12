package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/provider/text"
	taskmod "yingce/backend/internal/task"
)

func (s *generationRuntime) processWorkflowGenerationTask(ctx context.Context, userID string, input generation.Input) (map[string]interface{}, error) {
	if !s.ready() {
		return nil, generation.ErrExecutionUnavailable
	}
	return s.workflow.DispatchTask(ctx, userID, input, func(userID string, input *generation.Input) error {
		return s.hydrator.Hydrate(userID, input, generation.MediaHydrationPolicy{})
	})
}

func (s *generationRuntime) processTextGenerationTask(ctx context.Context, userID string, input generation.Input, promptTemplateOperation string) (map[string]interface{}, error) {
	if !s.ready() {
		return nil, generation.ErrExecutionUnavailable
	}
	return s.text.DispatchTask(ctx, userID, input, promptTemplateOperation, text.DispatchHooks{
		Plan: func(ctx context.Context, input generation.Input) (map[string]interface{}, bool, error) {
			return ecommerceagent.RunPlanningGeneration(ctx, input, s.text.RunTextTask)
		},
		PostProcess: s.postProcessWorkbenchResult,
		Validate:    prompts.ValidatePromptTemplateResult,
	})
}

// postProcessWorkbenchResult validates and normalizes one generation result in
// place. Workbench rules stay on the ecommerce owner; task normalization keeps
// every JSON number token, including integers above 2^53.
func (s *generationRuntime) postProcessWorkbenchResult(userID string, input generation.Input, result map[string]any) error {
	if s == nil || s.svc == nil || s.svc.EcommerceCreativeApplication == nil {
		return generation.ErrExecutionUnavailable
	}
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	updated, err := s.svc.EcommerceCreativeApplication.ValidateWorkbenchResult(userID, ecommerceagent.WorkbenchInput{Metadata: metadata, Model: input.Config.Model}, raw)
	if err != nil {
		return err
	}
	var values map[string]any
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

// ecommercePlanningBatchable stays on the generation host contract; the
// ecommerce domain owns the eligibility rules and draft shape.
func ecommercePlanningBatchable(input generation.Input) (ecommercecatalog.Draft, bool) {
	return ecommerceagent.PlanningBatchForGeneration(input)
}
