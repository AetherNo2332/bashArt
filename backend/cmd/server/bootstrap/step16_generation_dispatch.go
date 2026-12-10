package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"yingce/backend/internal/ecommerceagent"
	ecommerceapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/prompts"
	taskmod "yingce/backend/internal/task"
	workflowapp "yingce/backend/internal/tools/workflow/application"
)

type EcommerceDraft = ecommerceapp.EcommerceDraft

func (s *step16GenerationRuntime) processWorkflowGenerationTask(ctx context.Context, userID string, input generation.Input) (map[string]interface{}, error) {
	if err := s.workflow.RequireWorkflowPluginForInterface(input.Config.InterfaceType); err != nil {
		return nil, err
	}
	if err := generation.ValidateWorkflowProviderPromptLength(input); err != nil {
		return nil, err
	}
	if err := validateStep16WorkflowConfig(input.Mode, input.Config); err != nil {
		return nil, err
	}
	// 工作流参数由工作流字段定义校验，普通模型能力配置不能覆盖它们。
	if generation.ExecutionProviderRequestID(ctx) == "" {
		if err := s.hydrator.Hydrate(userID, &input, generation.MediaHydrationPolicy{}); err != nil {
			return nil, err
		}
	}
	raw, err := s.workflow.Run(ctx, input)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	err = logicalmodel.DecodeStateJSON(raw, &result)
	return result, err
}

func (s *step16GenerationRuntime) processTextGenerationTask(ctx context.Context, userID string, input generation.Input, promptTemplateOperation string) (map[string]interface{}, error) {
	if input.AgentRequests != nil {
		resolved, err := generation.ResolveAgentResourcePlaceholders(input, true)
		if err != nil {
			return nil, err
		}
		return s.text.RunAgentToolTask(ctx, resolved)
	}
	var result map[string]interface{}
	var err error
	if draft, ok := ecommercePlanningBatchable(input); ok {
		result, err = s.runEcommercePlanningBatches(ctx, input, draft)
	} else {
		result, err = s.text.RunTextTask(ctx, input)
	}
	if err == nil {
		err = s.postProcessWorkbenchResult(userID, input, result)
	}
	if err == nil && promptTemplateOperation != "" {
		err = prompts.ValidatePromptTemplateResult(promptTemplateOperation, result)
	}
	return result, err
}

func ecommercePlanningBatchable(input generation.Input) (EcommerceDraft, bool) {
	raw, _ := json.Marshal(input.Metadata)
	return ecommerceagent.PlanningBatchEligible(input.Mode, input.AgentRequests != nil, raw)
}

func (s *step16GenerationRuntime) runEcommercePlanningBatches(ctx context.Context, input generation.Input, draft EcommerceDraft) (map[string]interface{}, error) {
	request := ecommerceagent.PlanningBatchInput{Prompt: input.Prompt, Outline: ecommerceagent.DetailOutline(input.Metadata, draft.Count), Count: draft.Count}
	text, err := ecommerceagent.RunPlanningBatches(ctx, request, func(ctx context.Context, prompt string) (string, error) {
		batch := input
		batch.Prompt = prompt
		batch.StreamText, batch.OnTextDelta, batch.OnReasoningDelta = false, nil, nil
		result, err := s.text.RunTextTask(ctx, batch)
		return generation.StringField(result, "text"), err
	})
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"mode": "text", "text": text}, nil
}

func (s *step16GenerationRuntime) postProcessWorkbenchResult(userID string, input generation.Input, result map[string]any) error {
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	updated, err := s.svc.ValidateWorkbenchResult(userID, ecommerceagent.WorkbenchInput{Metadata: metadata, Model: input.Config.Model}, raw)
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

func validateStep16WorkflowConfig(mode string, config generation.Config) error {
	raw, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return workflowapp.ValidateWorkflowProviderConfigRaw(mode, raw)
}
