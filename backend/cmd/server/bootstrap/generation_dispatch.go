package bootstrap

import (
	"context"

	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/provider/text"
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
		PostProcess: s.svc.PostProcessWorkbenchResult,
		Validate:    prompts.ValidatePromptTemplateResult,
	})
}

// postProcessWorkbenchResult stays on the generation host contract; workbench
// validation and number-preserving normalization live in the ecommerce domain.
func (s *generationRuntime) postProcessWorkbenchResult(userID string, input generation.Input, result map[string]any) error {
	if s == nil || s.svc == nil {
		return generation.ErrExecutionUnavailable
	}
	return s.svc.PostProcessWorkbenchResult(userID, input, result)
}

// ecommercePlanningBatchable stays on the generation host contract; the
// ecommerce domain owns the eligibility rules and draft shape.
func ecommercePlanningBatchable(input generation.Input) (ecommercecatalog.Draft, bool) {
	return ecommerceagent.PlanningBatchForGeneration(input)
}
