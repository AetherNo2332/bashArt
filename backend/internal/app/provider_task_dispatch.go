package app

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"yingce/backend/internal/ecommerceagent"
	ecommerceapp "yingce/backend/internal/ecommercecatalog/application"
	"yingce/backend/internal/generation"
	taskmod "yingce/backend/internal/task"

	"yingce/backend/internal/model"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/provider"
)

func (s *Service) processWorkflowGenerationTask(ctx context.Context, userID string, input canvasGenerationInput) (map[string]interface{}, error) {
	if err := s.RequireWorkflowPluginForInterface(input.Config.InterfaceType); err != nil {
		return nil, err
	}
	if err := generation.ValidateWorkflowProviderPromptLength(input); err != nil {
		return nil, err
	}
	if err := validateWorkflowProviderConfig(input.Mode, input.Config); err != nil {
		return nil, err
	}
	// 工作流参数由工作流字段定义校验，普通模型能力配置不能覆盖它们。
	if resumedProviderRequestID(ctx) == "" {
		if err := s.hydrateGenerationMedia(userID, &input, providerMediaHydrationPolicy{}); err != nil {
			return nil, err
		}
	}
	return s.runWorkflowProviderTask(ctx, input)
}

func (s *Service) processTextGenerationTask(ctx context.Context, userID string, input canvasGenerationInput, promptTemplateOperation string) (map[string]interface{}, error) {
	if input.AgentRequests != nil {
		resolved, err := resolveAgentResourcePlaceholders(input, true)
		if err != nil {
			return nil, err
		}
		return runAgentToolTask(ctx, resolved)
	}
	var result map[string]interface{}
	var err error
	if draft, ok := ecommercePlanningBatchable(input); ok {
		result, err = runEcommercePlanningBatches(ctx, input, draft)
	} else {
		result, err = runTextTask(ctx, input)
	}
	if err == nil {
		err = s.postProcessWorkbenchResult(userID, input, result)
	}
	if err == nil && promptTemplateOperation != "" {
		err = prompts.ValidatePromptTemplateResult(promptTemplateOperation, result)
	}
	return result, err
}

func resolveProviderPriceTierModel(config providerConfig, channelModel *model.ChannelModel, modelKey, requestedModel string) (string, error) {
	return provider.ResolvePriceTierProviderModel(config.ProviderModelKey, config.PriceTierID, modelKey, requestedModel, channelModel.PriceTiers)
}

func validateAgentResourcePlaceholders(input canvasGenerationInput) error {
	_, err := resolveAgentResourcePlaceholders(input, false)
	return err
}
func resolveAgentResourcePlaceholders(input canvasGenerationInput, hydrate bool) (canvasGenerationInput, error) {
	if input.AgentRequests == nil {
		return input, nil
	}
	raw, err := json.Marshal(input.AgentRequests)
	if err != nil {
		return input, err
	}
	if hydrate && !strings.Contains(string(raw), `"resource:`) {
		return input, nil
	}
	refs := make([]generation.ResourcePlaceholderReference, 0, len(input.ReferenceImages))
	for _, media := range input.ReferenceImages {
		refs = append(refs, generation.ResourcePlaceholderReference{StorageKey: media.StorageKey, DataURL: media.DataURL, URL: media.URL})
	}
	raw, err = generation.ResolveResourcePlaceholders(raw, refs, hydrate)
	if err != nil {
		return input, err
	}
	var requests agentToolRequests
	if err := json.Unmarshal(raw, &requests); err != nil {
		return input, err
	}
	input.AgentRequests = &requests
	return input, nil
}

var splitCreationDataURL = generation.SplitResourceImageDataURL

type EcommerceDraft = ecommerceapp.EcommerceDraft

func ecommercePlanningBatchable(input canvasGenerationInput) (EcommerceDraft, bool) {
	raw, _ := json.Marshal(input.Metadata)
	return ecommerceagent.PlanningBatchEligible(input.Mode, input.AgentRequests != nil, raw)
}
func runEcommercePlanningBatches(ctx context.Context, input canvasGenerationInput, draft EcommerceDraft) (map[string]interface{}, error) {
	request := ecommerceagent.PlanningBatchInput{Prompt: input.Prompt, Outline: ecommerceagent.DetailOutline(input.Metadata, draft.Count), Count: draft.Count}
	text, err := ecommerceagent.RunPlanningBatches(ctx, request, func(ctx context.Context, prompt string) (string, error) {
		batch := input
		batch.Prompt = prompt
		batch.StreamText, batch.OnTextDelta, batch.OnReasoningDelta = false, nil, nil
		result, err := runTextTask(ctx, batch)
		return stringValue(result["text"]), err
	})
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"mode": "text", "text": text}, nil
}

func (s *Service) postProcessWorkbenchResult(userID string, input canvasGenerationInput, result map[string]any) error {
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	updated, err := s.ValidateWorkbenchResult(userID, ecommerceagent.WorkbenchInput{Metadata: metadata, Model: input.Config.Model}, raw)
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
